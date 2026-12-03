//go:build amd64 || arm64 || riscv64 || mips64 || ppc64

// Limulus - Ultra-lightweight AI agent

package feishu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkcardkit "github.com/larksuite/oapi-sdk-go/v3/service/cardkit/v1"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/channels"
	"github.com/dddpeter/limulus/pkg/identity"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/providers"
)

// Streaming throttles. The answer element uses Feishu's native typewriter
// (print_frequency_ms), so we only rate-limit our own API calls; the process
// panel rebuild is a full card update and needs a longer interval.
const (
	feishuAnswerFlushInterval = 200 * time.Millisecond
	feishuPanelFlushInterval  = 800 * time.Millisecond
)

// feishuCallTimeout bounds every CardKit call made from the streamer: these
// run while the card mutex is held or from the agent's inbound loop, so a
// hung request must never block either indefinitely (the lark client's
// default HTTP client has no timeout of its own).
const feishuCallTimeout = 10 * time.Second

// feishuCodeStreamingTimeout (200850): Feishu closed the card's streaming
// mode after a period without element updates — e.g. while a turn sat blocked
// in a human approval. Element writes are refused until the mode is reopened
// via the card settings API; full-card updates keep working.
const feishuCodeStreamingTimeout = 200850

// errFeishuStreamingEnded marks a CardKit rejection caused by the server
// closing streaming mode (200850). The card is still updatable, only element
// streaming is gone, so this must never fail the agent's LLM call.
var errFeishuStreamingEnded = errors.New("feishu card streaming mode ended")

// feishuCardStreamer implements bus.Streamer on top of a CardKit v2 streaming
// card: one card per turn, showing a process panel (reasoning rounds + tool
// steps) above the streamed answer.
type feishuCardStreamer struct {
	ch     *FeishuChannel
	chatID string
	cardID string
	// sessionKey scopes card reuse to one session (B2-2); empty = unscoped
	// legacy behavior (any caller may pick the card up).
	sessionKey string
	// msgID is the message that delivered the card into the chat. Canceling
	// a card that never showed content deletes this message instead of
	// sealing an "interrupted" marker.
	msgID string

	mu      sync.Mutex
	seq     int
	startAt time.Time

	// eventSeq orders panel events (rounds, tool steps) by arrival so the
	// panel can interleave them chronologically. Distinct from seq, which is
	// the CardKit API sequence.
	eventSeq int

	state       feishuStreamState
	answer      string
	aborted     bool
	done        bool
	cancelReasn string
	reasonAt    time.Time // start of the current reasoning round
	lastAt      time.Time // last activity; guards stale reuse in BeginStream

	// phase tracks what the turn is doing right now (see feishuPhase*
	// constants) so the status line stays truthful; renderedPhase is the
	// phase already sent in the last card refresh — a change forces one
	// immediate refresh even inside the throttle window. panelDirty marks
	// panel-affecting changes (reasoning, tools, steering) awaiting a flush.
	phase         string
	renderedPhase string
	panelDirty    bool

	answerSentAt time.Time
	panelSentAt  time.Time

	// streamingLost records that Feishu closed the card's streaming mode
	// (200850) and reopening failed: the answer is then delivered through
	// throttled full-card refreshes instead of the typewriter element.
	streamingLost bool

	// API seams bound at construction (tests substitute fakes). All CardKit
	// calls from streamer methods must go through these, never s.ch directly.
	streamContent   func(ctx context.Context, cardID, elementID, content string, sequence int) error
	updateCard      func(ctx context.Context, cardID string, card map[string]any, sequence int) error
	reopenStreaming func(ctx context.Context, cardID string, sequence int) error
	closeStreaming  func(ctx context.Context, cardID string, summary map[string]any, sequence int) error
	deleteMessage   func(ctx context.Context, chatID, messageID string) error
	// deliverPart sends one follow-up message part (the oversized-answer
	// remainder split out of the sealed card, B1) as an ordinary message.
	deliverPart func(ctx context.Context, chatID, content string) error

	// spinnerKey is the uploaded amber spinner image_key for the status
	// line's custom icon (empty = standard icon). Snapshot per streamer so
	// mid-turn invalidation does not race card construction.
	spinnerKey string

	// pendingSends + sending implement the strictly ordered send queue: ops
	// are appended inside the seq-assignment critical section (so queue
	// order == seq order) and exactly one goroutine — the single pump —
	// drains them with the network call OUTSIDE s.mu. Before the queue,
	// refreshPanelLocked made its CardKit call while holding s.mu (up to
	// feishuCallTimeout = 10s), stalling the LLM stream callbacks whenever
	// Feishu was slow. Both fields are guarded by s.mu. Invariant: sending
	// == false implies pendingSends is empty (the pump exits only on empty).
	pendingSends []*feishuSendOp
	sending      bool
}

// feishuMaxPendingSends bounds the send queue. Under sustained API slowness
// the throttles cap the enqueue rate (~1 element write / 200ms-1s, ~1 panel
// flush / 800ms), so the bound is unreachable in practice; overflow drops
// the op with a warning rather than growing unboundedly. Panel drops are
// non-fatal; the answer's authoritative copy always reaches the seal.
const feishuMaxPendingSends = 128

// feishuSendOp is one serialized CardKit call. run executes the network
// request (with the enqueueing goroutine's context captured) and records
// its outcome in err via the op pointer it closes over. fatal marks ops
// whose error the enqueueing caller needs back (answer writes, seals);
// non-fatal ops (panel flushes, close) log their own failures.
type feishuSendOp struct {
	run   func()
	err   error
	fatal bool
}

// newFeishuCardStreamer builds a streamer bound to a delivered card, wiring
// the CardKit API seams to the channel's real implementations.
func newFeishuCardStreamer(ch *FeishuChannel, chatID, cardID, spinnerKey string) *feishuCardStreamer {
	return &feishuCardStreamer{
		ch:      ch,
		chatID:  chatID,
		cardID:  cardID,
		startAt: time.Now(),
		lastAt:  time.Now(),
		// Best-effort prewarm: first streamer uploads the embedded GIF once
		// per process; later ones reuse the cached key (passed in here).
		spinnerKey: spinnerKey,
		// CardKit sequence must be a small incrementing positive int32;
		// seeding with UnixMilli overflows the API's accepted range (code 9499).
		seq:             0,
		streamContent:   ch.cardkitStreamContent,
		updateCard:      ch.cardkitUpdateCard,
		reopenStreaming: ch.cardkitReopenStreaming,
		closeStreaming:  ch.cardkitCloseStreaming,
		deleteMessage:   ch.DeleteMessage,
		deliverPart:     ch.deliverCardOrText,
	}
}

// setPhaseLocked records the current turn phase for the status line.
func (s *feishuCardStreamer) setPhaseLocked(phase string) {
	s.phase = phase
}

// pinNarrationLocked runs at an iteration boundary (the pipeline archived
// this round's prose as a KindText step because tool calls follow): the text
// joins the grey narration trail above the answer slot and the live slot
// resets, so the next round's stream appends below the trail instead of
// replacing it. The pin changes the element's intended content, so the answer
// throttle is reset and the next Update writes through immediately rather
// than leaving the pre-pin text on screen for another throttle window.
func (s *feishuCardStreamer) pinNarrationLocked(text string) {
	if line := feishuNarrationLine(sanitizeFeishuMarkdownImages(text)); line != "" {
		s.state.Narration = append(s.state.Narration, line)
		s.state.Narration = s.state.Narration[max(0, len(s.state.Narration)-feishuNarrationMaxLines):]
	}
	s.answer = ""
	s.answerSentAt = time.Time{}
}

// feishuAnswerFlushIntervalFor adapts the element-write throttle to the
// accumulated answer size: the CardKit element API carries the FULL
// content on every write, so each flush costs O(answer) bytes — stretch
// the interval once the answer grows big (the typewriter's print pacing
// keeps the display smooth regardless). pinNarrationLocked resets
// answerSentAt, so a pinned iteration boundary still writes through
// immediately at any size.
func feishuAnswerFlushIntervalFor(answerBytes int) time.Duration {
	switch {
	case answerBytes > 48000:
		return time.Second
	case answerBytes > 24000:
		return 500 * time.Millisecond
	default:
		return feishuAnswerFlushInterval
	}
}

// feishuStreamReuseTTL bounds how long an unfinished card may be picked up
// again by a later BeginStream. Aborted turns normally cancel their streamer,
// but if that cleanup ever fails (process restart aside), a stale card must
// not swallow the next turn.
//
// The TTL must stay comfortably above the progress-heartbeat interval
// (180s by default): a heartbeat beats at least that often while a turn is
// alive, so any card silent for longer than this TTL is genuinely ownerless.
// At the earlier 2min value a living turn's quiet span (up to one heartbeat
// interval plus drift) could exceed the TTL and let another turn's sweep
// seal its card as "superseded" — silently swallowing the eventual answer.
const feishuStreamReuseTTL = 5 * time.Minute

// feishuCancelSuperseded marks a stale streaming card sealed because a new
// turn's BeginStream refused to reuse it (B2b stopgap): the card had seen no
// activity for a full reuse TTL and nothing else would ever seal it.
const feishuCancelSuperseded = "superseded"

// streamMapKey keys the streams map. Entries are scoped per session (each
// session's turn owns its card for the whole turn — BeginStream runs per LLM
// iteration, so a chatID-only key would make concurrent same-chat sessions
// overwrite each other's entry and orphan mid-turn cards); unscoped legacy
// entries (empty sessionKey) keep the bare chatID key.
func streamMapKey(chatID, sessionKey string) string {
	if sessionKey == "" {
		return chatID
	}
	return chatID + "\x00" + sessionKey
}

// BeginStream implements channels.StreamingCapable. The manager may call this
// once per LLM iteration within a turn; we reuse the in-flight card for the
// same chat so the whole turn stays on one card and is sealed on Finalize.
// BeginStream implements channels.StreamingCapable (legacy, unscoped):
// delegates to BeginStreamForSession with an empty session key.
func (c *FeishuChannel) BeginStream(ctx context.Context, chatID string) (channels.Streamer, error) {
	return c.BeginStreamForSession(ctx, chatID, "")
}

// BeginStreamForSession implements channels.SessionScopedBeginStreamer.
// The sessionKey scopes card ownership so concurrent turns from different
// sessions in one chat each stream on their own card (B2a); an empty key
// keeps the legacy unscoped behavior. The streams map is keyed per session
// (streamMapKey), so this session's entry is looked up by its own key and
// other sessions' cards are never overwritten — mid-turn cards from other
// sessions stay addressable and get sealed by their own owner. Reuse matrix:
//
//	unsealed + fresh (own key) → reuse (next LLM iteration)
//	unsealed + stale (own key, ≥ reuse TTL) → new card + best-effort seal of
//	                                        the old one (nobody else will)
//	other-session cards of this chat: stale ones are sealed best-effort
//	                                        (sweep), fresh ones left alone
//	                                        (their owner is live and will seal them)
//	sealed  → new card
func (c *FeishuChannel) BeginStreamForSession(
	ctx context.Context,
	chatID, sessionKey string,
) (channels.Streamer, error) {
	key := streamMapKey(chatID, sessionKey)
	if v, ok := c.streams.Load(key); ok {
		if s, ok := v.(*feishuCardStreamer); ok {
			s.mu.Lock()
			fresh := time.Since(s.lastAt) < feishuStreamReuseTTL
			reusable := !s.done && fresh
			if reusable {
				// One BeginStream per LLM call: reuse means another iteration.
				s.state.LLMCalls++
				s.lastAt = time.Now()
			}
			s.mu.Unlock()
			if reusable {
				return s, nil
			}
			if !s.done {
				// B2b: our previous card saw no streamer activity for a full
				// reuse TTL — nobody will seal it (its turn is gone or stuck).
				// Seal best-effort on a detached context: synchronously it
				// could block this LLM-call path for two 10s CardKit timeouts;
				// asynchronously the worst case is a seal racing the new card,
				// which per-streamer sequencing and the CAS map delete keep
				// harmless. CancelWithReason deletes empty cards outright.
				go s.CancelWithReason(context.Background(), feishuCancelSuperseded)
			}
		}
	}
	// Sweep other sessions' stale cards of this chat. With per-session keys
	// their entries are no longer overwritten by this call, so a fresh
	// other-session card keeps its owner; only genuinely stale ones (silent
	// for a full TTL — heartbeat keeps live turns fresher) get sealed here.
	c.sealStaleStreamersForChat(chatID, key)

	cardJSON, err := json.Marshal(buildFeishuStreamingCard())
	if err != nil {
		return nil, fmt.Errorf("feishu stream: build card: %w", err)
	}
	createReq := larkcardkit.NewCreateCardReqBuilder().
		Body(larkcardkit.NewCreateCardReqBodyBuilder().
			Type("card_json").
			Data(string(cardJSON)).
			Build()).
		Build()
	createResp, err := c.client.Cardkit.V1.Card.Create(ctx, createReq)
	if err != nil || !createResp.Success() {
		code, msg := 0, ""
		if createResp != nil {
			code, msg = createResp.Code, createResp.Msg
		}
		return nil, fmt.Errorf("feishu stream: cardkit create failed (code=%d msg=%s err=%v)", code, msg, err)
	}
	if createResp.Data == nil || createResp.Data.CardId == nil {
		return nil, fmt.Errorf("feishu stream: cardkit create returned no card_id")
	}
	cardID := *createResp.Data.CardId

	// Deliver the card to the chat as a message referencing the card entity.
	msgContent, _ := json.Marshal(map[string]any{
		"type": "card",
		"data": map[string]any{"card_id": cardID},
	})
	msgID, err := c.sendCard(ctx, chatID, string(msgContent))
	if err != nil {
		return nil, fmt.Errorf("feishu stream: send streaming card: %w", err)
	}

	s := newFeishuCardStreamer(c, chatID, cardID, c.spinnerIconKey(ctx))
	s.msgID = msgID
	s.sessionKey = sessionKey
	s.state.LLMCalls = 1
	c.streams.Store(key, s)
	logger.DebugCF("feishu", "streaming card created", map[string]any{
		"chat_id": chatID,
		"card_id": cardID,
	})
	return s, nil
}

// sealStaleStreamersForChat seals (best-effort, async) every unsealed card of
// chatID other than excludeKey that has been silent for a full reuse TTL.
func (c *FeishuChannel) sealStaleStreamersForChat(chatID, excludeKey string) {
	c.streams.Range(func(k, v any) bool {
		if k == excludeKey {
			return true
		}
		s, ok := v.(*feishuCardStreamer)
		if !ok || s.chatID != chatID {
			return true
		}
		s.mu.Lock()
		stale := !s.done && time.Since(s.lastAt) >= feishuStreamReuseTTL
		s.mu.Unlock()
		if stale {
			go s.CancelWithReason(context.Background(), feishuCancelSuperseded)
		}
		return true
	})
}

// NotifySteeringInChat implements channels.SteeringNotifyCapable: records a
// steering acknowledgement on the session's active streaming card (falling
// back to the chat's most recently active card) so the user sees their
// mid-turn message was heard. Returns false when no card is active.
//
// The panel refresh runs asynchronously: this method is called from the
// agent's inbound loop, which must never wait on a card API call — a hung
// request there would freeze all message processing (including /stop).
func (c *FeishuChannel) NotifySteeringInChat(ctx context.Context, chatID, sessionKey, preview string) bool {
	v, ok := c.streams.Load(streamMapKey(chatID, sessionKey))
	if !ok {
		// The scoped entry is gone (or the key is legacy): aim for the most
		// recently active unsealed card of this chat so the notice still
		// lands on a live surface instead of being dropped.
		var newest *feishuCardStreamer
		var newestAt time.Time
		c.streams.Range(func(_, v any) bool {
			s, ok := v.(*feishuCardStreamer)
			if !ok || s.chatID != chatID {
				return true
			}
			s.mu.Lock()
			active := !s.done
			lastAt := s.lastAt
			s.mu.Unlock()
			if active && (newest == nil || lastAt.After(newestAt)) {
				newest, newestAt = s, lastAt
			}
			return true
		})
		if newest == nil {
			return false
		}
		v = newest
	}
	s, ok := v.(*feishuCardStreamer)
	if !ok {
		return false
	}
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return false
	}
	s.lastAt = time.Now()
	s.panelDirty = true
	s.state.SteeringCount++
	s.state.SteeringLast = preview
	s.mu.Unlock()

	go func() {
		// Best-effort UI notice: a detached context with the standard call
		// timeout, so a stalled request can neither block the turn's
		// streaming callbacks on the card mutex for long, nor outlive it.
		s.mu.Lock()
		pump := s.refreshPanelLocked(context.Background(), "steering notice")
		s.mu.Unlock()
		s.pumpSends(pump, nil)
	}()
	return true
}

func (s *feishuCardStreamer) nextSeqLocked() int {
	s.seq++
	return s.seq
}

// enqueueSendLocked appends one send op and reports whether the caller must
// pump the queue after releasing s.mu. Callers hold s.mu: the append sits in
// the same critical section as the op's seq assignment, so queue order ==
// seq order, and the single-flight `sending` flag means the caller that
// flips it drains the queue — the uncontended fast path runs the op inline
// on the enqueueing goroutine, byte-for-byte the pre-queue behavior.
// Overflow drops the op (never blocks, never grows unboundedly).
func (s *feishuCardStreamer) enqueueSendLocked(op *feishuSendOp) bool {
	if len(s.pendingSends) >= feishuMaxPendingSends {
		logger.WarnCF("feishu", "streaming send queue overflow; dropping op", map[string]any{
			"chat_id": s.chatID,
			"card_id": s.cardID,
			"pending": len(s.pendingSends),
		})
		return false
	}
	s.pendingSends = append(s.pendingSends, op)
	if s.sending {
		return false
	}
	s.sending = true
	return true
}

// pumpSends drains the send queue on the caller goroutine with s.mu
// released across every network call. own (optional) identifies the op the
// pump starter itself enqueued: because sending==false implies an empty
// queue, the starter's op is the queue head, so a fatal head error goes
// back to the starter — the pre-queue error contract; fatal errors from
// contended ops (whose callers already returned nil) are logged instead —
// the next write-through and the final seal carry the full content, so a
// lost mid-stream write self-heals.
func (s *feishuCardStreamer) pumpSends(shouldPump bool, own *feishuSendOp) error {
	if !shouldPump {
		return nil
	}
	var ownErr error
	first := true
	for {
		s.mu.Lock()
		if len(s.pendingSends) == 0 {
			s.sending = false
			s.mu.Unlock()
			return ownErr
		}
		op := s.pendingSends[0]
		s.pendingSends = s.pendingSends[1:]
		s.mu.Unlock()

		op.run()
		if op.err != nil && op.fatal {
			switch {
			case first && op == own:
				ownErr = op.err
			case first:
				// Head but not ours (wait-for-idle seal paths pass own ==
				// head; this branch is unreachable today, kept for safety).
				ownErr = op.err
			default:
				logger.WarnCF(
					"feishu",
					"streaming card write failed (answer stream continues; next write carries full content)",
					map[string]any{
						"chat_id": s.chatID,
						"card_id": s.cardID,
						"error":   op.err.Error(),
					},
				)
			}
		}
		first = false
	}
}

// waitForSendQueueIdle blocks until any in-flight pump has drained. Callers
// must already have set s.done (no new enqueuers) so the idle state is
// sticky. Used by the seal paths, whose error contract requires their op to
// run inline as the queue head.
func (s *feishuCardStreamer) waitForSendQueueIdle() {
	for {
		s.mu.Lock()
		busy := s.sending
		s.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// streamerActiveLocked reports whether the streamer still has an unsealed
// card. Caller holds s.mu.
func (s *feishuCardStreamer) streamerActiveLocked() bool {
	return !s.done
}

// handleCardAction implements the CardKit v2 button callback
// (card.action.trigger, delivered over the websocket long connection). The
// streaming card's stop button used to route here: it synthesizes the "/stop"
// command as a regular inbound message so the existing command pipeline runs
// unchanged — including the confirmation reply and the card sealing with the
// "用户停止" verdict. Card callbacks carry no chat context, so the button
// embedded its chat_id in the callback value at render time.
// Button rendering was removed (2026-09-09, visual clutter); the handler
// stays so buttons on cards already sitting in chats still work.
func (c *FeishuChannel) handleCardAction(
	_ context.Context,
	event *callback.CardActionTriggerEvent,
) (*callback.CardActionTriggerResponse, error) {
	toast := func(typ, text string) *callback.CardActionTriggerResponse {
		return &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: typ, Content: text}}
	}
	if event == nil || event.Event == nil || event.Event.Action == nil {
		return toast("error", "无法识别的卡片操作"), nil
	}
	value := event.Event.Action.Value
	cmd, _ := value["cmd"].(string)
	chatID, _ := value["chat_id"].(string)
	qid, _ := value["qid"].(string)
	operatorOpenID := ""
	if event.Event.Operator != nil {
		operatorOpenID = event.Event.Operator.OpenID
	}
	contextMsgID := ""
	if event.Event.Context != nil {
		contextMsgID = event.Event.Context.OpenMessageID
	}
	// Every path below returns a toast to the user and used to be invisible
	// in logs — a dead stop button could not be told apart from a callback
	// that never arrived. Log the arrival and each refusal at info. The
	// context_msg_id field tracks whether the callback frame actually carries
	// the card's message id (observed empty in production on 2026-10-09,
	// which silently disabled the PATCH seal).
	logger.InfoCF("feishu", "card action received", map[string]any{
		"cmd":            cmd,
		"chat_id":        chatID,
		"operator":       operatorOpenID,
		"qid":            qid,
		"context_msg_id": contextMsgID,
	})

	// Resolve the operator through the same sender gate as typed messages;
	// a button click must never bypass the channel allowlist.
	sender := bus.SenderInfo{
		Platform:   "feishu",
		PlatformID: operatorOpenID,
	}
	if operatorOpenID != "" {
		sender.CanonicalID = identity.BuildCanonicalID("feishu", operatorOpenID)
	}
	if !c.IsAllowedSender(sender) {
		logger.WarnCF(
			"feishu",
			"card action refused: sender not in allowlist",
			map[string]any{"operator": operatorOpenID},
		)
		return toast("error", "无权执行此操作"), nil
	}

	switch cmd {
	case feishuStopCmd:
		if chatID == "" {
			logger.WarnCF("feishu", "card action refused: missing chat_id in callback value", nil)
			return toast("error", "卡片缺少会话信息"), nil
		}
		// The button only exists while a card streams, but a delayed click can
		// land after the turn sealed; refuse instead of stopping nothing.
		if !c.chatHasActiveStreamer(chatID) {
			logger.InfoCF(
				"feishu",
				"card action refused: no active streamer for chat",
				map[string]any{"chat_id": chatID},
			)
			return toast("info", "当前没有进行中的任务"), nil
		}
		inboundCtx := bus.InboundContext{
			Channel:  "feishu",
			ChatID:   chatID,
			SenderID: operatorOpenID,
		}
		// Detached context: the /stop processing is downstream of the callback
		// and must not be bound to the ws frame's lifetime.
		if err := c.HandleInboundContext(context.Background(), chatID, "/stop", nil, inboundCtx, sender); err != nil {
			logger.WarnCF("feishu", "stop button: /stop enqueue failed", map[string]any{
				"chat_id": chatID,
				"error":   err.Error(),
			})
			//nolint:nilerr // intentional: enqueue failure answers with a toast, not a transport error
			return toast("error", "停止指令发送失败"), nil
		}
		logger.InfoCF("feishu", "stop button clicked; /stop enqueued", map[string]any{
			"chat_id": chatID,
			"sender":  operatorOpenID,
		})
		return toast("success", "已发送停止指令"), nil
	case feishuApprovalApproveCmd, feishuApprovalAlwaysCmd, feishuApprovalDenyCmd:
		content, ok := feishuApprovalSynthContent(cmd)
		if !ok {
			return toast("error", "无法识别的审批操作"), nil
		}
		// Expired card (review P1): the agent-side wait is over — the engine
		// already denied fail-closed. Synthesizing /approve would only draw
		// an orphan receipt while the card sealed itself as "已批准",
		// lying about a verdict that never reached the engine. Seal as
		// ended instead; no inbound reply is sent.
		if peek := c.approvalCardRef(qid); peek != nil && peek.expired() {
			ref := c.takeApprovalCardRef(qid)
			go func(ref *feishuApprovalCardRef) {
				time.Sleep(500 * time.Millisecond)
				sealCtx, sealCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer sealCancel()
				c.sealApprovalCardVerdict(sealCtx, ref, feishuSealExpired)
			}(ref)
			logger.InfoCF("feishu", "approval card click after expiry; sealed as ended", map[string]any{
				"chat_id": chatID, "qid": qid,
			})
			return toast("info", "审批已结束（超时按拒绝处理）"), nil
		}
		if chatID == "" {
			logger.WarnCF("feishu", "approval card action refused: missing chat_id in callback value", nil)
			return toast("error", "卡片缺少会话信息"), nil
		}
		inboundCtx := bus.InboundContext{
			Channel:  "feishu",
			ChatID:   chatID,
			SenderID: operatorOpenID,
		}
		// Detached context (same as /stop): the approval reply is downstream
		// of the callback frame. The synthesized protocol token routes in the
		// agent pump BEFORE steering (tryHandleApprovalReply); a late click
		// after the question expired is dropped there with a receipt.
		if err := c.HandleInboundContext(context.Background(), chatID, content, nil, inboundCtx, sender); err != nil {
			logger.WarnCF("feishu", "approval card: reply enqueue failed", map[string]any{
				"chat_id": chatID,
				"cmd":     cmd,
				"error":   err.Error(),
			})
			//nolint:nilerr // intentional: enqueue failure answers with a toast, not a transport error
			return toast("error", "审批回复发送失败"), nil
		}
		// Seal the clicked card so the question cannot be answered twice.
		// The card is located through the qid registry (qid embedded in the
		// button value at render time) and replaced wholesale via the CardKit
		// card_id update (the card is born in streaming_mode and the sealed
		// card closes it — the streaming card's proven final-card lifecycle).
		// Feishu requires card updates to happen AFTER the callback response
		// is delivered: a synchronous update inside the handler is silently
		// dropped from delivery (observed 2026-10-09), so the seal runs
		// detached with a short head start for the response frame.
		approved := cmd != feishuApprovalDenyCmd
		if ref := c.takeApprovalCardRef(qid); ref != nil {
			go func(ref *feishuApprovalCardRef, approved bool) {
				time.Sleep(500 * time.Millisecond)
				sealCtx, sealCancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer sealCancel()
				c.sealApprovalCard(sealCtx, ref, approved)
			}(ref, approved)
		} else {
			logger.WarnCF("feishu", "approval card click: seal target not located", map[string]any{
				"chat_id": chatID, "qid": qid, "context_msg_id": contextMsgID,
			})
		}
		logger.InfoCF("feishu", "approval card clicked; reply enqueued", map[string]any{
			"chat_id": chatID,
			"cmd":     cmd,
			"sender":  operatorOpenID,
		})
		switch cmd {
		case feishuApprovalApproveCmd:
			return toast("success", "已批准，继续执行"), nil
		case feishuApprovalAlwaysCmd:
			return toast("success", "已批准；本会话内同类操作不再询问"), nil
		default:
			return toast("success", "已拒绝本次执行"), nil
		}
	default:
		logger.InfoCF("feishu", "card action ignored: unknown cmd", map[string]any{"cmd": cmd})
		return toast("info", "未知操作"), nil
	}
}

// chatHasActiveStreamer reports whether the chat still has an unsealed
// streaming card (i.e. a stoppable turn). Cards are keyed per session, so
// scan the map for any entry of this chat.
func (c *FeishuChannel) chatHasActiveStreamer(chatID string) bool {
	var active bool
	c.streams.Range(func(_, v any) bool {
		s, ok := v.(*feishuCardStreamer)
		if !ok || s.chatID != chatID {
			return true
		}
		s.mu.Lock()
		if s.streamerActiveLocked() {
			active = true
		}
		s.mu.Unlock()
		return !active
	})
	return active
}

// Update streams the current iteration's accumulated answer text into the
// card's answer element (below the pinned narration trail, see
// composeFeishuAnswer), throttled to feishuAnswerFlushInterval. The answer
// element is owned by the native typewriter: this method must never trigger
// a full-card refresh (that would replace the element mid-print and drop its
// streaming state).
//
// If Feishu closed the card's streaming mode while the turn was blocked (a
// human approval wait, a long tool run), element writes fail with 200850:
// reopen once and retry, and degrade to full-card refreshes if that fails —
// never fail the LLM call over a lost typewriter.
func (s *feishuCardStreamer) Update(ctx context.Context, content string) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.answer = content
	s.lastAt = time.Now()
	s.state.WaitingModel = false // answer text started arriving
	if s.phase != feishuPhaseAnswer {
		// The status line element is a div, which the element-content API
		// cannot write (code 300313); the phase reaches the card only through
		// panel refreshes and the final seal.
		s.setPhaseLocked(feishuPhaseAnswer)
		s.renderedPhase = feishuPhaseAnswer
	}
	if s.streamingLost {
		// Element streaming is gone server-side; the answer rides the
		// throttled full-card refreshes instead of the typewriter.
		s.panelDirty = true
		pump := s.refreshPanelLocked(ctx, "degraded answer refresh")
		s.mu.Unlock()
		s.pumpSends(pump, nil)
		return nil
	}
	// Compose + sanitize only on a write-through: chunks arrive far faster
	// than the flush interval and the regex scans the whole accumulated
	// answer, so doing it per throttled chunk was pure waste (O(n²) per turn).
	var (
		seq           int
		answerContent string
		pump          bool
		op            *feishuSendOp
	)
	throttled := time.Since(s.answerSentAt) < feishuAnswerFlushIntervalFor(len(s.answer))
	if !throttled {
		s.answerSentAt = time.Now()
		seq = s.nextSeqLocked()
		answerContent = sanitizeFeishuMarkdownImages(composeFeishuAnswer(s.state.Narration, s.answer))
		cardID := s.cardID
		// fatal op: the pump head's error returns to THIS caller (pre-queue
		// contract — a rejected answer write surfaces as a visible turn
		// failure); see pumpSends.
		op = &feishuSendOp{fatal: true}
		op.run = func() {
			op.err = s.tryAnswerElement(ctx, cardID, answerContent, seq)
		}
		pump = s.enqueueSendLocked(op)
	}
	s.mu.Unlock()

	if throttled {
		return nil
	}
	return s.pumpSends(pump, op)
}

// tryAnswerElement runs one typewriter element write with the 200850
// recovery chain (reopen once, retry, degrade) and returns the write error.
// Runs on the send pump — never under s.mu (only short internal takes).
func (s *feishuCardStreamer) tryAnswerElement(ctx context.Context, cardID, content string, seq int) error {
	err := s.streamContent(ctx, cardID, feishuAnswerElementID, content, seq)
	if err == nil || !errors.Is(err, errFeishuStreamingEnded) {
		return err
	}

	// 200850: reopen streaming mode (documented remedy: settings update with
	// streaming_mode=true), then retry the element write once.
	s.mu.Lock()
	if s.streamingLost || s.done {
		s.mu.Unlock()
		return nil
	}
	reopenSeq := s.nextSeqLocked()
	s.mu.Unlock()
	if reopenErr := s.reopenStreaming(ctx, cardID, reopenSeq); reopenErr != nil {
		s.degradeStreaming(ctx, reopenErr)
		return nil
	}
	s.mu.Lock()
	retrySeq := s.nextSeqLocked()
	s.mu.Unlock()
	if retryErr := s.streamContent(ctx, cardID, feishuAnswerElementID, content, retrySeq); retryErr != nil {
		s.degradeStreaming(ctx, retryErr)
	}
	return nil
}

// degradeStreaming marks the streamer as having lost element streaming and
// pushes one immediate full-card refresh carrying the answer so far, so the
// turn keeps rendering without the typewriter.
func (s *feishuCardStreamer) degradeStreaming(ctx context.Context, cause error) {
	s.mu.Lock()
	if s.streamingLost {
		s.mu.Unlock()
		return
	}
	s.streamingLost = true
	s.panelDirty = true
	s.panelSentAt = time.Time{} // force the next refresh through the throttle
	pump := s.enqueuePanelFlushLocked(ctx, "degraded full-card refresh")
	s.mu.Unlock()
	logger.WarnCF("feishu", "streaming card lost element streaming; degrading to full-card updates", map[string]any{
		"chat_id": s.chatID,
		"card_id": s.cardID,
		"error":   cause.Error(),
	})
	s.pumpSends(pump, nil)
}

// UpdateReasoning accumulates the in-progress reasoning round and refreshes
// the process panel (throttled).
func (s *feishuCardStreamer) UpdateReasoning(ctx context.Context, content string) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.lastAt = time.Now()
	s.setPhaseLocked(feishuPhaseThinking)
	s.state.WaitingModel = false // the model is thinking again, not waiting
	s.panelDirty = true
	if s.state.CurReasoning == "" {
		s.reasonAt = time.Now()
	}
	s.state.CurReasoning = content
	pump := s.refreshPanelLocked(ctx, "reasoning update")
	s.mu.Unlock()
	s.pumpSends(pump, nil)
	return nil
}

// FinalizeReasoning closes the current reasoning round into the panel history.
func (s *feishuCardStreamer) FinalizeReasoning(ctx context.Context, content string) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.lastAt = time.Now()
	if text := content; text != "" {
		s.state.CurReasoning = text
	}
	s.panelDirty = true
	if s.state.CurReasoning != "" {
		duration := time.Duration(0)
		if !s.reasonAt.IsZero() {
			duration = time.Since(s.reasonAt)
		}
		s.eventSeq++
		s.state.Rounds = append(s.state.Rounds, feishuReasoningRound{
			Text:     s.state.CurReasoning,
			Duration: duration,
			Seq:      s.eventSeq,
		})
		s.state.CurReasoning = ""
		s.reasonAt = time.Time{}
	}
	pump := s.refreshPanelLocked(ctx, "reasoning finalize")
	s.mu.Unlock()
	s.pumpSends(pump, nil)
	return nil
}

// AppendToolStep implements bus.ToolStepStreamer. A Running step replaces the
// live in-flight entry (rendered at the end of the panel timeline); a
// completed step clears it and joins the interleaved timeline. A completed
// KindText step marks an iteration boundary: besides its panel archive, the
// text is pinned to the narration trail above the answer slot.
func (s *feishuCardStreamer) AppendToolStep(ctx context.Context, step bus.ToolStep) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	s.lastAt = time.Now()
	s.setPhaseLocked(feishuPhaseThinking)
	s.panelDirty = true
	if step.Kind == bus.ToolStepKindProgress {
		// Progress beat (B3): a transient, replaceable status line — not a
		// narration pin, not a timeline archive. The write doubles as the
		// 200850 keep-alive (lastAt refresh + panel flush).
		s.state.ProgressNote = strings.TrimSpace(step.Result)
		pump := s.refreshPanelLocked(ctx, "progress note")
		s.mu.Unlock()
		s.pumpSends(pump, nil)
		return nil
	}
	if step.Kind == bus.ToolStepKindText && !step.Running {
		s.pinNarrationLocked(step.Result)
	}
	if step.Running {
		running := step
		s.state.RunningTool = &running
		s.state.WaitingModel = false
	} else {
		s.state.RunningTool = nil
		// Feedback delivered: the model now digests it before its next
		// reasoning round or answer text (pi-web-ui's "Waiting for the
		// model…" tail on the panel timeline).
		s.state.WaitingModel = true
		s.eventSeq++
		s.state.Tools = append(s.state.Tools, step)
		s.state.ToolSeqs = append(s.state.ToolSeqs, s.eventSeq)
	}
	pump := s.refreshPanelLocked(ctx, "tool step")
	s.mu.Unlock()
	s.pumpSends(pump, nil)
	return nil
}

// logPanelErr keeps panel refresh failures non-fatal: the panel is auxiliary
// and must never take the answer stream down with it — a returned error here
// would make the agent abort the whole streaming turn.
func (s *feishuCardStreamer) logPanelErr(op string, err error) {
	if err != nil {
		logger.WarnCF("feishu", "streaming panel refresh failed (answer stream continues)", map[string]any{
			"chat_id": s.chatID,
			"op":      op,
			"error":   err.Error(),
		})
	}
}

// refreshPanelLocked rebuilds the process panel in the card via a full card
// update, throttled to feishuPanelFlushInterval. A phase change (e.g. tools
// → answer) bypasses the throttle once so the status line reaches the card
// promptly. Caller holds s.mu; returns whether the caller must pump the
// send queue after releasing it — the CardKit call itself runs on the send
// pump, outside the lock (it used to hold s.mu for up to feishuCallTimeout,
// stalling the LLM stream callbacks on a slow Feishu API).
func (s *feishuCardStreamer) refreshPanelLocked(ctx context.Context, op string) bool {
	phaseChanged := s.phase != s.renderedPhase
	if !s.panelDirty && !phaseChanged {
		return false
	}
	if !phaseChanged && time.Since(s.panelSentAt) < feishuPanelFlushInterval {
		return false
	}
	// Without panel content a full-card refresh is only worth it to flip the
	// status line — or, once element streaming is lost, to carry the answer.
	if !s.state.hasPanelContent() && !phaseChanged && !s.streamingLost {
		return false
	}
	return s.enqueuePanelFlushLocked(ctx, op)
}

// enqueuePanelFlushLocked builds one full-card refresh and queues its
// updateCard call unconditionally (caller holds s.mu and has already passed
// the throttle guards). Panel failures are non-fatal by contract: they are
// logged here when the op runs and never propagate to the answer stream.
func (s *feishuCardStreamer) enqueuePanelFlushLocked(ctx context.Context, op string) bool {
	spinnerKey := s.spinnerKey
	card := buildFeishuCardWithinSize(func(panelBudget int) map[string]any {
		return buildFeishuRefreshCard(&s.state, s.answer, s.phase, panelBudget, spinnerKey)
	})
	if s.streamingLost {
		// The card is out of streaming mode server-side; carrying the
		// streaming config would try to re-enter it on every refresh.
		degradeFeishuCardConfig(card)
	}
	s.panelSentAt = time.Now()
	s.panelDirty = false
	s.renderedPhase = s.phase
	cardID := s.cardID
	seq := s.nextSeqLocked()
	panelOp := &feishuSendOp{run: func() {
		err := s.updateCard(ctx, cardID, card, seq)
		if err == nil {
			return
		}
		if spinnerKey != "" {
			// The refresh card is the only place the custom icon is used; a
			// rejection here most plausibly implicates it, so drop the key
			// and fall back to the standard icon for the rest of this
			// process.
			s.mu.Lock()
			s.ch.invalidateSpinnerIcon()
			s.spinnerKey = ""
			s.mu.Unlock()
		}
		s.logPanelErr(op, err)
	}}
	return s.enqueueSendLocked(panelOp)
}

// Finalize seals the card: full answer, collapsed panel, footer statistics,
// streaming mode off.
func (s *feishuCardStreamer) Finalize(ctx context.Context, content string) error {
	return s.FinalizeWithContext(ctx, content, nil)
}

func (s *feishuCardStreamer) FinalizeWithContext(ctx context.Context, content string, usage *bus.ContextUsage) error {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return nil
	}
	if content != "" {
		s.answer = content
	}
	if usage != nil {
		s.state.ContextUsed = usage.UsedTokens
		s.state.ContextTotal = usage.TotalTokens
		s.state.ContextOffset = usage.HistoryTokens
	}
	// The sealed card never shows the waiting-model tail.
	s.state.WaitingModel = false
	// The sealed card never shows a stale progress line either: the last
	// heartbeat beat ("⚠️ 进度：…") would contradict the "✓ 已完成" footer.
	s.state.ProgressNote = ""
	// Fold any in-progress reasoning round so the sealed panel is complete.
	if s.state.CurReasoning != "" {
		s.eventSeq++
		s.state.Rounds = append(s.state.Rounds, feishuReasoningRound{Text: s.state.CurReasoning, Seq: s.eventSeq})
		s.state.CurReasoning = ""
	}
	state := s.state
	answer := sanitizeFeishuMarkdownImages(s.answer)
	// Composed answer (narration trail + answer) clamped to the card budget
	// (B1): an oversized seal card is rejected by Feishu's 30KB cap and would
	// leave the card stuck in streaming mode forever — the remainder is
	// delivered as follow-up messages instead.
	composed := sanitizeFeishuMarkdownImages(composeFeishuAnswer(state.Narration, s.answer))
	inCard, remainder := clampFeishuAnswerForCard(composed, feishuAnswerCardBudget, feishuAnswerSplitNote)
	elapsed := time.Since(s.startAt)
	cardID := s.cardID
	streamingLost := s.streamingLost
	s.done = true
	s.mu.Unlock()
	defer s.ch.streams.CompareAndDelete(streamMapKey(s.chatID, s.sessionKey), s)

	card := buildFeishuFinalCardComposed(&state, inCard, answer, false, elapsed, "")

	// The seal's error contract (B1-B minimal fallback, remainder cut,
	// close sequencing) requires its op to run inline as the pump head:
	// done=true stopped every other enqueuer, so wait out any in-flight
	// pump, then enqueue+assign-seq in one critical section.
	s.waitForSendQueueIdle()
	s.mu.Lock()
	sealSeq := s.nextSeqLocked()
	sealOp := &feishuSendOp{fatal: true}
	sealOp.run = func() {
		err := s.updateCard(ctx, cardID, card, sealSeq)
		if err == nil {
			// Remainder of an oversized answer: best-effort follow-up
			// messages — never fail the LLM call over them (the card
			// already carries the head).
			s.deliverAnswerRemainder(ctx, remainder)
			return
		}
		// Last-resort seal (B1-B): retry with a minimal card (no panel,
		// hard-clamped answer) — it must always fit, so the card is sealed
		// even when the regular seal card is rejected.
		hardIn, hardRest := clampFeishuAnswerForCard(composed, feishuAnswerHardBudget, feishuAnswerCancelNote)
		minimal := buildFeishuMinimalFinalCard(&state, hardIn, false, elapsed, "")
		s.mu.Lock()
		retrySeq := s.nextSeqLocked()
		s.mu.Unlock()
		if retryErr := s.updateCard(ctx, cardID, minimal, retrySeq); retryErr != nil {
			sealOp.err = err
			return
		}
		// The minimal card carries only the first hard-budget slice, so the
		// remainder must restart from that cut — delivering the 24KB-budget
		// remainder here would silently drop the [hard, card) span.
		logger.WarnCF("feishu", "final seal card rejected; sealed via minimal card", map[string]any{
			"chat_id": s.chatID,
			"card_id": cardID,
			"error":   err.Error(),
		})
		s.deliverAnswerRemainder(ctx, hardRest)
	}
	pump := s.enqueueSendLocked(sealOp)
	s.mu.Unlock()
	if err := s.pumpSends(pump, sealOp); err != nil {
		return err
	}
	if streamingLost {
		// Streaming mode was already closed by the server; nothing to seal.
		return nil
	}
	closeOp := &feishuSendOp{fatal: true}
	var closeSeq int
	closeOp.run = func() {
		closeOp.err = s.closeStreaming(ctx, cardID, feishuCardSummary(answer), closeSeq)
	}
	s.mu.Lock()
	closeSeq = s.nextSeqLocked()
	pump = s.enqueueSendLocked(closeOp)
	s.mu.Unlock()
	err := s.pumpSends(pump, closeOp)
	return err
}

// deliverAnswerRemainder sends the clamped-off tail of an oversized answer
// as split follow-up messages (B1). Best effort: failures are logged and
// delivery stops at the first failing part.
func (s *feishuCardStreamer) deliverAnswerRemainder(ctx context.Context, remainder string) {
	if remainder == "" || s.deliverPart == nil {
		return
	}
	for i, part := range channels.SplitMessage(remainder, feishuRemainderPartRunes) {
		if err := s.deliverPart(ctx, s.chatID, part); err != nil {
			logger.WarnCF("feishu", "oversized answer remainder delivery failed", map[string]any{
				"chat_id": s.chatID,
				"part":    i + 1,
				"error":   err.Error(),
			})
			return
		}
	}
}

// Cancel seals the card in an interrupted state (best effort).
func (s *feishuCardStreamer) Cancel(ctx context.Context) {
	s.CancelWithReason(ctx, "")
}

// CancelWithReason implements bus.CancelReasonStreamer: the cause is shown on
// the sealed card's status line so users know why the reply stopped.
//
// A card that never showed any content (no answer text, no reasoning/tool
// panel, no narration) only ever rendered a spinner. Canceling such a card
// deletes its message instead of sealing an "⚠ 已中断" marker: transient
// pre-output failures (e.g. upstream 429 followed by a fallback) would
// otherwise litter the chat with interrupt cards the user never watched
// stream. If deletion fails, fall back to the normal seal.
func (s *feishuCardStreamer) CancelWithReason(ctx context.Context, reason string) {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	// The sealed card never shows the waiting-model tail; fold the
	// in-progress reasoning round so the panel stays consistent.
	s.state.WaitingModel = false
	s.state.ProgressNote = ""
	if s.state.CurReasoning != "" {
		s.eventSeq++
		s.state.Rounds = append(s.state.Rounds, feishuReasoningRound{Text: s.state.CurReasoning, Seq: s.eventSeq})
		s.state.CurReasoning = ""
	}
	state := s.state
	answer := sanitizeFeishuMarkdownImages(s.answer)
	composed := sanitizeFeishuMarkdownImages(composeFeishuAnswer(state.Narration, s.answer))
	// Cancel never split-delivers the clamped tail: the turn was interrupted,
	// the tail lives on in session history and can be resumed on request.
	inCard, _ := clampFeishuAnswerForCard(composed, feishuAnswerCardBudget, feishuAnswerCancelNote)
	elapsed := time.Since(s.startAt)
	cardID := s.cardID
	msgID := s.msgID
	emptyCard := strings.TrimSpace(answer) == "" &&
		!state.hasPanelContent() && len(state.Narration) == 0
	streamingLost := s.streamingLost
	if reason != "" {
		s.cancelReasn = reason
	}
	reason = s.cancelReasn
	s.aborted = true
	s.done = true
	s.mu.Unlock()
	defer s.ch.streams.CompareAndDelete(streamMapKey(s.chatID, s.sessionKey), s)

	// Cancel errors are best-effort (logged, never propagated) and done=true
	// stopped the other enqueuers, so the delete-or-seal + close pair queues
	// at the tail of the send pump in seq order.
	cancelOp := &feishuSendOp{}
	var cancelSeq int
	cancelOp.run = func() {
		if emptyCard && msgID != "" {
			derr := s.deleteMessage(ctx, s.chatID, msgID)
			if derr == nil {
				logger.DebugCF("feishu", "empty streaming card deleted instead of sealed", map[string]any{
					"chat_id": s.chatID,
					"reason":  reason,
				})
				return
			}
			logger.WarnCF("feishu", "empty streaming card delete failed; sealing instead", map[string]any{
				"chat_id": s.chatID,
				"error":   derr.Error(),
			})
		}

		card := buildFeishuFinalCardComposed(&state, inCard, answer, true, elapsed, reason)
		if err := s.updateCard(ctx, cardID, card, cancelSeq); err != nil {
			// Minimal-seal fallback (B1-B): retry without the panel so an
			// oversized cancel card cannot leave the card streaming forever.
			hardIn, _ := clampFeishuAnswerForCard(composed, feishuAnswerHardBudget, feishuAnswerCancelNote)
			minimal := buildFeishuMinimalFinalCard(&state, hardIn, true, elapsed, reason)
			s.mu.Lock()
			retrySeq := s.nextSeqLocked()
			s.mu.Unlock()
			if retryErr := s.updateCard(ctx, cardID, minimal, retrySeq); retryErr != nil {
				logger.WarnCF("feishu", "streaming card cancel seal failed", map[string]any{
					"chat_id": s.chatID,
					"error":   err.Error(),
				})
				return
			}
			logger.WarnCF("feishu", "cancel seal card rejected; sealed via minimal card", map[string]any{
				"chat_id": s.chatID,
				"card_id": cardID,
				"error":   err.Error(),
			})
		}
		if streamingLost {
			return // streaming mode was already closed by the server
		}
		s.mu.Lock()
		closeSeq := s.nextSeqLocked()
		s.mu.Unlock()
		_ = s.closeStreaming(ctx, cardID, feishuCardSummary(answer), closeSeq)
	}
	s.mu.Lock()
	cancelSeq = s.nextSeqLocked()
	pump := s.enqueueSendLocked(cancelOp)
	s.mu.Unlock()
	s.pumpSends(pump, nil)
}

func (s *feishuCardStreamer) SetModelName(modelName string) {
	s.mu.Lock()
	s.state.ModelName = modelName
	s.mu.Unlock()
}

// SetSegmentLabel tags this streamer's card as an auto-continue continuation
// segment; the label renders in the process panel header.
func (s *feishuCardStreamer) SetSegmentLabel(label string) {
	s.mu.Lock()
	s.state.SegmentLabel = label
	s.mu.Unlock()
}

func (s *feishuCardStreamer) SetTurnUsage(usage providers.UsageInfo) {
	s.mu.Lock()
	s.state.InputTokens = usage.PromptTokens
	s.state.OutputTokens = usage.CompletionTokens
	s.state.CachedTokens = usage.CachedTokens()
	s.mu.Unlock()
}

// --- CardKit API wrappers ---

// cardkitStreamContent pushes accumulated text into one card element with a
// monotonic sequence (Feishu requires increasing sequence numbers while the
// card is in streaming mode).
func (c *FeishuChannel) cardkitStreamContent(
	ctx context.Context,
	cardID, elementID, content string,
	sequence int,
) error {
	ctx, cancel := context.WithTimeout(ctx, feishuCallTimeout)
	defer cancel()

	req := larkcardkit.NewContentCardElementReqBuilder().
		CardId(cardID).
		ElementId(elementID).
		Body(larkcardkit.NewContentCardElementReqBodyBuilder().
			Content(content).
			Sequence(sequence).
			Build()).
		Build()
	resp, err := c.client.Cardkit.V1.CardElement.Content(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu stream content: %w", channels.ErrTemporary)
	}
	if !resp.Success() {
		c.invalidateTokenOnAuthError(resp.Code)
		if resp.Code == 300309 {
			// Card already sealed (Finalize/Cancel raced this in-flight update).
			// The sealed card carries the full answer, so this late update is
			// redundant — swallow instead of failing the whole LLM call.
			return nil
		}
		if resp.Code == feishuCodeStreamingTimeout {
			// Streaming mode auto-closed server-side (e.g. a long approval
			// wait with no element writes). Never ErrTemporary: failing the
			// LLM call over a lost typewriter kills the whole turn.
			return errFeishuStreamingEnded
		}
		return fmt.Errorf(
			"feishu stream content api error (code=%d msg=%s): %w",
			resp.Code,
			resp.Msg,
			channels.ErrTemporary,
		)
	}
	return nil
}

// cardkitUpdateCard replaces the whole card content (used for panel refreshes
// and the final seal). Feishu caps the card JSON at 30KB — reject locally with
// a clear error so callers can degrade instead of hitting an opaque API error.
func (c *FeishuChannel) cardkitUpdateCard(ctx context.Context, cardID string, card map[string]any, sequence int) error {
	cardJSON, err := json.Marshal(card)
	if err != nil {
		return fmt.Errorf("feishu cardkit update: marshal card: %w", err)
	}
	return c.cardkitUpdateCardJSON(ctx, cardID, string(cardJSON), sequence)
}

// cardkitUpdateCardJSON is the pre-marshaled form of cardkitUpdateCard: a
// full-card replacement on the CardKit entity keyed by card_id. This is the
// ONLY update path with verified whole-card replace semantics for schema-2.0
// cards — Im.Message.Patch reports success but only partially applies
// (header replaces, body elements survive; observed 2026-10-09).
func (c *FeishuChannel) cardkitUpdateCardJSON(ctx context.Context, cardID, cardJSON string, sequence int) error {
	ctx, cancel := context.WithTimeout(ctx, feishuCallTimeout)
	defer cancel()

	if len(cardJSON) > 30000 {
		return fmt.Errorf("feishu cardkit update: card json %d bytes exceeds Feishu 30KB limit", len(cardJSON))
	}
	req := larkcardkit.NewUpdateCardReqBuilder().
		CardId(cardID).
		Body(larkcardkit.NewUpdateCardReqBodyBuilder().
			Card(larkcardkit.NewCardBuilder().
				Type("card_json").
				Data(cardJSON).
				Build()).
			Sequence(sequence).
			Build()).
		Build()
	resp, err := c.client.Cardkit.V1.Card.Update(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu cardkit update: %w", channels.ErrTemporary)
	}
	if !resp.Success() {
		c.invalidateTokenOnAuthError(resp.Code)
		return fmt.Errorf(
			"feishu cardkit update api error (code=%d msg=%s): %w",
			resp.Code,
			resp.Msg,
			channels.ErrTemporary,
		)
	}
	return nil
}

// deliverCardOrText sends one content part as an interactive card message,
// falling back to plain text when the card send is rejected (table limits
// etc.). Used for oversized-answer remainders split out of the sealed card
// (B1); deliberately below the tool-feedback machinery so remainder parts
// can never hijack a tracked progress message.
func (c *FeishuChannel) deliverCardOrText(ctx context.Context, chatID, content string) error {
	if cardContent, err := buildMarkdownCard(content); err == nil {
		if _, sendErr := c.sendCard(ctx, chatID, cardContent); sendErr == nil {
			return nil
		}
	}
	_, err := c.sendText(ctx, chatID, content)
	return err
}

// cardkitCloseStreaming turns streaming mode off and sets the card summary.
func (c *FeishuChannel) cardkitCloseStreaming(
	ctx context.Context,
	cardID string,
	summary map[string]any,
	sequence int,
) error {
	ctx, cancel := context.WithTimeout(ctx, feishuCallTimeout)
	defer cancel()

	settings := map[string]any{
		"config": map[string]any{
			"streaming_mode": false,
			"summary":        summary,
		},
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("feishu cardkit settings: marshal: %w", err)
	}
	req := larkcardkit.NewSettingsCardReqBuilder().
		CardId(cardID).
		Body(larkcardkit.NewSettingsCardReqBodyBuilder().
			Settings(string(settingsJSON)).
			Sequence(sequence).
			Build()).
		Build()
	resp, err := c.client.Cardkit.V1.Card.Settings(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu cardkit settings: %w", channels.ErrTemporary)
	}
	if !resp.Success() {
		c.invalidateTokenOnAuthError(resp.Code)
		if resp.Code == feishuCodeStreamingTimeout {
			// Streaming mode already closed server-side — that is exactly
			// what this call wanted; treat as success.
			return nil
		}
		return fmt.Errorf(
			"feishu cardkit settings api error (code=%d msg=%s): %w",
			resp.Code,
			resp.Msg,
			channels.ErrTemporary,
		)
	}
	return nil
}

// cardkitReopenStreaming re-enables streaming mode after Feishu closed it
// for inactivity (element writes fail with code 200850). The documented
// remedy is a card settings update setting streaming_mode back to true.
func (c *FeishuChannel) cardkitReopenStreaming(ctx context.Context, cardID string, sequence int) error {
	ctx, cancel := context.WithTimeout(ctx, feishuCallTimeout)
	defer cancel()

	settings := map[string]any{
		"config": map[string]any{"streaming_mode": true},
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("feishu cardkit reopen streaming: marshal: %w", err)
	}
	req := larkcardkit.NewSettingsCardReqBuilder().
		CardId(cardID).
		Body(larkcardkit.NewSettingsCardReqBodyBuilder().
			Settings(string(settingsJSON)).
			Sequence(sequence).
			Build()).
		Build()
	resp, err := c.client.Cardkit.V1.Card.Settings(ctx, req)
	if err != nil {
		return fmt.Errorf("feishu cardkit reopen streaming: %w", channels.ErrTemporary)
	}
	if !resp.Success() {
		c.invalidateTokenOnAuthError(resp.Code)
		return fmt.Errorf(
			"feishu cardkit reopen streaming api error (code=%d msg=%s): %w",
			resp.Code,
			resp.Msg,
			channels.ErrTemporary,
		)
	}
	return nil
}

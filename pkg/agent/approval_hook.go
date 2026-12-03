package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/channels"
	"github.com/dddpeter/limulus/pkg/commands"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/constants"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/memory"
	"github.com/dddpeter/limulus/pkg/session"
)

// HITL 工具审批钩子（fork，agentscope-go borrowing §一，
// docs/design/agentscope-go-borrowing-analysis.zh.md）。它是
// builtinHookRegistry 的第一个内置消费者：config
//
//	"hooks": {"builtins": {"approval": {"enabled": true, "config": {
//	    "ask_patterns": ["git push", "tool:write_file"],
//	    "timeout_ms": 300000
//	}}}}
//
// 设计要点：
//   - 只加 Ask 层：ask_patterns 默认空 = 钩子放行一切，行为与未启用时完
//     全一致（守住开放默认三件套）；deny patterns 仍在工具内部生效且永
//     远是最终裁决（审批通过后工具自身的 deny 检查照样拒绝）。
//   - fail-closed（借 agentscope 原则 "Do not silently approve a tool
//     because an execution path cannot request confirmation"）：无交互通
//     道的会话（cron/心跳，channel 为空或 internal）Ask 命中时立即拒绝；
//     等待超时同样拒绝。绝不静默放行。
//   - 审批回答的入站路由排在 steering 之前（agent.go 消息泵），
//     /approve /deny 不进模型上下文。
//   - 等待挂在 turnCtx 上：hard abort 立即返回拒绝，不留僵尸等待。
const (
	approvalHookName = "approval"

	// defaultApprovalTimeout is sized for IM turnarounds, not local tools.
	defaultApprovalTimeout = 5 * time.Minute

	// approvalAskPreviewRunes bounds the command/args preview in the ask
	// message so a huge tool call cannot blow up the chat bubble.
	approvalAskPreviewRunes = 200

	// approvalDenyReasonMaxRunes bounds the optional /deny reason so a giant
	// paste cannot blow up the denied tool result (octop caps decision
	// messages at 8000 chars; a refusal reason needs far less).
	approvalDenyReasonMaxRunes = 2000
)

// Approval text wire format — the web frontend parses these exact strings
// (web/frontend/src/features/chat/approval.ts: ASK_PREFIX / ASK_REPLY_PREFIX
// / matchApprovalReceipt). They are a cross-language contract, not copy:
// changing a word here silently breaks v0 fallback parsing and receipt
// pairing on old clients. Keep in sync with approval.ts and the pinned
// contract test (TestApprovalWireFormatPinned).
const (
	// ApprovalAskPrefix opens the plain-text approval question; the tool
	// name follows on the same line.
	ApprovalAskPrefix = "⚠️ 需要批准：即将执行工具 "
	// ApprovalReplyHintPrefix opens the reply-hint line of the ask.
	ApprovalReplyHintPrefix = "回复 /approve"
	// ApprovalReceiptAlwaysPrefix opens the always-allow receipt line
	// (publishApprovalReceipt / publishTimeoutReceipt).
	ApprovalReceiptAlwaysPrefix    = "✅ 已批准；本会话内命中规则"
	ApprovalReceiptAllowAllPrefix  = "✅ 已批准；本会话内所有审批将自动放行"
	ApprovalReceiptApprovedExact   = "✅ 已批准，继续执行。"
	ApprovalReceiptDeniedExact     = "⛔ 已拒绝本次工具执行。"
	ApprovalReceiptTimeoutPrefix   = "⛔ 审批超时"
	ApprovalReceiptNoPendingPrefix = "当前没有待批准的操作"
	// ApprovalReceiptRevokedExact answers "/approve off": the session's
	// auto-pass tiers (allow_all + always rules) are cleared; gated calls
	// ask again from now on.
	ApprovalReceiptRevokedExact = "🔓 已撤销本会话的自动放行（全部允许与规则放行均已清除），后续审批将重新询问。"
)

// approvalHookConfig is the hooks.builtins.approval.config payload.
type approvalHookConfig struct {
	// AskPatterns 决定哪些调用需要用户批准，语义对齐
	// tools.exec.custom_deny_patterns（正则）：`tool:` 前缀匹配工具名，
	// 其余匹配 exec 的命令串（仅对 exec 工具生效）。默认空 = 放行一切。
	AskPatterns []string `json:"ask_patterns"`
	// InheritExecDenyPatterns pulls tools.exec.custom_deny_patterns into the
	// ask set at mount, so ONE pattern list powers approval gating: hits ask
	// the user, an /approve lets them run. Keep
	// tools.exec.enable_custom_deny_patterns false while this is on — with
	// exec enforcement active an approved command would still be
	// hard-rejected inside exec (mount logs a warning). This is the
	// single-list recipe; explicit ask_patterns is then unnecessary.
	InheritExecDenyPatterns bool `json:"inherit_exec_deny_patterns"`
	// HardDenyPatterns: hits are rejected outright — no ask, no session
	// rule bypass (optional irreducible floor; default empty = everything
	// matched is askable). Same syntax as ask patterns.
	HardDenyPatterns []string `json:"hard_deny_patterns"`
	// TimeoutMS 等待用户回复的上限，超时按拒绝处理。默认 300000。
	// 挂载时 HookManager 的全局 approval 超时会自动抬高到不低于该值。
	TimeoutMS int `json:"timeout_ms"`
}

// approvalReply carries the user's answer; always asks the waiter's owner
// to remember the matched rule for the rest of the session. reason carries
// the optional text typed after /deny (octop borrowing §二): it flows into
// the denied tool result so the model learns WHY the user refused.
// allowAll (octop borrowing §一) switches the session to the allow_all tier:
// every later ask auto-approves, TTL-bounded.
type approvalReply struct {
	approved bool
	always   bool
	allowAll bool
	reason   string
}

// approvalAnswer is parseApprovalReply's outcome: an explicit user answer
// to a pending approval question, tier-tagged.
type approvalAnswer struct {
	ok       bool
	approved bool
	always   bool   // "/approve always" — promote the matched pattern (allow_tools)
	allowAll bool   // "/approve all" — session-wide allow_all tier
	revoke   bool   // "/approve off" — drop the session's auto-pass tiers (not an answer to a pending)
	reason   string // "/deny <reason>"
}

// pendingApproval is one session's in-flight approval waiter. channel/chatID
// pin WHERE the question was asked: replies arriving from a different
// channel/chat are not accepted as answers (M1 hardening) — they keep
// flowing to steering instead. pattern is the ask pattern that matched, so
// an "always" answer can promote exactly that rule to session scope.
// mu+resolved close the late-reply window (ask_user review-P3-2 pattern):
// once the waiter's owner has decided (answer / timeout / abort), the pump
// must neither deliver into the buffer nor register session tiers for the
// retired waiter.
type pendingApproval struct {
	resolve  chan approvalReply
	channel  string
	chatID   string
	senderID string // who triggered the gated call (octop §三-4: group chats pin answers to them)
	pattern  string
	mu       sync.Mutex
	resolved bool
}

// approvalSessionRuleTTL bounds how long an "always" answer keeps
// auto-approving its rule: session-scoped, in-memory, expired rather than
// persisted — a restart or a quiet half-day re-arms the question.
const approvalSessionRuleTTL = 6 * time.Hour

// sessionRuleSet holds one session's always-allow ask patterns.
type sessionRuleSet struct {
	mu            sync.Mutex
	rules         map[string]time.Time // ask pattern -> expiry (allow_tools tier)
	allowAllUntil time.Time            // allow_all tier expiry (octop borrowing §一)
}

// askRule pairs a compiled ask regex with its configured pattern text; the
// text is what session always-rules remember and report back to the user.
type askRule struct {
	pattern string
	re      *regexp.Regexp
}

// approvalHook implements ToolApprover for config-driven HITL approval.
type approvalHook struct {
	commandAsk      []askRule // matched against the exec command string
	toolAsk         []askRule // matched against the tool name ("tool:" prefix)
	hardDenyCommand []askRule // hard floor: matched against the command, rejected without asking
	hardDenyTool    []askRule // hard floor: matched against the tool name
	inheritExecDeny bool      // pull tools.exec.custom_deny_patterns at mount
	timeout         time.Duration
	pending         sync.Map // sessionKey -> *pendingApproval
	sessionRules    sync.Map // sessionKey -> *sessionRuleSet (always-allow, TTL-bounded)
}

// hasAnyAskSurface reports whether the hook can ever ask a question or
// hard-deny (ask rules, hard-deny rules, or inherited exec deny). With an
// empty surface the hook never creates a pending, so consuming orphan
// protocol words would swallow ordinary chat ("同意"/"批准" as a standalone
// reply) for zero benefit — behave exactly like a disabled hook instead
// (configuration.zh.md contract: 空 ask_patterns = 行为与未启用完全一致).
func (h *approvalHook) hasAnyAskSurface() bool {
	return len(h.commandAsk) > 0 || len(h.toolAsk) > 0 ||
		len(h.hardDenyCommand) > 0 || len(h.hardDenyTool) > 0 || h.inheritExecDeny
}

func init() {
	if err := RegisterBuiltinHook(approvalHookName, func(ctx context.Context, spec config.BuiltinHookConfig) (any, error) {
		return newApprovalHookFromConfig(spec.Config)
	}); err != nil {
		// Only reachable on duplicate registration — a programmer error.
		panic(err)
	}
}

func newApprovalHookFromConfig(raw json.RawMessage) (*approvalHook, error) {
	var cfg approvalHookConfig
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("approval hook config: %w", err)
		}
	}
	h := &approvalHook{timeout: defaultApprovalTimeout, inheritExecDeny: cfg.InheritExecDenyPatterns}
	if cfg.TimeoutMS > 0 {
		h.timeout = time.Duration(cfg.TimeoutMS) * time.Millisecond
	}
	// compileRules turns pattern text into ask rules, splitting "tool:"
	// prefixed patterns (matched against the tool name) from command
	// patterns (matched against the exec command string).
	compileRules := func(patterns []string) ([]askRule, []askRule, error) {
		var command, tool []askRule
		for _, pattern := range patterns {
			pattern = strings.TrimSpace(pattern)
			if pattern == "" {
				continue
			}
			if pattern == "tool:" {
				return nil, nil, fmt.Errorf(`approval pattern "tool:" is missing the tool name after the prefix`)
			}
			if rest, ok := strings.CutPrefix(pattern, "tool:"); ok && strings.TrimSpace(rest) != "" {
				re, err := regexp.Compile(strings.TrimSpace(rest))
				if err != nil {
					return nil, nil, fmt.Errorf("approval tool pattern %q: %w", pattern, err)
				}
				tool = append(tool, askRule{pattern: pattern, re: re})
				continue
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, nil, fmt.Errorf("approval pattern %q: %w", pattern, err)
			}
			command = append(command, askRule{pattern: pattern, re: re})
		}
		return command, tool, nil
	}
	cmdRules, toolRules, err := compileRules(cfg.AskPatterns)
	if err != nil {
		return nil, err
	}
	h.commandAsk = cmdRules
	h.toolAsk = toolRules
	hardCmd, hardTool, err := compileRules(cfg.HardDenyPatterns)
	if err != nil {
		return nil, err
	}
	h.hardDenyCommand = hardCmd
	h.hardDenyTool = hardTool
	return h, nil
}

// inheritExecDenyPatterns compiles tools.exec.custom_deny_patterns into the
// ask set (deduped against existing rules by pattern text), powering the
// single-list recipe: one pattern list, approval-gated. Invalid regexes are
// skipped with a loud warning (fail-soft per pattern — a typo must not
// disable the whole hook) and reported in the returned count.
func (h *approvalHook) inheritExecDenyPatterns(cfg *config.Config) int {
	if cfg == nil || len(cfg.Tools.Exec.CustomDenyPatterns) == 0 {
		return 0
	}
	existing := make(map[string]bool, len(h.commandAsk)+len(h.toolAsk))
	for _, r := range h.toolAsk {
		existing[r.pattern] = true
	}
	for _, r := range h.commandAsk {
		existing[r.pattern] = true
	}
	added, skipped := 0, 0
	for _, pattern := range cfg.Tools.Exec.CustomDenyPatterns {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" || existing[pattern] {
			continue
		}
		if pattern == "tool:" {
			logger.WarnCF("agent", "Skipping invalid inherited approval pattern", map[string]any{
				"pattern": pattern, "error": `"tool:" is missing the tool name`,
			})
			skipped++
			continue
		}
		if rest, ok := strings.CutPrefix(pattern, "tool:"); ok && strings.TrimSpace(rest) != "" {
			re, err := regexp.Compile(strings.TrimSpace(rest))
			if err != nil {
				logger.WarnCF("agent", "Skipping invalid inherited approval pattern", map[string]any{
					"pattern": pattern, "error": err.Error(),
				})
				skipped++
				continue
			}
			h.toolAsk = append(h.toolAsk, askRule{pattern: pattern, re: re})
			existing[pattern] = true
			added++
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			logger.WarnCF("agent", "Skipping invalid inherited approval pattern", map[string]any{
				"pattern": pattern, "error": err.Error(),
			})
			skipped++
			continue
		}
		h.commandAsk = append(h.commandAsk, askRule{pattern: pattern, re: re})
		existing[pattern] = true
		added++
	}
	if added > 0 {
		logger.InfoCF("agent", "Inherited exec deny patterns as approval ask rules", map[string]any{
			"inherited": added, "skipped_invalid": skipped,
			"exec_custom_deny_enabled": cfg.Tools.Exec.EnableCustomDenyPatterns,
		})
	}
	if cfg.Tools.Exec.EnableCustomDenyPatterns && added > 0 {
		logger.WarnCF(
			"agent",
			"Exec deny enforcement is ALSO active for the inherited patterns; approved commands will still be hard-rejected inside exec — set tools.exec.enable_custom_deny_patterns=false for the single-list approval recipe",
			map[string]any{},
		)
	}
	return added
}

// matchRules returns the first matching rule's pattern, or "". Phases stay
// separate: tool rules only match the tool name, command rules only match
// the exec command string — a command whose text merely names a tool must
// not trip a "tool:" rule (and vice versa).
func matchRules(toolRules, commandRules []askRule, tool string, args map[string]any) string {
	for _, rule := range toolRules {
		if rule.re.MatchString(tool) {
			return rule.pattern
		}
	}
	command, _ := args["command"].(string)
	if strings.TrimSpace(command) == "" {
		return ""
	}
	for _, rule := range commandRules {
		if rule.re.MatchString(command) {
			return rule.pattern
		}
	}
	return ""
}

// matchedAskPattern returns the ask pattern that requires approval for this
// call, or "" when the call needs none.
func (h *approvalHook) matchedAskPattern(tool string, args map[string]any) string {
	return matchRules(h.toolAsk, h.commandAsk, tool, args)
}

// matchedHardDeny returns the hard-deny pattern that forbids this call, or
// "". Hard-deny rules checked before everything else: no ask, no session
// rule bypass.
func (h *approvalHook) matchedHardDeny(tool string, args map[string]any) string {
	if len(h.hardDenyCommand) == 0 && len(h.hardDenyTool) == 0 {
		return ""
	}
	return matchRules(h.hardDenyTool, h.hardDenyCommand, tool, args)
}

// ruleActive reports whether the session carries a live auto-approve
// tier for the pattern: allow_all first (every ask pattern passes), then a
// per-pattern always rule; both pruned lazily on expiry.
func (h *approvalHook) ruleActive(sessionKey, pattern string) bool {
	loaded, ok := h.sessionRules.Load(sessionKey)
	if !ok {
		return false
	}
	set, ok := loaded.(*sessionRuleSet)
	if !ok {
		return false
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	if set.allowAllActiveLocked() {
		return true
	}
	expiry, ok := set.rules[pattern]
	if !ok {
		return false
	}
	if time.Now().After(expiry) {
		delete(set.rules, pattern)
		return false
	}
	return true
}

// allowAllActiveLocked reports whether the session-wide allow_all tier is
// live, pruning it lazily on expiry. Caller holds set.mu.
func (set *sessionRuleSet) allowAllActiveLocked() bool {
	if set.allowAllUntil.IsZero() {
		return false
	}
	if time.Now().After(set.allowAllUntil) {
		set.allowAllUntil = time.Time{}
		return false
	}
	return true
}

// allowAllActive reports whether the session is on the allow_all tier.
func (h *approvalHook) allowAllActive(sessionKey string) bool {
	loaded, ok := h.sessionRules.Load(sessionKey)
	if !ok {
		return false
	}
	set, ok := loaded.(*sessionRuleSet)
	if !ok {
		return false
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	return set.allowAllActiveLocked()
}

// setAllowAll switches the session to the allow_all tier for the TTL —
// every later ask pattern auto-approves without asking. Hard-deny rules
// sit above every tier and are unaffected.
func (h *approvalHook) setAllowAll(sessionKey string) {
	loaded, _ := h.sessionRules.LoadOrStore(sessionKey, &sessionRuleSet{rules: make(map[string]time.Time)})
	set, ok := loaded.(*sessionRuleSet)
	if !ok {
		return
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	set.allowAllUntil = time.Now().Add(approvalSessionRuleTTL)
}

// revokeSessionTiers clears the session's allow_all tier and always rules
// at once ("/approve off"): blanket approval must be revocable on demand,
// not just TTL-bounded. Reports whether anything was actually active.
func (h *approvalHook) revokeSessionTiers(sessionKey string) bool {
	loaded, ok := h.sessionRules.Load(sessionKey)
	if !ok {
		return false
	}
	set, ok := loaded.(*sessionRuleSet)
	if !ok {
		return false
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	active := !set.allowAllUntil.IsZero() || len(set.rules) > 0
	set.allowAllUntil = time.Time{}
	set.rules = make(map[string]time.Time)
	return active
}

// addSessionRule promotes an ask pattern to session-scope auto-approve.
func (h *approvalHook) addSessionRule(sessionKey, pattern string) {
	loaded, _ := h.sessionRules.LoadOrStore(sessionKey, &sessionRuleSet{rules: make(map[string]time.Time)})
	set, ok := loaded.(*sessionRuleSet)
	if !ok {
		return
	}
	set.mu.Lock()
	defer set.mu.Unlock()
	set.rules[pattern] = time.Now().Add(approvalSessionRuleTTL)
}

// ApproveTool implements ToolApprover. Runs inside HookManager's
// approval-timeout goroutine wrapper; the hook's own timer is the real
// control, and loadConfiguredHooks raises the manager timeout to match.
func (h *approvalHook) ApproveTool(ctx context.Context, req *ToolApprovalRequest) (ApprovalDecision, error) {
	if req == nil {
		return ApprovalDecision{Approved: true}, nil
	}
	// Hard floor first: matches are rejected outright — no ask, no session
	// rule bypass, interactive or not.
	if hard := h.matchedHardDeny(req.Tool, req.Arguments); hard != "" {
		return ApprovalDecision{
			Approved: false,
			Reason: fmt.Sprintf(
				"tool %q matches hard-deny rule %q; this call is not approvable and must not be retried as-is.",
				req.Tool,
				hard,
			),
		}, nil
	}
	pattern := h.matchedAskPattern(req.Tool, req.Arguments)
	if pattern == "" {
		return ApprovalDecision{Approved: true}, nil
	}

	// Fail-closed for sessions with no interactive channel (cron/heartbeat
	// turns arrive on cli/system/subagent): never wait, never approve.
	channel, chatID := approvalRequestTarget(req)
	// Who triggered the gated call (review P2): group chats pin the
	// answer to this user so another member cannot approve their
	// destructive operation — same policy as ask_user (§三-4): direct
	// chats and identity-less channels stay permissive.
	_, _, askedSender := approvalRequestTargetFull(req)
	if channel == "" || constants.IsInternalChannel(channel) {
		return ApprovalDecision{
			Approved: false,
			Reason: fmt.Sprintf(
				"tool %q matched an approval rule, but this session has no interactive channel (background/cron turn); denied fail-closed. Use a different approach, or let the user run it in an interactive session.",
				req.Tool,
			),
		}, nil
	}

	sessionKey := req.Meta.SessionKey
	if sessionKey == "" {
		return ApprovalDecision{
			Approved: false,
			Reason:   "approval request has no session key; denied fail-closed",
		}, nil
	}

	// Session-scoped always-allow (from a previous "/approve always"):
	// auto-approve without asking. TTL-bounded in-memory only.
	if h.ruleActive(sessionKey, pattern) {
		logger.DebugCF("agent", "Approval auto-allowed by session rule", map[string]any{
			"session_key": sessionKey,
			"pattern":     pattern,
			"tool":        req.Tool,
		})
		return ApprovalDecision{Approved: true}, nil
	}

	resolve := make(chan approvalReply, 1)
	waiter := &pendingApproval{
		resolve:  resolve,
		channel:  channel,
		chatID:   chatID,
		senderID: askedSender,
		pattern:  pattern,
	}
	if prev, loaded := h.pending.Swap(sessionKey, waiter); loaded {
		// The tool loop is serial per session, so this only happens with a
		// misbehaving parallel path: deny the stale waiter instead of
		// leaving it dangling.
		if p, ok := prev.(*pendingApproval); ok {
			// Retire the stale waiter FIRST (mu+resolved, ask_user pattern):
			// a racing reply must neither be delivered into its buffer nor
			// ack a waiter that is being retired.
			p.mu.Lock()
			p.resolved = true
			p.mu.Unlock()
			select {
			case p.resolve <- approvalReply{approved: false}:
			default:
			}
		}
	}

	// Pending-approval marker (web approval card): the ask itself is
	// outbound-only and never enters the transcript, so a web page reload
	// mid-approval would lose the card. The marker restores it from the
	// session API; cleared on every exit path below (reply / abort / timeout).
	clearMarker := func() {}
	if al := AgentLoopFromContext(ctx); al != nil {
		if ms := approvalMarkerStoreFor(al, req.Meta.AgentID); ms != nil {
			ms.MarkApprovalPending(memory.ApprovalMarker{
				SessionKey: sessionKey,
				AgentID:    req.Meta.AgentID,
				Tool:       req.Tool,
				Preview:    approvalCallPreview(req),
				TimeoutMs:  h.timeout.Milliseconds(),
			})
			clearMarker = func() { ms.ClearApprovalPending(sessionKey) }
		}
	}

	// finish retires the waiter BEFORE any exit side effect (timeout-receipt
	// publish, marker clear, return) — ask_user's review-P3-2 pattern. The
	// old deferred-only cleanup left the timeout-receipt window (up to 5s of
	// blocking publish) wide open: tryHandleApprovalReply could still Load
	// the pending, deliver a reply, publish "已批准" and register
	// allow_all/session rules for a decision that had already timed out
	// fail-closed. With resolved set the pump side can neither deliver nor
	// register tiers; the deferred finish below is a safety net — every
	// branch calls finish first.
	finish := func() {
		waiter.mu.Lock()
		waiter.resolved = true
		waiter.mu.Unlock()
		h.pending.CompareAndDelete(sessionKey, waiter)
		clearMarker()
	}
	defer finish()

	h.publishAsk(ctx, req, channel, chatID)

	// decisionFor renders the engine verdict from a consumed reply (shared
	// by the direct pickup and the post-retire drains below).
	decisionFor := func(reply approvalReply) ApprovalDecision {
		if !reply.approved {
			reason := fmt.Sprintf("user denied %q via approval reply", req.Tool)
			if reply.reason != "" {
				reason = fmt.Sprintf("user denied %q via approval reply: %s", req.Tool, reply.reason)
			}
			return ApprovalDecision{Approved: false, Reason: reason}
		}
		return ApprovalDecision{Approved: true}
	}

	timer := time.NewTimer(h.timeout)
	defer timer.Stop()
	select {
	case reply := <-resolve:
		finish()
		return decisionFor(reply), nil
	case <-ctx.Done():
		// Retire FIRST, then drain (ask_user review P3-A pattern): with
		// resolved set no racing reply can be delivered or acked anymore, so
		// the drain is the LAST legal pickup — a reply that raced into the
		// buffer before the flag still wins over the abort.
		finish()
		select {
		case reply := <-resolve:
			return decisionFor(reply), nil
		default:
		}
		return ApprovalDecision{
			Approved: false,
			Reason:   fmt.Sprintf("approval wait for %q was canceled (turn aborted); denied fail-closed", req.Tool),
		}, nil
	case <-timer.C:
		// Same retire-then-drain order: an on-time answer that raced into
		// the buffer before the flag still beats the timer; only a genuinely
		// empty buffer takes the timeout path. pending is already removed by
		// finish(), so during the timeout-receipt publish below a late reply
		// can only hit the orphan branch — it can no longer register any
		// session tier.
		finish()
		select {
		case reply := <-resolve:
			return decisionFor(reply), nil
		default:
		}
		// fail-closed 超时对用户可见：向提问的渠道发拒绝回执（此前超时只
		// 写进 deny reason，用户端的审批提示永远悬着）。web 审批卡靠这条
		// 回执封存；飞书交互卡不识别该文本、仍需点按钮才会封卡（超时封卡
		// 为后续工作，见设计文档 §6）。
		h.publishTimeoutReceipt(ctx, req, channel, chatID)
		return ApprovalDecision{
			Approved: false,
			Reason: fmt.Sprintf(
				"approval for %q timed out after %s without a user reply; denied fail-closed",
				req.Tool,
				h.timeout,
			),
		}, nil
	}
}

// approvalRequestTargetFull additionally extracts the sender who
// triggered the gated call (for group-chat answer pinning).
func approvalRequestTargetFull(req *ToolApprovalRequest) (channel, chatID, senderID string) {
	if req.Context == nil || req.Context.Inbound == nil {
		return "", "", ""
	}
	return req.Context.Inbound.Channel, req.Context.Inbound.ChatID, strings.TrimSpace(req.Context.Inbound.SenderID)
}

// approvalRequestTarget extracts the interactive channel/chat from the
// request's turn context. Empty channel = no interactive surface.
func approvalRequestTarget(req *ToolApprovalRequest) (channel, chatID string) {
	if req.Context == nil || req.Context.Inbound == nil {
		return "", ""
	}
	return req.Context.Inbound.Channel, req.Context.Inbound.ChatID
}

// approvalCallPreview renders what is about to run: the exec command when
// present, otherwise the JSON arguments.
func approvalCallPreview(req *ToolApprovalRequest) string {
	if cmd, _ := req.Arguments["command"].(string); strings.TrimSpace(cmd) != "" {
		return firstNRunes(cmd, approvalAskPreviewRunes)
	}
	if len(req.Arguments) > 0 {
		if b, err := json.Marshal(req.Arguments); err == nil {
			return firstNRunes(string(b), approvalAskPreviewRunes)
		}
	}
	return ""
}

// publishAsk asks the session's channel to render the approval question.
// Channels implementing ApprovalPromptCapable (feishu) get an interactive
// card with buttons; the clicks synthesize /approve /deny through the normal
// inbound path. Anything else — other channels, or a card-render failure —
// falls back to the plain text prompt. Publish runs on a detached 5s-bounded
// context so a canceled turn cannot also cancel the question the user still
// needs to see.
func (h *approvalHook) publishAsk(ctx context.Context, req *ToolApprovalRequest, channel, chatID string) {
	al := AgentLoopFromContext(ctx)
	if al == nil || al.bus == nil {
		logger.WarnCF("agent", "Approval hook has no bus; question not delivered", map[string]any{
			"session_key": req.Meta.SessionKey,
			"tool":        req.Tool,
		})
		return
	}
	prompt := channels.ApprovalPrompt{
		SessionKey: req.Meta.SessionKey,
		AgentID:    req.Meta.AgentID,
		Tool:       req.Tool,
		Preview:    approvalCallPreview(req),
		Timeout:    h.timeout,
	}

	publishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if al.channelManager != nil {
		if ch, ok := al.channelManager.GetChannel(channel); ok {
			if pc, ok := ch.(channels.ApprovalPromptCapable); ok {
				if err := pc.ShowApprovalPrompt(publishCtx, chatID, prompt); err == nil {
					return
				} else {
					logger.WarnCF("agent", "Approval prompt card failed; falling back to text", map[string]any{
						"channel": channel,
						"session": req.Meta.SessionKey,
						"error":   err.Error(),
					})
				}
			}
		}
	}

	content := ApprovalAskPrefix + req.Tool
	if prompt.Preview != "" {
		content += "\n" + prompt.Preview
	}
	content += fmt.Sprintf(
		"\n\n%s 允许、/approve always 本会话内不再询问此规则、/approve all 本会话全部允许、/deny 拒绝（超过 %s 未回复将按拒绝处理）",
		ApprovalReplyHintPrefix,
		h.timeout,
	)

	askMsg := bus.OutboundMessage{
		Channel:    channel,
		ChatID:     chatID,
		Context:    outboundContextFromInbound(req.Context.Inbound, channel, chatID, ""),
		AgentID:    req.Meta.AgentID,
		SessionKey: req.Meta.SessionKey,
		Content:    content,
		// v1 协议元数据：web 审批卡用它拿到精确 tool/preview/timeout
		//（兜底文本通道仍在，供旧前端/历史回放使用）。
		Approval: &bus.ApprovalRequestMeta{
			Tool:      req.Tool,
			Preview:   prompt.Preview,
			TimeoutMs: h.timeout.Milliseconds(),
		},
	}
	// The pico channel marks approval cards as progress_note by payload
	// presence; other channels deliver the card unchanged.
	_ = al.bus.PublishOutbound(publishCtx, askMsg)
}

// approvalMarkerStoreFor resolves the session-layer approval marker store
// for the asking agent (durable on the JSONL backend; nil when unavailable).
func approvalMarkerStoreFor(al *AgentLoop, agentID string) session.ApprovalMarkerStore {
	if al == nil || al.registry == nil || agentID == "" {
		return nil
	}
	agent, ok := al.registry.GetAgent(agentID)
	if !ok || agent.Sessions == nil {
		return nil
	}
	ms, _ := agent.Sessions.(session.ApprovalMarkerStore)
	return ms
}

// publishTimeoutReceipt delivers the fail-closed timeout outcome to the
// surface the question was asked on, so interactive prompts (feishu/web
// approval cards) can seal instead of hanging open forever. Runs detached
// from the turn context, mirroring publishAsk.
func (h *approvalHook) publishTimeoutReceipt(ctx context.Context, req *ToolApprovalRequest, channel, chatID string) {
	al := AgentLoopFromContext(ctx)
	if al == nil || al.bus == nil {
		return
	}
	publishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	timeoutMsg := bus.OutboundMessage{
		Channel:    channel,
		ChatID:     chatID,
		Context:    outboundContextFromInbound(req.Context.Inbound, channel, chatID, ""),
		AgentID:    req.Meta.AgentID,
		SessionKey: req.Meta.SessionKey,
		Content:    fmt.Sprintf("%s（%s），已按拒绝处理（fail-closed）。", ApprovalReceiptTimeoutPrefix, h.timeout),
	}
	// Pico-scoped non-final beat (review P1-3): the denied tool's result is
	// still being processed — the receipt must not read as the turn's final
	// answer on streaming surfaces.
	markPicoProgressNote(&timeoutMsg)
	_ = al.bus.PublishOutbound(publishCtx, timeoutMsg)
}

// parseApprovalReply recognizes explicit user answers only: /approve /deny
// (plus yes/no aliases and Chinese 同意/拒绝/批准), the always-allow form
// "/approve always" / "总是允许" (promotes the matched pattern to session
// scope), and the allow_all form "/approve all" / "全部允许" (switches the
// session tier so every ask pattern auto-approves). Deny — and only deny —
// accepts trailing text as the refusal reason ("/deny 别动生产分支"):
// refusing more eagerly is the fail-closed direction, and the reason flows
// to the model via the denied tool result. A command-plus-content APPROVE
// is never an answer — "/approve 请继续删库" must not silently approve.
// Anything else returns ok=false so the message keeps flowing to steering.
func parseApprovalReply(content string) approvalAnswer {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return approvalAnswer{}
	}
	fields := strings.Fields(trimmed)
	if name, isCmd := commands.CommandName(trimmed); isCmd {
		lower := strings.ToLower(name)
		if len(fields) == 2 {
			switch {
			case strings.EqualFold(fields[1], "always"):
				if lower == "approve" {
					return approvalAnswer{ok: true, approved: true, always: true}
				}
				if lower == "deny" || lower == "no" {
					// "/deny always" — deny has no always form; deny plainly
					// (a bare trailing "always" is not a reason).
					return approvalAnswer{ok: true}
				}
				return approvalAnswer{}
			case strings.EqualFold(fields[1], "off"), strings.EqualFold(fields[1], "revoke"):
				// "/approve off" — revoke the session's auto-pass tiers.
				if lower == "approve" {
					return approvalAnswer{ok: true, revoke: true}
				}
				return approvalAnswer{}
			case strings.EqualFold(fields[1], "all"):
				if lower == "approve" {
					return approvalAnswer{ok: true, approved: true, allowAll: true}
				}
				// "/deny all" etc. fall through to the deny-with-reason path below.
			}
		}
		switch lower {
		case "approve", "yes":
			if len(fields) != 1 {
				return approvalAnswer{} // trailing content never approves
			}
			return approvalAnswer{ok: true, approved: true}
		case "deny", "no":
			if len(fields) == 1 {
				return approvalAnswer{ok: true}
			}
			// "/deny <reason>": trailing text is the user's refusal reason.
			rest := strings.TrimSpace(trimmed[len(fields[0]):])
			return approvalAnswer{ok: true, reason: firstNRunes(rest, approvalDenyReasonMaxRunes)}
		}
		return approvalAnswer{}
	}
	if len(fields) == 1 {
		switch trimmed {
		case "同意", "批准":
			return approvalAnswer{ok: true, approved: true}
		case "拒绝":
			return approvalAnswer{ok: true}
		case "总是允许":
			return approvalAnswer{ok: true, approved: true, always: true}
		case "全部允许":
			return approvalAnswer{ok: true, approved: true, allowAll: true}
		case "撤销放行":
			return approvalAnswer{ok: true, revoke: true}
		}
	}
	return approvalAnswer{}
}

// tryHandleApprovalReply runs in the inbound pump BEFORE the turn-state
// claim (so it covers both an active approval wait and stale tokens arriving
// after the turn ended): an explicit answer FROM THE SAME CHANNEL/CHAT the
// question was asked in resolves the waiter and is consumed (never enters
// the model context). Stale tokens — a late button click after the question
// expired or was answered — are dropped with a receipt for the same reason.
// Replies from other surfaces fall through to steering — a different chat
// must not be able to approve another chat's pending tool (M1).
// Returns true when the message was consumed.
func (al *AgentLoop) tryHandleApprovalReply(ctx context.Context, msg bus.InboundMessage, sessionKey string) bool {
	hook := al.approvalHook
	if hook == nil {
		return false
	}
	// No ask surface configured (empty ask/hard-deny/inherit): the hook can
	// never have a pending question, so protocol words are ordinary chat —
	// consuming them here (orphan branch) would violate the documented
	// "empty = identical to disabled" contract.
	if !hook.hasAnyAskSurface() {
		return false
	}
	ans := parseApprovalReply(msg.Content)
	if !ans.ok {
		return false
	}
	// "/approve off" (or 撤销放行) manages the session tiers: consumed with
	// a receipt whether or not tiers were active, and it never answers a
	// pending question (the waiter keeps waiting for approve/deny).
	if ans.revoke {
		if hook.revokeSessionTiers(sessionKey) {
			al.publishApprovalReceipt(ctx, msg, ApprovalReceiptRevokedExact)
		} else {
			al.publishApprovalReceipt(ctx, msg, ApprovalReceiptNoPendingPrefix+"，也没有生效中的自动放行规则。")
		}
		logger.InfoCF("agent", "Approval session tiers revoked by user", map[string]any{
			"session_key": sessionKey,
		})
		return true
	}
	loaded, exists := hook.pending.Load(sessionKey)
	if !exists {
		// Orphan approval token (late click / typed reply after the question
		// expired or was already answered): drop with a receipt instead of
		// leaking the protocol word into steering or a fresh turn.
		al.publishApprovalReceipt(ctx, msg, ApprovalReceiptNoPendingPrefix+"，本次回复已忽略。")
		logger.InfoCF("agent", "Orphan approval reply dropped", map[string]any{
			"session_key": sessionKey,
			"content":     msg.Content,
		})
		return true
	}
	p, ok := loaded.(*pendingApproval)
	if !ok {
		return false
	}
	if p.channel != msg.Channel || p.chatID != msg.ChatID {
		logger.DebugCF("agent", "Approval reply from a different chat ignored", map[string]any{
			"session_key":  sessionKey,
			"asked_on":     p.channel + "/" + p.chatID,
			"replied_from": msg.Channel + "/" + msg.ChatID,
		})
		return false
	}
	// Group-chat user pinning (review P2, ask_user's §三-4 policy): the
	// approval was asked because of THIS user's gated call — another
	// group member must not answer it. Direct chats and channels
	// without sender identity stay permissive (the feishu card
	// click path carries operatorOpenID, so buttons are covered too).
	if p.senderID != "" && msg.SenderID != "" && msg.SenderID != p.senderID {
		if msg.Context.ChatType != "direct" {
			logger.DebugCF("agent", "Approval reply from a different group member ignored", map[string]any{
				"session_key":  sessionKey,
				"asked_user":   p.senderID,
				"replied_from": msg.SenderID,
			})
			return false
		}
	}
	p.mu.Lock()
	if p.resolved {
		p.mu.Unlock()
		// The waiter's owner already decided (timeout / abort just retired
		// it): consume as a late orphan with a receipt — never register
		// session tiers for a decision that already happened.
		al.publishApprovalReceipt(ctx, msg, ApprovalReceiptNoPendingPrefix+"，本次回复已忽略。")
		logger.InfoCF("agent", "Late approval reply after waiter retired; dropped", map[string]any{
			"session_key": sessionKey,
			"content":     msg.Content,
		})
		return true
	}
	select {
	case p.resolve <- approvalReply{approved: ans.approved, always: ans.always, allowAll: ans.allowAll, reason: ans.reason}:
		p.mu.Unlock()
	default:
		p.mu.Unlock()
		return false // already resolved by another reply
	}

	receipt := ApprovalReceiptDeniedExact
	if ans.approved {
		receipt = ApprovalReceiptApprovedExact
		switch {
		case ans.allowAll:
			hook.setAllowAll(sessionKey)
			receipt = fmt.Sprintf("%s（约 %d 小时后或重启失效）。", ApprovalReceiptAllowAllPrefix,
				int(approvalSessionRuleTTL.Hours()))
		case ans.always && p.pattern != "":
			hook.addSessionRule(sessionKey, p.pattern)
			receipt = fmt.Sprintf("%s %q 的调用将自动放行（约 %d 小时后或重启失效）。", ApprovalReceiptAlwaysPrefix,
				p.pattern, int(approvalSessionRuleTTL.Hours()))
		}
	}
	al.publishApprovalReceipt(ctx, msg, receipt)
	logger.InfoCF("agent", "Approval reply routed", map[string]any{
		"session_key": sessionKey,
		"approved":    ans.approved,
		"always":      ans.always,
		"allow_all":   ans.allowAll,
	})
	return true
}

// publishApprovalReceipt sends a short user-facing confirmation for an
// approval answer (or its drop) on the surface the reply came from.
func (al *AgentLoop) publishApprovalReceipt(ctx context.Context, msg bus.InboundMessage, content string) {
	if al.bus == nil {
		return
	}
	publishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := bus.OutboundMessage{
		Channel:    msg.Channel,
		ChatID:     msg.ChatID,
		Context:    outboundContextFromInbound(nil, msg.Channel, msg.ChatID, ""),
		SessionKey: msg.SessionKey,
		Content:    content,
	}
	// Pico-scoped non-final beat (review P1-3): the model keeps generating
	// after the decision — the receipt must not read as the turn's final
	// answer on streaming surfaces.
	markPicoProgressNote(&out)
	_ = al.bus.PublishOutbound(publishCtx, out)
}

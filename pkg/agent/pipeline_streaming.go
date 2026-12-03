package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/providers"
)

// streamingSealTimeout bounds detached-context sealing calls (fallback
// cancels, abort cleanups): the turn context is often already canceled at
// that point, so seals must run on their own bounded context.
const streamingSealTimeout = 10 * time.Second

func (p *Pipeline) tryConfiguredStreamingLLM(
	ctx context.Context,
	ts *turnState,
	exec *turnExecution,
	messagesForCall []providers.Message,
	toolDefsForCall []providers.ToolDefinition,
) (*providers.LLMResponse, bool, error) {
	// Note: a previous iteration's publisher is intentionally kept until a
	// new one takes over — the live card must stay reachable for the
	// coordinator's abort/cleanup paths even when this iteration turns out
	// ineligible for streaming.
	if exec.streamingDegraded {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"model":    exec.activeModel,
			"reason":   "degraded_after_stream_failure",
		})
		return nil, false, nil
	}
	if !p.configuredStreamingEligible(ts, exec) {
		return nil, false, nil
	}
	// The streaming first hop always targets the primary model; unlike the
	// fallback chain it does not consult cooldown on its own. Skip it when
	// the primary is cooling down (e.g. after a recent 429) and let the
	// chain rotate straight to an available candidate.
	if p.Fallback != nil && len(exec.activeCandidates) > 0 &&
		!p.Fallback.Available(exec.activeCandidates[0].StableKey()) {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"model":    exec.activeModel,
			"reason":   "primary_in_cooldown",
		})
		return nil, false, nil
	}
	streamProvider, ok := exec.activeProvider.(providers.StreamingProvider)
	if !ok {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"model":    exec.activeModel,
			"reason":   "provider_not_streaming",
		})
		return nil, false, nil
	}

	streamer, ok := p.Bus.GetStreamer(ctx, ts.channel, ts.chatID, ts.sessionKey)
	if !ok || streamer == nil {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"chat_id":  ts.chatID,
			"model":    exec.activeModel,
			"reason":   "streamer_unavailable",
		})
		return nil, false, nil
	}

	publisher := &streamingChunkPublisher{
		streamer: streamer,
		channel:  ts.channel,
		chatID:   ts.chatID,
		// Full upstream model id (e.g. hqins/minimax-token-plan/MiniMax-M3),
		// not the config alias — footer shows provider path like hermes.
		modelName: exec.activeModel,
		ts:        ts,
	}
	// Take ownership before the LLM call: an abort or stream failure during
	// the call must still reach the live card through the deferred cleanup —
	// otherwise the card stays in streaming mode ("正在思考") forever.
	exec.streamingPublisher = publisher
	ts.setStreamPublisher(publisher)
	// Continuation segments (§8.3): tag streamers that support it so the
	// panel header shows "续 k/N". Optional interface — non-feishu channels
	// simply don't implement it.
	if label := ts.getSegmentLabel(); label != "" {
		if s, ok := publisher.streamer.(interface{ SetSegmentLabel(label string) }); ok {
			s.SetSegmentLabel(label)
		}
	}
	seedSkillPanelStep(ctx, publisher, ts, exec)

	logger.DebugCF("agent", "configured streaming enabled", map[string]any{
		"agent_id": ts.agent.ID,
		"channel":  ts.channel,
		"chat_id":  ts.chatID,
		"model":    exec.llmModel,
	})

	chunkCount := 0
	firstChunkAt := time.Time{}
	lastChunkAt := time.Time{}
	recordChunk := func() {
		now := time.Now()
		chunkCount++
		if firstChunkAt.IsZero() {
			firstChunkAt = now
		}
		lastChunkAt = now
	}
	var response *providers.LLMResponse
	var streamErr error
	if eventProvider, ok := exec.activeProvider.(providers.StreamingEventProvider); ok {
		response, streamErr = eventProvider.ChatStreamEvents(
			ctx,
			messagesForCall,
			toolDefsForCall,
			exec.llmModel,
			exec.llmOpts,
			func(chunk providers.StreamChunk) {
				recordChunk()
				if !exec.suppressReasoning && strings.TrimSpace(chunk.ReasoningContent) != "" {
					publisher.UpdateReasoning(ctx, chunk.ReasoningContent)
				}
				if strings.TrimSpace(chunk.Content) != "" {
					publisher.Update(ctx, chunk.Content)
				}
			},
		)
	} else {
		response, streamErr = streamProvider.ChatStream(
			ctx,
			messagesForCall,
			toolDefsForCall,
			exec.llmModel,
			exec.llmOpts,
			func(accumulated string) {
				recordChunk()
				publisher.Update(ctx, accumulated)
			},
		)
	}
	logConfiguredStreamingSummary(ts, exec, chunkCount, firstChunkAt, lastChunkAt, streamErr)
	if streamErr == nil {
		if updateErr := publisher.Err(); updateErr != nil {
			logFields := map[string]any{
				"agent_id": ts.agent.ID,
				"channel":  ts.channel,
				"model":    exec.llmModel,
				"error":    updateErr.Error(),
			}
			if publisher.Published() {
				logger.WarnCF("agent", "ChatStream update failed after visible output", logFields)
				return nil, true, configuredStreamingVisibleError{err: updateErr}
			}
			logger.WarnCF("agent", "ChatStream update failed before visible output; falling back to chain", logFields)
			// Keep the live card: the fallback chain's answer is finalized
			// INTO the card at turn end (hermes-style) instead of degrading
			// to a plain-text reply. Only the streaming first hop is disabled
			// for the rest of the turn; abort/error paths still seal the
			// card through the coordinator's cancel cleanup.
			exec.streamingDegraded = true
			// Hand the turn back: the caller's fallback chain (cooldown, rate
			// limit, media awareness) retries with Chat across all candidates.
			return nil, false, nil
		}
	}

	if streamErr != nil {
		if !publisher.Published() {
			logger.WarnCF("agent", "ChatStream failed before visible output; falling back to chain", map[string]any{
				"agent_id": ts.agent.ID,
				"channel":  ts.channel,
				"model":    exec.llmModel,
				"error":    streamErr.Error(),
			})
			// Same as the update-failure path above: keep the live card so
			// the chain's answer lands in it at finalize.
			exec.streamingDegraded = true
			// Hand the turn back so the fallback chain retries with Chat.
			return nil, false, nil
		}
		return nil, true, configuredStreamingVisibleError{err: streamErr}
	}

	return response, true, nil
}

func logConfiguredStreamingSummary(
	ts *turnState,
	exec *turnExecution,
	chunkCount int,
	firstChunkAt time.Time,
	lastChunkAt time.Time,
	streamErr error,
) {
	fields := map[string]any{
		"chunks": chunkCount,
	}
	if ts != nil {
		fields["agent_id"] = ts.agent.ID
		fields["channel"] = ts.channel
	}
	if exec != nil {
		fields["model"] = exec.llmModel
	}
	if !firstChunkAt.IsZero() && !lastChunkAt.IsZero() {
		fields["chunk_span_ms"] = lastChunkAt.Sub(firstChunkAt).Milliseconds()
	}
	if streamErr != nil {
		fields["error"] = streamErr.Error()
	}
	logger.DebugCF("agent", "configured streaming completed", fields)
}

type configuredStreamingVisibleError struct {
	err error
}

func (e configuredStreamingVisibleError) Error() string {
	if e.err == nil {
		return "configured streaming failed after visible output"
	}
	return e.err.Error()
}

func (e configuredStreamingVisibleError) Unwrap() error {
	return e.err
}

func isConfiguredStreamingVisibleError(err error) bool {
	var visibleErr configuredStreamingVisibleError
	return errors.As(err, &visibleErr)
}

func finalizeConfiguredStreamingLLM(
	ctx context.Context,
	ts *turnState,
	exec *turnExecution,
	content string,
	contextUsage *bus.ContextUsage,
) error {
	if exec == nil || exec.streamingPublisher == nil {
		return nil
	}
	publisher := exec.streamingPublisher
	exec.streamingPublisher = nil
	ts.clearStreamPublisher(publisher)
	visibleBeforeFinalize := publisher.Published()
	if err := publisher.Finalize(ctx, content, contextUsage); err != nil {
		if visibleBeforeFinalize {
			logger.WarnCF("agent", "stream final flush failed after visible output", map[string]any{
				"agent_id": ts.agent.ID,
				"channel":  ts.channel,
				"model":    exec.llmModel,
				"error":    err.Error(),
			})
			return configuredStreamingVisibleError{err: err}
		}
		// Cancel on a detached context: the turn context may already be
		// canceled (e.g. /stop racing the final flush), which would make the
		// channel API calls fail and strand the card in streaming mode. The
		// coordinator's last-resort defer no longer helps here — Finalize
		// already nilled the publisher.
		sealCtx, sealCancel := context.WithTimeout(context.Background(), streamingSealTimeout)
		defer sealCancel()
		publisher.Cancel(sealCtx)
		logger.WarnCF("agent", "stream final flush failed", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"model":    exec.llmModel,
			"error":    err.Error(),
		})
		return err
	}
	return nil
}

// Stable cancellation reason codes surfaced on streaming surfaces.
const (
	streamCancelReasonStreamError      = "stream_error"
	streamCancelReasonSessionSaveError = "session_save_failed"
	streamCancelReasonStopCommand      = "stop_command"
	streamCancelReasonHookAbort        = "hook_abort"
	streamCancelReasonHardAbort        = "hard_abort"
	streamCancelReasonTurnAborted      = "turn_aborted"
)

func cancelConfiguredStreamingLLMWithReason(ctx context.Context, exec *turnExecution, reason string) {
	if exec == nil || exec.streamingPublisher == nil {
		return
	}
	publisher := exec.streamingPublisher
	exec.streamingPublisher = nil
	if publisher.ts != nil {
		publisher.ts.clearStreamPublisher(publisher)
	}
	publisher.CancelWithReason(ctx, reason)
}

func (p *Pipeline) configuredStreamingEligible(ts *turnState, exec *turnExecution) bool {
	if p == nil || ts == nil || exec == nil || p.Bus == nil {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"reason": "missing_pipeline_state",
		})
		return false
	}
	if strings.TrimSpace(ts.channel) == "" || strings.TrimSpace(ts.chatID) == "" {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"chat_id":  ts.chatID,
			"model":    exec.activeModel,
			"reason":   "missing_channel_context",
		})
		return false
	}
	if !ts.opts.SendResponse && !ts.opts.AllowInterimPicoPublish {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id": ts.agent.ID,
			"channel":  ts.channel,
			"chat_id":  ts.chatID,
			"model":    exec.activeModel,
			"reason":   "turn_output_disabled",
		})
		return false
	}
	if len(exec.activeCandidates) > 1 {
		// Fallback candidates are configured. Streaming is still allowed for
		// the primary candidate — if the stream fails before visible output,
		// tryConfiguredStreamingLLM hands the turn back (handled=false) so
		// the full fallback chain (cooldown, rate limit, media awareness)
		// takes over instead of a single-provider retry.
		logger.DebugCF("agent", "configured streaming with fallback chain", map[string]any{
			"agent_id":   ts.agent.ID,
			"channel":    ts.channel,
			"model":      exec.activeModel,
			"candidates": len(exec.activeCandidates),
		})
	}
	if exec.activeModelConfig == nil || !exec.activeModelConfig.Streaming.EffectiveEnabled() {
		modelName := ""
		modelStreaming := false
		if exec.activeModelConfig != nil {
			modelName = exec.activeModelConfig.ModelName
			modelStreaming = exec.activeModelConfig.Streaming.EffectiveEnabled()
		}
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id":         ts.agent.ID,
			"channel":          ts.channel,
			"model":            exec.activeModel,
			"model_name":       modelName,
			"model_streaming":  modelStreaming,
			"has_model_config": exec.activeModelConfig != nil,
			"reason":           "model_streaming_disabled",
		})
		return false
	}
	channelStreaming, ok := p.channelStreamingConfig(ts.channel)
	if !ok || !channelStreaming.Enabled {
		logger.DebugCF("agent", "configured streaming not used", map[string]any{
			"agent_id":           ts.agent.ID,
			"channel":            ts.channel,
			"model":              exec.activeModel,
			"channel_streaming":  channelStreaming.Enabled,
			"has_channel_config": ok,
			"reason":             "channel_streaming_disabled",
		})
		return false
	}
	return true
}

func (p *Pipeline) channelStreamingConfig(channelName string) (config.StreamingConfig, bool) {
	if p == nil || p.Cfg == nil || p.Cfg.Channels == nil {
		return config.StreamingConfig{}, false
	}
	// The a2a channel is not a config.Channels entry (it is served by
	// pkg/a2a on the gateway mux), but its message/stream consumers receive
	// snapshots through the a2a StreamRegistry — so it is inherently
	// streaming-capable. Without this entry configuredStreamingEligible
	// would reject every a2a turn and SSE clients would only ever see the
	// final completed frame.
	if channelName == "a2a" {
		return config.StreamingConfig{Enabled: true, ThrottleSeconds: 1, MinGrowthChars: 1}, true
	}
	ch := p.Cfg.Channels[channelName]
	if ch == nil {
		return config.StreamingConfig{}, false
	}
	decoded, err := ch.GetDecoded()
	if err != nil {
		logger.WarnCF("agent", "channel streaming config decode failed", map[string]any{
			"channel": channelName,
			"error":   err.Error(),
		})
		return config.StreamingConfig{}, false
	}
	return streamingConfigFromDecodedSettings(decoded)
}

func streamingConfigFromDecodedSettings(decoded any) (config.StreamingConfig, bool) {
	value := reflect.ValueOf(decoded)
	if !value.IsValid() {
		return config.StreamingConfig{}, false
	}
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return config.StreamingConfig{}, false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return config.StreamingConfig{}, false
	}

	field := value.FieldByName("Streaming")
	if !field.IsValid() || !field.CanInterface() {
		return config.StreamingConfig{}, false
	}
	streaming, ok := field.Interface().(config.StreamingConfig)
	return streaming, ok
}

// streamingPublisherFailureLimit is the number of CONSECUTIVE failed writes on
// one streaming lane after which that lane stops trying for the rest of the
// turn. A dead surface (pico WS closed, Feishu card revoked) fails on every
// chunk, so the old behaviour paid one failing send + one warn log per chunk.
//
// Answer and reasoning keep separate breakers: a surface can reject reasoning
// deltas while still accepting answer text, and a shared breaker would silence
// the healthy lane. Scope is one turn (the publisher is created per streaming
// attempt), so a surface that recovers is retried on the next turn.
const streamingPublisherFailureLimit = 3

// streamingLaneBreaker counts consecutive failures for one streaming lane.
type streamingLaneBreaker struct {
	streak   int
	disabled bool
}

// recordFailure returns true when this failure trips the breaker.
func (b *streamingLaneBreaker) recordFailure() bool {
	b.streak++
	if b.streak < streamingPublisherFailureLimit {
		return false
	}
	b.disabled = true
	return true
}

func (b *streamingLaneBreaker) recordSuccess() { b.streak = 0 }

type streamingChunkPublisher struct {
	streamer           bus.Streamer
	channel            string
	chatID             string
	modelName          string
	published          bool
	reasoningPublished bool
	// err is the last stream write error, consumed by runConfiguredStreaming
	// to pick between the visible-failure path and the non-streaming
	// fallback. Unchanged by the breaker.
	err error
	ts  *turnState
	// publishMu serializes panel-step writes between the turn goroutine and
	// the progress-heartbeat goroutine (fork feature). It also guards the
	// breakers.
	publishMu        sync.Mutex
	contentBreaker   streamingLaneBreaker
	reasoningBreaker streamingLaneBreaker
}

func (p *streamingChunkPublisher) Update(ctx context.Context, accumulated string) {
	if p == nil || p.streamer == nil || strings.TrimSpace(accumulated) == "" {
		return
	}
	// Strip seahorse tool-call parrot lines from the visible answer (models
	// replay history tool calls as plain text; the real tool-call channel is
	// unaffected). Session history keeps the raw content.
	accumulated = stripToolCallParrot(accumulated)
	if strings.TrimSpace(accumulated) == "" {
		return
	}
	if p.ts != nil {
		p.ts.touchActivity()
	}
	// publishMu covers the streamer call so the answer write's seq read and
	// API send cannot interleave with a heartbeat panel flush (AppendToolStep
	// holds the same mutex): feishu CardKit rejects out-of-order seqs, and a
	// rejected answer write surfaces as a visible turn failure.
	p.publishMu.Lock()
	defer p.publishMu.Unlock()
	if p.contentBreaker.disabled {
		return
	}
	if setter, ok := p.streamer.(interface{ SetModelName(modelName string) }); ok {
		setter.SetModelName(p.modelName)
	}
	if err := p.streamer.Update(ctx, accumulated); err != nil {
		p.noteStreamFailureLocked(&p.contentBreaker, "content", "stream update failed", err)
		return
	}
	p.contentBreaker.recordSuccess()
	p.published = true
}

func (p *streamingChunkPublisher) UpdateReasoning(ctx context.Context, accumulated string) {
	if p == nil || p.streamer == nil || strings.TrimSpace(accumulated) == "" {
		return
	}
	if p.ts != nil {
		p.ts.touchActivity()
	}
	if setter, ok := p.streamer.(interface{ SetModelName(modelName string) }); ok {
		setter.SetModelName(p.modelName)
	}
	reasoningStreamer, ok := p.streamer.(bus.ReasoningStreamer)
	if !ok {
		return
	}
	// Same publishMu discipline as Update: keep reasoning writes ordered
	// against heartbeat panel flushes.
	p.publishMu.Lock()
	defer p.publishMu.Unlock()
	if p.reasoningBreaker.disabled {
		return
	}
	if err := reasoningStreamer.UpdateReasoning(ctx, accumulated); err != nil {
		p.noteStreamFailureLocked(&p.reasoningBreaker, "reasoning", "stream reasoning update failed", err)
		return
	}
	p.reasoningBreaker.recordSuccess()
	p.reasoningPublished = true
}

// noteStreamFailureLocked records one failed write on a lane and trips that
// lane's breaker after streamingPublisherFailureLimit consecutive failures.
// Callers must hold publishMu.
func (p *streamingChunkPublisher) noteStreamFailureLocked(
	breaker *streamingLaneBreaker,
	lane string,
	event string,
	err error,
) {
	// Errors keep their original meaning: the caller turns them into a
	// visible failure / fallback (see runConfiguredStreaming). The breaker
	// only stops the retry-and-log storm from a surface that is already dead.
	p.err = err
	if !breaker.recordFailure() {
		logger.WarnCF("agent", event, map[string]any{
			"channel": p.channel,
			"chat_id": p.chatID,
			"lane":    lane,
			"error":   err.Error(),
		})
		return
	}
	logger.WarnCF("agent", "stream updates disabled after repeated failures", map[string]any{
		"channel":  p.channel,
		"chat_id":  p.chatID,
		"lane":     lane,
		"failures": breaker.streak,
		"error":    err.Error(),
	})
}

// contentUpdatesDisabled reports whether the answer lane tripped its breaker
// for this turn.
func (p *streamingChunkPublisher) contentUpdatesDisabled() bool {
	if p == nil {
		return false
	}
	p.publishMu.Lock()
	defer p.publishMu.Unlock()
	return p.contentBreaker.disabled
}

func (p *streamingChunkPublisher) Published() bool {
	return p != nil && p.published
}

func (p *streamingChunkPublisher) ReasoningPublished() bool {
	return p != nil && p.reasoningPublished
}

func (p *streamingChunkPublisher) Err() error {
	if p == nil {
		return nil
	}
	return p.err
}

func (p *streamingChunkPublisher) Finalize(ctx context.Context, content string, contextUsage *bus.ContextUsage) error {
	if p == nil || p.streamer == nil {
		return nil
	}
	if strings.TrimSpace(content) == "" && !p.published {
		return nil
	}
	return p.seal(ctx, content, contextUsage)
}

// Seal finalizes the stream unconditionally, bypassing the empty-content
// guard in Finalize. Turns whose response was delivered out-of-band by a
// tool may never have streamed text; their live card must still be sealed,
// or it keeps showing its streaming status forever.
func (p *streamingChunkPublisher) Seal(ctx context.Context, content string, contextUsage *bus.ContextUsage) error {
	if p == nil || p.streamer == nil {
		return nil
	}
	return p.seal(ctx, content, contextUsage)
}

// parrotOnlyAnswerNote replaces a final answer that the parrot filter stripped
// to nothing. Sealing the card with an empty body would look like a silent
// failure, while the raw payload dump must stay out of the chat — so the card
// explains what happened instead (fork, 2026-10-05, observed with MiniMax-M3
// replaying a `[tool_use: message, args: ...]` line as its whole answer).
const parrotOnlyAnswerNote = "⚙ 已拦截：模型本轮把工具调用格式复述成了正文（未真实调用工具），原始文本未发送。重新提问通常可恢复正常回答。"

func (p *streamingChunkPublisher) seal(ctx context.Context, content string, contextUsage *bus.ContextUsage) error {
	stripped := stripToolCallParrot(content)
	if strings.TrimSpace(stripped) == "" && strings.TrimSpace(content) != "" {
		stripped = parrotOnlyAnswerNote
	}
	content = stripped
	if setter, ok := p.streamer.(interface{ SetModelName(modelName string) }); ok {
		setter.SetModelName(p.modelName)
	}
	if p.ts != nil {
		if usage := p.ts.GetLastUsage(); usage != nil {
			if setter, ok := p.streamer.(interface {
				SetTurnUsage(usage providers.UsageInfo)
			}); ok {
				setter.SetTurnUsage(*usage)
			}
		}
		if setter, ok := p.streamer.(interface{ SetTurnLLMCalls(n int) }); ok {
			setter.SetTurnLLMCalls(p.ts.LLMCallCount())
		}
	}
	var err error
	if streamer, ok := p.streamer.(bus.ContextUsageStreamer); ok {
		err = streamer.FinalizeWithContext(ctx, content, contextUsage)
	} else {
		err = p.streamer.Finalize(ctx, content)
	}
	if err != nil {
		return fmt.Errorf("stream finalize: %w", err)
	}
	p.published = true
	return nil
}

func (p *streamingChunkPublisher) FinalizeReasoning(ctx context.Context, content string) error {
	if p == nil || p.streamer == nil || !p.reasoningPublished || strings.TrimSpace(content) == "" {
		return nil
	}
	reasoningStreamer, ok := p.streamer.(bus.ReasoningStreamer)
	if !ok {
		return nil
	}
	if err := reasoningStreamer.FinalizeReasoning(ctx, content); err != nil {
		return fmt.Errorf("stream reasoning finalize: %w", err)
	}
	return nil
}

// AppendToolStep forwards a completed tool execution to a streamer that can
// render tool-call timelines. Failures are logged but non-fatal: the panel is
// auxiliary and must never break the turn.
func (p *streamingChunkPublisher) AppendToolStep(ctx context.Context, step bus.ToolStep) {
	if p == nil || p.streamer == nil {
		return
	}
	// Mid-turn text archives (ToolStepKindText) and progress beats
	// (ToolStepKindProgress) carry no tool name by design; only they may
	// pass the gate unnamed.
	if strings.TrimSpace(step.Tool) == "" &&
		step.Kind != bus.ToolStepKindText && step.Kind != bus.ToolStepKindProgress {
		return
	}
	toolStepStreamer, ok := p.streamer.(bus.ToolStepStreamer)
	if !ok {
		return
	}
	p.publishMu.Lock()
	defer p.publishMu.Unlock()
	if p.contentBreaker.disabled {
		return
	}
	if err := toolStepStreamer.AppendToolStep(ctx, step); err != nil {
		logger.WarnCF("agent", "stream tool step update failed", map[string]any{
			"channel": p.channel,
			"chat_id": p.chatID,
			"tool":    step.Tool,
			"error":   err.Error(),
		})
	}
}

// seedSkillPanelStep surfaces the skills activated for this turn on the
// streaming process panel once, before the first answer chunk arrives. The
// tryConfiguredStreamingLLM path runs per LLM iteration, so seeding is gated
// on the turn-scoped skillPanelSeeded flag to avoid duplicates.
func seedSkillPanelStep(
	ctx context.Context,
	publisher *streamingChunkPublisher,
	ts *turnState,
	exec *turnExecution,
) {
	if publisher == nil || ts == nil || exec == nil || exec.skillPanelSeeded {
		return
	}
	exec.skillPanelSeeded = true
	skills := ts.latestSkillContextSnapshot()
	if len(skills) == 0 {
		return
	}
	publisher.AppendToolStep(ctx, bus.ToolStep{
		Tool: strings.Join(skills, ", "),
		Kind: bus.ToolStepKindSkill,
	})
}

func (p *streamingChunkPublisher) ClearFinalizedStreamMarker() {
	if p == nil || p.streamer == nil {
		return
	}
	if cleaner, ok := p.streamer.(interface{ ClearFinalizedStreamMarker() }); ok {
		cleaner.ClearFinalizedStreamMarker()
	}
}

func (p *streamingChunkPublisher) Cancel(ctx context.Context) {
	p.CancelWithReason(ctx, "")
}

// CancelWithReason passes a stable cancellation cause (e.g. "stop_command")
// to streamers that can display why the response was interrupted.
func (p *streamingChunkPublisher) CancelWithReason(ctx context.Context, reason string) {
	if p == nil || p.streamer == nil {
		return
	}
	if cr, ok := p.streamer.(bus.CancelReasonStreamer); ok && reason != "" {
		cr.CancelWithReason(ctx, reason)
		return
	}
	p.streamer.Cancel(ctx)
}

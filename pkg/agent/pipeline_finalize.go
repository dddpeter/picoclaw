// Limulus - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"strings"

	"github.com/dddpeter/limulus/pkg/bus"
	runtimeevents "github.com/dddpeter/limulus/pkg/events"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/providers"
)

// Finalize handles turn finalization, either:
// - Early return when allResponsesHandled=true (ExecuteTools already finalized)
// - Normal finalization for allResponsesHandled=false (sets finalContent, saves session, compact)
func (p *Pipeline) Finalize(
	ctx context.Context,
	turnCtx context.Context,
	ts *turnState,
	exec *turnExecution,
	turnStatus TurnEndStatus,
	finalContent string,
) (turnResult, error) {
	al := p.al

	// When allResponsesHandled=true, ExecuteTools already finalized
	// (added handledToolResponseSummary, saved session, set phase to Completed).
	// But still check for hard abort - if requested, abort the turn.
	if exec.allResponsesHandled {
		if ts.hardAbortRequested() {
			return al.abortTurn(ts)
		}
		// A streaming card may still be live even when the model never
		// streamed text (image-generation turns whose output was delivered
		// by a tool). The normal finalize below is skipped on this path, so
		// force-seal the card here — otherwise the coordinator's
		// last-resort cleanup mislabels it as interrupted (turn_aborted), or
		// worse, with no content at all the card stays in streaming mode
		// showing its loading status forever.
		content := finalContent
		if strings.TrimSpace(content) == "" && exec.response != nil {
			content = exec.response.Content
		}
		if publisher := exec.streamingPublisher; publisher != nil {
			exec.streamingPublisher = nil
			// Seal failures must not fail the turn: the response was already
			// delivered by the tool; details are logged here.
			if err := publisher.Seal(turnCtx, content, computeContextUsageWithWindows(
				ts.agent,
				ts.sessionKey,
				ts.effectiveContextWindow(),
				ts.effectiveDeclaredContextWindow(),
			)); err != nil {
				logger.WarnCF("agent", "Failed to seal streaming card after tool-delivered response",
					map[string]any{
						"session_key": ts.sessionKey,
						"error":       err.Error(),
					})
			}
		}
		// Commit the completed turn to shared memory (async, best effort):
		// the tool-delivered answer is whatever text the model streamed.
		al.commitTurnMemory(ts.sessionKey, ts.userMessage, content)
		ts.setPhase(TurnPhaseCompleted)
		return turnResult{
			finalContent:          finalContent,
			modelName:             exec.llmModelName,
			status:                turnStatus,
			followUps:             append([]bus.InboundMessage(nil), ts.followUps...),
			endedByIterationLimit: ts.iterationLimitHit(),
		}, nil
	}

	ts.setPhase(TurnPhaseFinalizing)
	ts.setFinalContent(finalContent)
	if !ts.opts.NoHistory {
		finalMsg := providers.Message{
			Role:             "assistant",
			Content:          finalContent,
			ModelName:        exec.llmModelName,
			ReasoningContent: responseReasoningContent(exec.response),
		}
		ts.agent.Sessions.AddFullMessage(ts.sessionKey, finalMsg)
		ts.recordPersistedMessage(finalMsg)
		ts.ingestMessage(turnCtx, al, finalMsg)
		if err := ts.agent.Sessions.Save(ts.sessionKey); err != nil {
			al.emitEvent(
				runtimeevents.KindAgentError,
				ts.eventMeta("runTurn", "turn.error"),
				ErrorPayload{
					Stage:   "session_save",
					Message: err.Error(),
				},
			)
			cancelConfiguredStreamingLLMWithReason(turnCtx, exec, streamCancelReasonSessionSaveError)
			return turnResult{status: TurnEndStatusError}, err
		}
	}

	// Post-turn compaction runs async after the response is published
	// (option A): the previous synchronous Compact blocked finalize on a
	// summarize LLM call (observed 10-30s+ per turn on long sessions).
	// The usage snapshot uses the turn's effective window, so a
	// session-scoped model reports its own total (and its own compaction
	// budget) rather than the agent's.
	contextUsage := computeContextUsageWithWindows(
		ts.agent,
		ts.sessionKey,
		ts.effectiveContextWindow(),
		ts.effectiveDeclaredContextWindow(),
	)
	if !ts.opts.NoHistory && ts.opts.EnableSummary {
		al.scheduleCompactWithUsage(ts.agent, ts.sessionKey, ts.effectiveCompactionBudget(), ts.opts, contextUsage)
	}
	streamErr := finalizeConfiguredStreamingLLM(turnCtx, ts, exec, finalContent, contextUsage)
	// Text fallback (hermes-style last resort): when the card could not be
	// finalized — finalize errored on a card that never showed output — the
	// answer must still reach the user as a plain message. The same parrot
	// filter as the card path applies so replayed tool-call text never ships.
	if streamErr != nil && !isConfiguredStreamingVisibleError(streamErr) &&
		!ts.opts.SendResponse && ts.opts.AllowInterimPicoPublish && finalContent != "" {
		if fallbackContent := strings.TrimSpace(stripToolCallParrot(finalContent)); fallbackContent != "" {
			msg := outboundMessageForTurnWithOptions(ts, fallbackContent, outboundTurnMessageOptions{
				modelName: exec.llmModelName,
			})
			msg.ContextUsage = contextUsage
			markFinalOutbound(&msg)
			_ = al.bus.PublishOutbound(turnCtx, msg)
		}
	}
	// Commit the completed turn to shared memory (async, best effort).
	al.commitTurnMemory(ts.sessionKey, ts.userMessage, finalContent)
	if streamErr != nil && isConfiguredStreamingVisibleError(streamErr) {
		ts.setPhase(TurnPhaseCompleted)
		return turnResult{
			finalContent: finalContent,
			status:       TurnEndStatusError,
			followUps:    append([]bus.InboundMessage(nil), ts.followUps...),
		}, streamErr
	}
	ts.setPhase(TurnPhaseCompleted)
	return turnResult{
		finalContent:          finalContent,
		modelName:             exec.llmModelName,
		status:                turnStatus,
		followUps:             append([]bus.InboundMessage(nil), ts.followUps...),
		endedByIterationLimit: ts.iterationLimitHit(),
	}, nil
}

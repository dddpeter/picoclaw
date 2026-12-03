package agent

import (
	"time"

	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/providers"
)

// hardAbortUnwindGrace bounds how long HardAbort waits for the aborted
// turn's goroutine to unwind on its own before force-releasing its
// activeTurnStates registration.
var hardAbortUnwindGrace = 10 * time.Second

// abortedToolResultNote is the synthetic tool-result content sealing dangling
// tool calls of a hard-aborted turn, keeping the assistant/tool pairing
// valid for the next LLM request.
const abortedToolResultNote = "[tool execution aborted: the task was stopped before this call completed]"

// restartToolResultNote seals tool calls interrupted by a gateway restart:
// unlike an explicit stop, the result is simply unknown — the model should
// re-check the affected state instead of assuming failure.
const restartToolResultNote = "[interrupted by gateway restart: this tool call's result is unknown — re-check the affected state before relying on it]"

// sealAbortedTurnSession seals the aborted turn's dangling tool calls,
// keeping the assistant/tool pairing valid for the next request while
// preserving the records. Idempotent: a history already sealed is returned
// unchanged.
func (al *AgentLoop) sealAbortedTurnSession(ts *turnState) {
	if ts.session == nil {
		return
	}
	// Serialize against tool-result persistence (persistMu): a real tool
	// result landing between our Get and Set would be lost, and one landing
	// after a seal we wrote would follow the synthetic note (duplicate
	// tool_call_id). Under the mutex both orders are safe — the seal sees
	// the persisted result (not dangling) or the persist gate sees the abort.
	ts.persistMu.Lock()
	defer ts.persistMu.Unlock()
	history := ts.session.GetHistory(ts.sessionKey)
	if sealed := sealDanglingToolCalls(history); len(sealed) != len(history) {
		ts.session.SetHistory(ts.sessionKey, sealed)
	}
}

// detectDanglingToolCalls returns trailing assistant tool calls that never
// received a result — the shape a hard abort (or a gateway restart) leaves
// behind. Empty when the history tail is well-formed.
func detectDanglingToolCalls(history []providers.Message) []providers.ToolCall {
	if len(history) == 0 {
		return nil
	}

	// Walk back over trailing tool results to find the final assistant
	// message with tool calls; earlier history predates the interrupted
	// turn's last exchange and is assumed complete.
	satisfied := make(map[string]bool)
	i := len(history) - 1
	for ; i >= 0 && history[i].Role == "tool"; i-- {
		satisfied[history[i].ToolCallID] = true
	}
	if i < 0 || history[i].Role != "assistant" || len(history[i].ToolCalls) == 0 {
		return nil
	}

	var missing []providers.ToolCall
	for _, call := range history[i].ToolCalls {
		if !satisfied[call.ID] {
			missing = append(missing, call)
		}
	}
	return missing
}

// sealDanglingWith appends one synthetic tool result per missing call using
// the given note as content. Returns history unchanged when nothing dangles.
func sealDanglingWith(history []providers.Message, note string) []providers.Message {
	missing := detectDanglingToolCalls(history)
	if len(missing) == 0 {
		return history
	}

	sealed := make([]providers.Message, 0, len(history)+len(missing))
	sealed = append(sealed, history...)
	for _, call := range missing {
		sealed = append(sealed, providers.Message{
			Role:       "tool",
			ToolCallID: call.ID,
			Content:    note,
		})
	}
	return sealed
}

func sealDanglingToolCalls(history []providers.Message) []providers.Message {
	return sealDanglingWith(history, abortedToolResultNote)
}

// watchHardAbortUnwind gives the aborted turn's goroutine a grace period to
// unwind and clear its own registration. A turn wedged inside a tool call
// (e.g. blocked on I/O that ignores context cancellation) never returns, so
// its deferred clearActiveTurn never runs: without this watchdog the session
// stays claimed forever and only a gateway restart recovers.
func (al *AgentLoop) watchHardAbortUnwind(sessionKey string, ts *turnState) {
	deadline := time.Now().Add(hardAbortUnwindGrace)
	for time.Now().Before(deadline) {
		if current := al.getActiveTurnState(sessionKey); current != ts {
			// The goroutine unwound, or a new turn already claimed the
			// session — release nothing.
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	if al.getActiveTurnState(sessionKey) == ts {
		// Flag first: the turn's goroutine may unwind at any moment and
		// abortTurn must observe the release before it touches the session.
		// Note the session-scoped model entry (fork §28) keeps its cached
		// provider after this release: the zombie turn is unrecoverable, so
		// the provider is neither reused by a new turn until the next
		// resolve nor closed by SetSessionModel's busy path anymore — the
		// next write on this session replaces/closes it normally.
		ts.zombieReleased.Store(true)
		al.releaseSessionTurnState(sessionKey, ts)
		logger.ErrorCF(
			"agent",
			"hard abort watchdog: turn goroutine failed to unwind; force-released session registration",
			map[string]any{
				"session_key": sessionKey,
				"turn_id":     ts.snapshot().TurnID,
				"grace":       hardAbortUnwindGrace.String(),
			},
		)
	}
}

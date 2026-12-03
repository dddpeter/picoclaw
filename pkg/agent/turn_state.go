// Limulus - Ultra-lightweight personal AI agent

package agent

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/memory"
	"github.com/dddpeter/limulus/pkg/providers"
	"github.com/dddpeter/limulus/pkg/session"
	"github.com/dddpeter/limulus/pkg/tools"
)

// =============================================================================
// TurnPhase - represents the current phase of a turn
// =============================================================================

type TurnPhase string

const (
	TurnPhaseSetup      TurnPhase = "setup"
	TurnPhaseRunning    TurnPhase = "running"
	TurnPhaseTools      TurnPhase = "tools"
	TurnPhaseFinalizing TurnPhase = "finalizing"
	TurnPhaseCompleted  TurnPhase = "completed"
	TurnPhaseAborted    TurnPhase = "aborted"
)

// =============================================================================
// Control signals - returned from Pipeline methods to drive runTurn's coordinator loop
// =============================================================================

type Control int

const (
	// ControlContinue tells the coordinator to jump back to the top of the turn loop
	// (equivalent to the original "goto turnLoop").
	ControlContinue Control = iota
	// ControlBreak tells the coordinator to exit the turn loop and proceed to Finalize.
	ControlBreak
	// ControlToolLoop tells the coordinator to execute the tool loop.
	ControlToolLoop
)

// ToolControl signals returned from ExecuteTools to drive tool loop iteration.
type ToolControl int

const (
	// ToolControlContinue tells the tool loop to jump to the next iteration
	// (pendingMessages arrived, SubTurn results, etc.).
	ToolControlContinue ToolControl = iota
	// ToolControlBreak tells the tool loop to exit and return to the coordinator.
	ToolControlBreak
	// ToolControlFinalize tells the coordinator that all tool responses were
	// handled and the turn should finalize without another LLM call.
	ToolControlFinalize
)

// =============================================================================
// turnResult - returned from runTurn
// =============================================================================

type turnResult struct {
	finalContent string
	modelName    string
	status       TurnEndStatus
	followUps    []bus.InboundMessage
	// endedByIterationLimit marks a turn that ran out of max_tool_iterations
	// before producing a final answer — the signal auto-continue acts on
	// (docs/design/long-task-execution.zh.md §2).
	endedByIterationLimit bool
}

// =============================================================================
// ActiveTurnInfo - public info about an active turn
// =============================================================================

type ActiveTurnInfo struct {
	TurnID       string
	AgentID      string
	SessionKey   string
	Channel      string
	ChatID       string
	UserMessage  string
	Phase        TurnPhase
	Iteration    int
	StartedAt    time.Time
	Depth        int
	ParentTurnID string
	ChildTurnIDs []string
}

// =============================================================================
// turnExecution - mutable state that persists across turn loop iterations
// =============================================================================

type turnExecution struct {
	// Core message state (accumulates throughout the turn)
	messages         []providers.Message // built from ContextBuilder, grows per-iteration
	pendingMessages  []providers.Message // steering/SubTurn messages awaiting injection
	history          []providers.Message // from ContextManager.Assemble
	summary          string
	currentTurnStart int

	// Turn output
	finalContent string

	// Iteration tracking
	iteration int

	// Per-iteration state set by Pipeline.PreLLM
	activeCandidates  []providers.FallbackCandidate
	activeModel       string
	activeModelConfig *config.ModelConfig
	activeProvider    providers.LLMProvider
	usedLight         bool

	// LLM call per-iteration state
	response            *providers.LLMResponse
	normalizedToolCalls []providers.ToolCall
	allResponsesHandled bool
	streamingPublisher  *streamingChunkPublisher
	suppressReasoning   bool
	callMessages        []providers.Message
	providerToolDefs    []providers.ToolDefinition
	// toolDefTokens caches EstimateToolDefsTokens once the tool set is
	// filtered in CallLLM — reused by the boundary check, clamp and retries
	// instead of re-marshaling every schema per estimate (review P3-2).
	toolDefTokens    int
	llmModel         string
	llmModelName     string
	llmOpts          map[string]any
	gracefulTerminal bool
	useNativeSearch  bool
	ownedProviders   []providers.LLMProvider
	// skillPanelSeeded records that the turn's active skills were already
	// surfaced on the streaming panel, so per-iteration publisher creation
	// does not duplicate the entry.
	skillPanelSeeded bool

	// streamingDegraded is set when a ChatStream attempt failed before any
	// visible output (e.g. upstream 429). The rest of the turn skips the
	// streaming first hop entirely so iterations do not open — and then
	// interrupt-seal — one live card after another.
	streamingDegraded bool

	// answerContinuationParts accumulates length-truncated direct-answer
	// pieces while the auto-continuation loop stitches a complete answer
	// (fork, 2026-10-05). Pieces live in the request view only; Finalize
	// writes the stitched whole to session history once.
	answerContinuationParts []string

	// parrotRetryUsed records that the parrot-only answer auto-retry already
	// ran this turn (fork, 2026-10-05): a direct answer consisting solely of
	// replayed tool-call marker lines is discarded and re-requested once
	// with a corrective directive instead of ending the turn on the
	// interception note.
	parrotRetryUsed bool

	// Abort signaling for coordinator (set by Pipeline methods)
	abortedByHardAbort bool // true when hard abort triggered during LLM/tools
	abortedByHook      bool // true when HookActionAbortTurn triggered
}

func (exec *turnExecution) closeOwnedProviders() {
	if exec == nil {
		return
	}
	closeUniqueStatefulProviders(exec.ownedProviders...)
	exec.ownedProviders = nil
}

// newTurnExecution creates a turnExecution initialized from turnState and options.
func newTurnExecution(
	_agent *AgentInstance,
	opts processOptions,
	history []providers.Message,
	summary string,
	messages []providers.Message,
) *turnExecution {
	return &turnExecution{
		history:          history,
		summary:          summary,
		messages:         messages,
		pendingMessages:  append([]providers.Message(nil), opts.InitialSteeringMessages...),
		currentTurnStart: len(messages),
		iteration:        0,
	}
}

// =============================================================================
// turnState - the full state for a turn, constructed once per turn
// =============================================================================

type turnState struct {
	mu sync.RWMutex

	agent   *AgentInstance
	opts    processOptions
	profile config.EffectiveTurnProfile
	scope   turnEventScope

	// sessionModel is the session-scoped model override resolved for this
	// turn (nil when the session follows the agent's configured model). It
	// carries the turn's model candidates, provider and context windows; the
	// agent's own model fields stay untouched.
	sessionModel *resolvedSessionModel

	turnID            string
	agentID           string
	sessionKey        string
	activeSkills      []string
	attemptedSkills   []string
	skillContextTrace []SkillContextSnapshot
	toolKinds         []string
	toolExecutions    []ToolExecutionRecord
	turnCtx           *TurnContext
	health            *turnHealth

	channel     string
	chatID      string
	workspace   string
	userMessage string
	media       []string
	// files mirrors opts.Dispatch.Files: uploaded file references attached
	// to the persisted user message for UI replay (design §4.5.2).
	files []bus.InboundFile

	phase     TurnPhase
	iteration int
	// splitTurnDone records that this turn already went through split-turn
	// prefix summarization once — the reducer is throttled to one shot per
	// turn so a still-over-limit payload cannot loop summarization.
	splitTurnDone bool
	// compactContextRequested is set by the compact_context tool (fork,
	// agentscope-go borrowing §二): the next iteration-boundary
	// compactBeforeLLMCall consumes it and runs its window check even when
	// the estimate is still under budget. Atomic: the tool may execute on an
	// async-worker goroutine while the boundary check runs on the turn
	// goroutine.
	compactContextRequested atomic.Bool
	// compactContextToolUses throttles the tool to at most two requests per
	// turn so a confused model cannot loop request→compact→request.
	compactContextToolUses atomic.Int32
	// deferredCatalog memoizes the profile-filtered tool catalog for the
	// progressive-loading interceptor (review P2): clone+filter of the full
	// registry on EVERY tool call was pure hot-path waste — the catalog is
	// static for the turn's lifetime. Guarded by ts.mu.
	deferredCatalog      []providers.ToolDefinition
	deferredCatalogReady bool
	startedAt            time.Time
	finalContent         string
	// iterationLimit records that this turn ended by exhausting
	// max_tool_iterations (set in turn_coord before Finalize).
	iterationLimit bool
	// degradedStreak counts consecutive LLM iterations served by a fallback
	// candidate while the primary was skipped/failed (typically a 429
	// rate-limit storm). Reset to 0 whenever the primary serves an iteration.
	// Once it reaches degradedStreakAbortLimit the turn aborts early
	// (heartbeat circuit breaker) so the next heartbeat retries with a fresh
	// budget instead of grinding on fallback quota (observed: 79 degraded
	// iterations over 13 minutes).
	degradedStreak atomic.Int32
	// Progress heartbeat bookkeeping (fork feature: long-task heartbeat).
	lastActivityNano atomic.Int64
	lastBeatNano     atomic.Int64
	streamPublisher  atomic.Pointer[streamingChunkPublisher]
	// heartbeatInterval lets tests shrink the progress-heartbeat period
	// without touching global config (non-exported, zero = use config).
	heartbeatInterval time.Duration
	// Stall watchdog bookkeeping (fork feature, layered on the heartbeat):
	// stallInterruptAtNano records when the watchdog fired its graceful
	// interrupt; stallInterruptAfter lets tests shrink the threshold.
	stallInterruptAtNano atomic.Int64
	stallInterruptAfter  time.Duration
	// segmentLabel marks auto-continue continuation segments (e.g. "续 2/3"),
	// surfaced on streaming panel headers (fork feature §8.3).
	segmentLabel string

	followUps []bus.InboundMessage

	gracefulInterrupt     bool
	gracefulInterruptHint string
	abortReason           string // stable cause code set alongside hard aborts
	gracefulTerminalUsed  bool
	hardAbort             bool
	providerCancel        context.CancelFunc
	turnCancel            context.CancelFunc

	persistedMessages []providers.Message

	// persistMu serializes tool-result persistence against the hard-abort
	// seal (sealAbortedTurnSession): without it the check-then-act window in
	// appendToolResultMessage can land a real tool result after the seal
	// note, duplicating a tool_call_id (next LLM request would 400).
	persistMu sync.Mutex

	// SubTurn support (from HEAD)
	depth                int                    // SubTurn depth (0 for root turn)
	parentTurnID         string                 // Parent turn ID (empty for root turn)
	childTurnIDs         []string               // Child turn IDs
	pendingResults       chan *tools.ToolResult // Channel for SubTurn results
	concurrencySem       chan struct{}          // Semaphore for limiting concurrent SubTurns
	isFinished           atomic.Bool            // Whether this turn has finished
	zombieReleased       atomic.Bool            // Abort watchdog force-released this turn's session registration
	session              session.SessionStore   // Session store reference
	initialHistoryLength int                    // Snapshot of history length at turn start

	// Additional SubTurn fields
	ctx             context.Context    // Context for this turn
	cancelFunc      context.CancelFunc // Cancel function for this turn's context
	critical        bool               // Whether this SubTurn should continue after parent ends
	parentTurnState *turnState         // Reference to parent turnState
	parentEnded     atomic.Bool        // Whether parent has ended
	closeOnce       sync.Once          // Ensures finishedChan is closed exactly once
	finishedChan    chan struct{}      // Closed when turn finishes

	// Token budget tracking
	tokenBudget      *atomic.Int64        // Shared token budget counter
	lastFinishReason string               // Last LLM finish_reason
	lastUsage        *providers.UsageInfo // Last LLM usage info
	llmCalls         int                  // LLM responses recorded this turn (= API calls; one SetLastUsage per response)

	// Back-reference to the owning AgentLoop (set for SubTurns only, used for hard abort cascade)
	al *AgentLoop
}

// =============================================================================
// turnState constructors and active turn management
// =============================================================================

func newTurnState(agent *AgentInstance, opts processOptions, scope turnEventScope) *turnState {
	ts := &turnState{
		agent:        agent,
		opts:         opts,
		profile:      opts.TurnProfile,
		scope:        scope,
		turnID:       scope.turnID,
		agentID:      agent.ID,
		sessionKey:   opts.Dispatch.SessionKey,
		activeSkills: activeSkillNames(agent, opts),
		turnCtx:      cloneTurnContext(scope.context),
		channel:      opts.Dispatch.Channel(),
		chatID:       opts.Dispatch.ChatID(),
		workspace:    agent.Workspace,
		userMessage:  opts.Dispatch.UserMessage,
		media:        append([]string(nil), opts.Dispatch.Media...),
		files:        append([]bus.InboundFile(nil), opts.Dispatch.Files...),
		phase:        TurnPhaseSetup,
		startedAt:    time.Now(),
		health:       newTurnHealth(agent.LoopDetection),
	}

	// Bind session store and snapshot the history length for diagnostics.
	if agent != nil && agent.Sessions != nil {
		ts.session = agent.Sessions
		ts.initialHistoryLength = sessionHistoryLength(agent.Sessions, opts.Dispatch.SessionKey)
	}

	return ts
}

// sessionHistoryLength snapshots the session's active message count through
// the store's metadata (memory-resident since the meta batching) instead of
// parsing the whole JSONL transcript. Consumers are diagnostics-only (the
// hard-abort log field) and the idle-compaction min-messages gate, where the
// Count-Skip approximation of the active length is exact enough. Stores
// without meta support (legacy manager, ephemeral) fall back to GetHistory.
func sessionHistoryLength(store session.SessionStore, key string) int {
	if metaStore, ok := store.(interface {
		GetSessionMeta(ctx context.Context, sessionKey string) (memory.SessionMeta, error)
	}); ok {
		if meta, err := metaStore.GetSessionMeta(context.Background(), key); err == nil {
			if n := meta.Count - meta.Skip; n > 0 {
				return n
			}
			return 0
		}
	}
	return len(store.GetHistory(key))
}

func (al *AgentLoop) registerActiveTurn(ts *turnState) {
	// The gate pairs registration with session-model writes (see
	// sessionModelGate): a SetSessionModel that raced past its busy check
	// just before this Store would otherwise be able to close the provider
	// this turn is about to resolve.
	al.sessionModelGate.Lock()
	al.activeTurnStates.Store(ts.sessionKey, ts)
	al.sessionModelGate.Unlock()
}

func (al *AgentLoop) clearActiveTurn(ts *turnState) {
	al.releaseSessionTurnState(ts.sessionKey, ts)
}

func (al *AgentLoop) releaseSessionTurnState(sessionKey string, expected *turnState) {
	if expected == nil {
		al.activeTurnStates.Delete(sessionKey)
		return
	}
	if actual, ok := al.activeTurnStates.Load(sessionKey); ok && actual == expected {
		al.activeTurnStates.Delete(sessionKey)
	}
}

func (al *AgentLoop) getActiveTurnState(sessionKey string) *turnState {
	if val, ok := al.activeTurnStates.Load(sessionKey); ok {
		if ts, ok := val.(*turnState); ok {
			return ts
		}
		// Unexpected non-*turnState value — treat as "no active turn" to avoid
		// panics. This should not happen under normal operation.
	}
	return nil
}

// getAnyActiveTurnState returns any active turn state (for backward compatibility)
func (al *AgentLoop) getAnyActiveTurnState() *turnState {
	var firstTS *turnState
	al.activeTurnStates.Range(func(key, value any) bool {
		if ts, ok := value.(*turnState); ok {
			firstTS = ts
			return false
		}
		return true
	})
	return firstTS
}

func (al *AgentLoop) GetActiveTurn() *ActiveTurnInfo {
	// For backward compatibility, return the first active turn found
	// In the new architecture, there can be multiple concurrent turns
	var firstTS *turnState
	al.activeTurnStates.Range(func(key, value any) bool {
		if ts, ok := value.(*turnState); ok {
			firstTS = ts
			return false
		}
		return true
	})
	if firstTS == nil {
		return nil
	}
	info := firstTS.snapshot()
	return &info
}

func (al *AgentLoop) GetActiveTurnBySession(sessionKey string) *ActiveTurnInfo {
	ts := al.getActiveTurnState(sessionKey)
	if ts == nil {
		return nil
	}
	info := ts.snapshot()
	return &info
}

// =============================================================================
// turnState - getters and setters
// =============================================================================

func (ts *turnState) snapshot() ActiveTurnInfo {
	ts.mu.RLock()
	defer ts.mu.RUnlock()

	return ActiveTurnInfo{
		TurnID:       ts.turnID,
		AgentID:      ts.agentID,
		SessionKey:   ts.sessionKey,
		Channel:      ts.channel,
		ChatID:       ts.chatID,
		UserMessage:  ts.userMessage,
		Phase:        ts.phase,
		Iteration:    ts.iteration,
		StartedAt:    ts.startedAt,
		Depth:        ts.depth,
		ParentTurnID: ts.parentTurnID,
		ChildTurnIDs: append([]string(nil), ts.childTurnIDs...),
	}
}

// effectiveContextWindow returns the context window this turn runs with: the
// session model's window when the session carries a model override, else the
// agent's window. Session-scoped models have their own window (min-capped by
// the agent's base), so every window-dependent gate in the turn — assemble
// budget, proactive compaction, output clamp, iteration-boundary compaction —
// must read it through this accessor instead of ts.agent.ContextWindow.
func (ts *turnState) effectiveContextWindow() int {
	if ts == nil {
		return 0
	}
	if ts.sessionModel != nil && ts.sessionModel.ContextWindow > 0 {
		return ts.sessionModel.ContextWindow
	}
	if ts.agent == nil {
		return 0
	}
	return ts.agent.ContextWindow
}

// effectiveDeclaredContextWindow returns the window reported to UIs (the
// model's declared window, not the gating one).
func (ts *turnState) effectiveDeclaredContextWindow() int {
	if ts == nil {
		return 0
	}
	if ts.sessionModel != nil && ts.sessionModel.DeclaredContextWindow > 0 {
		return ts.sessionModel.DeclaredContextWindow
	}
	if ts.agent == nil {
		return 0
	}
	return ts.agent.DeclaredContextWindow
}

// effectiveCompactionBudget returns the compaction budget for this turn
// (window minus the output reserve), mirroring liveCompactionBudget but
// honoring a session-scoped window.
func (ts *turnState) effectiveCompactionBudget() int {
	window := ts.effectiveContextWindow()
	if window <= 0 || ts.agent == nil {
		return window
	}
	budget := window - ts.agent.MaxTokens
	if budget <= 0 {
		budget = window / 2
	}
	return budget
}

func (ts *turnState) setPhase(phase TurnPhase) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.phase = phase
}

func (ts *turnState) setIteration(iteration int) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.iteration = iteration
	ts.touchActivity()
}

// markIterationLimit records that this turn ended by exhausting
// max_tool_iterations; Finalize propagates it into turnResult so the
// auto-continue loop can act on it.
func (ts *turnState) markIterationLimit() {
	ts.mu.Lock()
	ts.iterationLimit = true
	ts.mu.Unlock()
}

func (ts *turnState) iterationLimitHit() bool {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.iterationLimit
}

// degradedStreakAbortLimit is the circuit-breaker threshold: once this many
// consecutive LLM iterations were served by fallback candidates (primary
// skipped/failed, typically a 429 storm), the turn aborts early and the
// next heartbeat retries with a fresh budget.
const degradedStreakAbortLimit = 6

// recordLLMFallbackOutcome updates the degraded-iteration streak after a
// successful LLM call: +1 when a fallback candidate served the iteration,
// reset to 0 when the primary did. Failed calls leave the streak untouched —
// only iterations the chain actually served count toward the breaker.
func (ts *turnState) recordLLMFallbackOutcome(degraded bool) {
	if degraded {
		ts.degradedStreak.Add(1)
		return
	}
	ts.degradedStreak.Store(0)
}

// fallbackDegradedStreak returns the current count of consecutive LLM
// iterations served by fallback candidates.
func (ts *turnState) fallbackDegradedStreak() int {
	return int(ts.degradedStreak.Load())
}

// touchActivity records observable progress (LLM chunk, tool completion,
// iteration advance) for the progress heartbeat's idle detection.
func (ts *turnState) touchActivity() {
	ts.lastActivityNano.Store(time.Now().UnixNano())
}

// activityIdleFor returns how long the turn has shown no activity.
func (ts *turnState) activityIdleFor(now time.Time) time.Duration {
	last := ts.lastActivityNano.Load()
	if last == 0 {
		return 0
	}
	return now.Sub(time.Unix(0, last))
}

func (ts *turnState) setStreamPublisher(p *streamingChunkPublisher) {
	ts.streamPublisher.Store(p)
	ts.touchActivity()
}

// clearStreamPublisher clears the reference only if it still points at p,
// so a stale heartbeat cannot clear a newer publisher set by a later turn.
func (ts *turnState) clearStreamPublisher(p *streamingChunkPublisher) {
	ts.streamPublisher.CompareAndSwap(p, nil)
}

func (ts *turnState) loadStreamPublisher() *streamingChunkPublisher {
	return ts.streamPublisher.Load()
}

func (ts *turnState) getSegmentLabel() string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.segmentLabel
}

func (ts *turnState) setSegmentLabel(label string) {
	ts.mu.Lock()
	ts.segmentLabel = label
	ts.mu.Unlock()
}

// markHeartbeat records the last progress-beat time (throttle: one beat per
// interval during sustained silence, not one per poll tick).
func (ts *turnState) markHeartbeat() {
	ts.lastBeatNano.Store(time.Now().UnixNano())
}

// heartbeatDue reports whether a progress beat should fire now: the turn has
// been idle for the interval AND the previous beat is at least one interval
// old (a beat itself counts as liveness for throttling purposes).
func (ts *turnState) heartbeatDue(now time.Time, interval time.Duration) bool {
	if ts.activityIdleFor(now) < interval {
		return false
	}
	last := ts.lastBeatNano.Load()
	if last == 0 {
		return true
	}
	return now.Sub(time.Unix(0, last)) >= interval
}

func (ts *turnState) currentIteration() int {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.iteration
}

func (ts *turnState) setFinalContent(content string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.finalContent = content
}

func (ts *turnState) finalContentLen() int {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return len(ts.finalContent)
}

func (ts *turnState) finalContentSnapshot() string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.finalContent
}

func (ts *turnState) recordToolKind(tool string) {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()

	for _, existing := range ts.toolKinds {
		if existing == tool {
			return
		}
	}
	ts.toolKinds = append(ts.toolKinds, tool)
}

func (ts *turnState) toolKindsSnapshot() []string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]string(nil), ts.toolKinds...)
}

func (ts *turnState) recordToolExecution(tool string, success bool, errorSummary string, skillNames []string) {
	tool = strings.TrimSpace(tool)
	if tool == "" {
		return
	}

	ts.recordToolKind(tool)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.toolExecutions = append(ts.toolExecutions, ToolExecutionRecord{
		Name:         tool,
		Success:      success,
		ErrorSummary: strings.TrimSpace(errorSummary),
		SkillNames:   append([]string(nil), skillNames...),
	})
}

func (ts *turnState) toolExecutionsSnapshot() []ToolExecutionRecord {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	if len(ts.toolExecutions) == 0 {
		return nil
	}

	out := make([]ToolExecutionRecord, 0, len(ts.toolExecutions))
	for _, exec := range ts.toolExecutions {
		out = append(out, ToolExecutionRecord{
			Name:         exec.Name,
			Success:      exec.Success,
			ErrorSummary: exec.ErrorSummary,
			SkillNames:   append([]string(nil), exec.SkillNames...),
		})
	}
	return out
}

func (ts *turnState) recordAttemptedSkills(skillNames []string) {
	if len(skillNames) == 0 {
		return
	}

	ts.mu.Lock()
	defer ts.mu.Unlock()

	for _, skillName := range skillNames {
		skillName = strings.TrimSpace(skillName)
		if skillName == "" {
			continue
		}
		seen := false
		for _, existing := range ts.attemptedSkills {
			if existing == skillName {
				seen = true
				break
			}
		}
		if seen {
			continue
		}
		ts.attemptedSkills = append(ts.attemptedSkills, skillName)
	}
}

func (ts *turnState) attemptedSkillsSnapshot() []string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]string(nil), ts.attemptedSkills...)
}

func (ts *turnState) recordSkillContextSnapshot(trigger string, skillNames []string) {
	if len(skillNames) == 0 {
		return
	}

	filtered := make([]string, 0, len(skillNames))
	for _, skillName := range skillNames {
		skillName = strings.TrimSpace(skillName)
		if skillName == "" {
			continue
		}
		filtered = append(filtered, skillName)
	}
	if len(filtered) == 0 {
		return
	}

	ts.recordAttemptedSkills(filtered)

	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.skillContextTrace = append(ts.skillContextTrace, SkillContextSnapshot{
		Sequence:   len(ts.skillContextTrace) + 1,
		Trigger:    trigger,
		SkillNames: append([]string(nil), filtered...),
	})
}

func (ts *turnState) latestSkillContextSnapshot() []string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	if len(ts.skillContextTrace) == 0 {
		return nil
	}
	return append([]string(nil), ts.skillContextTrace[len(ts.skillContextTrace)-1].SkillNames...)
}

func (ts *turnState) skillContextSnapshotsSnapshot() []SkillContextSnapshot {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	if len(ts.skillContextTrace) == 0 {
		return nil
	}

	snapshots := make([]SkillContextSnapshot, 0, len(ts.skillContextTrace))
	for _, snapshot := range ts.skillContextTrace {
		snapshots = append(snapshots, SkillContextSnapshot{
			Sequence:   snapshot.Sequence,
			Trigger:    snapshot.Trigger,
			SkillNames: append([]string(nil), snapshot.SkillNames...),
		})
	}
	return snapshots
}

func (ts *turnState) setTurnCancel(cancel context.CancelFunc) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.turnCancel = cancel
}

func (ts *turnState) setProviderCancel(cancel context.CancelFunc) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.providerCancel = cancel
}

func (ts *turnState) clearProviderCancel(_ context.CancelFunc) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.providerCancel = nil
}

func (ts *turnState) requestGracefulInterrupt(hint string) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.hardAbort {
		return false
	}
	ts.gracefulInterrupt = true
	ts.gracefulInterruptHint = hint
	return true
}

func (ts *turnState) gracefulInterruptRequested() (bool, string) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.gracefulInterrupt && !ts.gracefulTerminalUsed, ts.gracefulInterruptHint
}

func (ts *turnState) markGracefulTerminalUsed() {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.gracefulTerminalUsed = true
}

// cancelProviderCall cancels the in-flight LLM provider call, if any. Used
// by the stall watchdog to unblock a hung stream/request; the turn loop
// itself keeps running and observes the graceful-interrupt flag at the next
// iteration boundary.
func (ts *turnState) cancelProviderCall() {
	ts.mu.RLock()
	cancel := ts.providerCancel
	ts.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

// markStallInterrupted records when the stall watchdog fired its graceful
// interrupt. Returns false when already marked (first writer wins, so the
// watchdog notice is emitted exactly once).
func (ts *turnState) markStallInterrupted(now time.Time) bool {
	return ts.stallInterruptAtNano.CompareAndSwap(0, now.UnixNano())
}

// stallInterruptedAt returns the watchdog interrupt time (zero time = never).
func (ts *turnState) stallInterruptedAt() time.Time {
	nano := ts.stallInterruptAtNano.Load()
	if nano == 0 {
		return time.Time{}
	}
	return time.Unix(0, nano)
}

func (ts *turnState) requestHardAbort() bool {
	return ts.requestHardAbortWithReason("")
}

// requestHardAbortWithReason hard-aborts the turn and, when reason is
// non-empty, records it inside the same critical section that flips the
// hard-abort flag. Ordering matters: the cancels below wake the turn loop,
// which reads abortReasonCode() (e.g. turn_coord's stream-cleanup defer)
// right away, so a caller that set the reason after this call could lose
// the race and report a generic abort cause.
func (ts *turnState) requestHardAbortWithReason(reason string) bool {
	ts.mu.Lock()
	if ts.hardAbort {
		ts.mu.Unlock()
		return false
	}
	ts.hardAbort = true
	if reason != "" && ts.abortReason == "" {
		ts.abortReason = reason
	}
	turnCancel := ts.turnCancel
	providerCancel := ts.providerCancel
	ts.mu.Unlock()

	if providerCancel != nil {
		providerCancel()
	}
	if turnCancel != nil {
		turnCancel()
	}
	return true
}

func (ts *turnState) hardAbortRequested() bool {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.hardAbort
}

// persistsToolMessages reports whether tool results and denials should still
// be written to the session store. Once a hard abort sealed the turn's
// dangling tool calls, appending further tool messages would duplicate
// tool_call_ids and break the next LLM request.
func (ts *turnState) persistsToolMessages() bool {
	return !ts.hardAbortRequested()
}

// setAbortReason records why the turn is being aborted (stable code, e.g.
// "stop_command") so streaming surfaces can show the cause when sealing.
func (ts *turnState) setAbortReason(reason string) {
	ts.mu.Lock()
	ts.abortReason = reason
	ts.mu.Unlock()
}

func (ts *turnState) abortReasonCode() string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.abortReason
}

func (ts *turnState) eventMeta(source, tracePath string) HookMeta {
	snap := ts.snapshot()
	return HookMeta{
		AgentID:     snap.AgentID,
		TurnID:      snap.TurnID,
		SessionKey:  snap.SessionKey,
		Iteration:   snap.Iteration,
		Source:      source,
		TracePath:   tracePath,
		turnContext: cloneTurnContext(ts.turnCtx),
	}
}

func (ts *turnState) recordPersistedMessage(msg providers.Message) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.persistedMessages = append(ts.persistedMessages, msg)
}

func (ts *turnState) persistedMessagesSnapshot() []providers.Message {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]providers.Message(nil), ts.persistedMessages...)
}

// ingestMessage calls the ContextManager's Ingest method for a persisted message.
// Errors are logged but never block the turn.
func (ts *turnState) ingestMessage(ctx context.Context, al *AgentLoop, msg providers.Message) {
	if al.contextManager == nil {
		return
	}
	if err := al.contextManager.Ingest(ctx, &IngestRequest{
		SessionKey: ts.sessionKey,
		Message:    msg,
	}); err != nil {
		logger.WarnCF("agent", "Context manager ingest failed", map[string]any{
			"session_key": ts.sessionKey,
			"error":       err.Error(),
		})
	}
}

func matchingTurnMessageTail(history, persisted []providers.Message) int {
	maxMatch := min(len(history), len(persisted))
	for size := maxMatch; size > 0; size-- {
		if messageSlicesEquivalent(history[len(history)-size:], persisted[len(persisted)-size:]) {
			return size
		}
	}
	return 0
}

func splitHistoryForActiveTurn(
	history []providers.Message,
	persisted []providers.Message,
) ([]providers.Message, []providers.Message) {
	matched := matchingTurnMessageTail(history, persisted)
	if matched <= 0 {
		return append([]providers.Message(nil), history...), nil
	}

	stable := append([]providers.Message(nil), history[:len(history)-matched]...)
	protected := append([]providers.Message(nil), history[len(history)-matched:]...)
	return stable, protected
}

func messageSlicesEquivalent(a, b []providers.Message) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !messagesEquivalent(a[i], b[i]) {
			return false
		}
	}
	return true
}

func messagesEquivalent(a, b providers.Message) bool {
	return reflect.DeepEqual(normalizeMessageForComparison(a), normalizeMessageForComparison(b))
}

func normalizeMessageForComparison(msg providers.Message) providers.Message {
	msg.PromptLayer = ""
	msg.PromptSlot = ""
	msg.PromptSource = ""

	if len(msg.Media) == 0 {
		msg.Media = nil
	}
	if len(msg.Attachments) == 0 {
		msg.Attachments = nil
	}
	if len(msg.SystemParts) == 0 {
		msg.SystemParts = nil
	} else {
		msg.SystemParts = append([]providers.ContentBlock(nil), msg.SystemParts...)
		for i := range msg.SystemParts {
			msg.SystemParts[i].PromptLayer = ""
			msg.SystemParts[i].PromptSlot = ""
			msg.SystemParts[i].PromptSource = ""
		}
	}
	if len(msg.ToolCalls) == 0 {
		msg.ToolCalls = nil
	} else {
		msg.ToolCalls = append([]providers.ToolCall(nil), msg.ToolCalls...)
		for i := range msg.ToolCalls {
			msg.ToolCalls[i].Name = ""
			msg.ToolCalls[i].Arguments = nil
			msg.ToolCalls[i].ThoughtSignature = ""
			if msg.ToolCalls[i].Function != nil {
				fn := *msg.ToolCalls[i].Function
				fn.ThoughtSignature = ""
				msg.ToolCalls[i].Function = &fn
			}
		}
	}

	return msg
}

func (ts *turnState) interruptHintMessage() providers.Message {
	_, hint := ts.gracefulInterruptRequested()
	content := "Interrupt requested. Stop scheduling tools and provide a short final summary."
	if hint != "" {
		content += "\n\nInterrupt hint: " + hint
	}
	return interruptPromptMessage(content)
}

// =============================================================================
// SubTurn-related methods
// =============================================================================

// Finish marks the turn as finished. pendingResults is intentionally NOT
// closed: producers (deliverSubTurnResult) may still hold a reference and a
// concurrent send on a closed channel panics (the race detector catches this
// under load). All consumers poll with non-blocking selects, so an open
// channel is invisible to them and the buffer is GC'd with the turnState.
func (ts *turnState) Finish(isHardAbort bool) {
	ts.isFinished.Store(true)

	ts.closeOnce.Do(func() {
		ts.mu.Lock()
		if ts.finishedChan == nil {
			ts.finishedChan = make(chan struct{})
		}
		close(ts.finishedChan)
		ts.mu.Unlock()
	})

	// Any graceful finish must signal direct children so nested SubTurns can
	// observe parent completion and decide whether to stop or continue.
	if !isHardAbort {
		ts.parentEnded.Store(true)
	}

	// Cancel the turn context
	if ts.cancelFunc != nil {
		ts.cancelFunc()
	}

	// Hard abort cascades to all child turns
	if isHardAbort && ts.al != nil {
		ts.mu.RLock()
		children := append([]string(nil), ts.childTurnIDs...)
		ts.mu.RUnlock()
		for _, childID := range children {
			if val, ok := ts.al.activeTurnStates.Load(childID); ok {
				if child, ok := val.(*turnState); ok {
					child.Finish(true)
				}
			}
		}
	}
}

// Finished returns whether the turn has finished
func (ts *turnState) Finished() chan struct{} {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.finishedChan == nil {
		ts.finishedChan = make(chan struct{})
	}
	return ts.finishedChan
}

// IsParentEnded checks if the parent turn has ended
func (ts *turnState) IsParentEnded() bool {
	if ts.parentTurnState == nil {
		return false
	}
	return ts.parentTurnState.parentEnded.Load()
}

// GetLastFinishReason returns the last LLM finish_reason
func (ts *turnState) GetLastFinishReason() string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.lastFinishReason
}

// SetLastFinishReason sets the last LLM finish_reason
func (ts *turnState) SetLastFinishReason(reason string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.lastFinishReason = reason
}

// GetLastUsage returns the last LLM usage info
func (ts *turnState) GetLastUsage() *providers.UsageInfo {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.lastUsage
}

// SetLastUsage sets the last LLM usage info
func (ts *turnState) SetLastUsage(usage *providers.UsageInfo) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.lastUsage = usage
	ts.llmCalls++
}

// LLMCallCount returns how many LLM responses were recorded this turn —
// the per-turn API call count surfaced in channel footers (feishu card /
// pico web status bar). Resets naturally with the per-turn turnState.
func (ts *turnState) LLMCallCount() int {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.llmCalls
}

// =============================================================================
// Context helper functions for turnState
// =============================================================================

type turnStateKeyType struct{}

var turnStateKey = turnStateKeyType{}

func withTurnState(ctx context.Context, ts *turnState) context.Context {
	return context.WithValue(ctx, turnStateKey, ts)
}

func turnStateFromContext(ctx context.Context) *turnState {
	ts, _ := ctx.Value(turnStateKey).(*turnState)
	return ts
}

// TurnStateFromContext retrieves turnState from context (exported for tools)
func TurnStateFromContext(ctx context.Context) *turnState {
	return turnStateFromContext(ctx)
}

// Limulus - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 Limulus contributors

package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dddpeter/limulus/pkg/agent/interfaces"
	"github.com/dddpeter/limulus/pkg/audio/asr"
	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/commands"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/constants"
	runtimeevents "github.com/dddpeter/limulus/pkg/events"
	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/mcp"
	"github.com/dddpeter/limulus/pkg/media"
	"github.com/dddpeter/limulus/pkg/providers"
	"github.com/dddpeter/limulus/pkg/routing"
	"github.com/dddpeter/limulus/pkg/session"
	"github.com/dddpeter/limulus/pkg/snapshot"
	"github.com/dddpeter/limulus/pkg/state"
	"github.com/dddpeter/limulus/pkg/utils"
)

type AgentLoop struct {
	// lastGoodHooks snapshots the hooks config of the last SUCCESSFUL
	// hook initialization: a reload whose new hook config fails to
	// initialize (e.g. a bad ask_patterns regex) rolls back to this
	// instead of silently running with the approval layer gone
	// (review P2: reload used to fail open).
	lastGoodHooks *config.HooksConfig
	// Core dependencies
	bus      interfaces.MessageBus
	cfg      *config.Config
	registry *AgentRegistry
	state    *state.Manager

	// Runtime event system
	runtimeEvents      runtimeevents.Bus
	ownsRuntimeEvents  bool
	runtimeEventLogMu  sync.RWMutex
	runtimeEventLogger *runtimeEventLogger
	runtimeEventLogSub runtimeevents.Subscription
	hooks              *HookManager

	// Runtime state
	running          atomic.Bool
	startedAt        time.Time // process-loop start, for /status uptime
	contextManager   ContextManager
	memoryCommitter  *memoryCommitter
	compactScheduler *compactScheduler
	// toolDefer holds the progressive-tool-loading session state (octop
	// borrowing §六, tool_defer.go).
	toolDefer *toolDeferState
	// pendingAsks holds in-flight ask_user waits per session; askTimeout
	// bounds one wait (0 = default, octop borrowing §三 ask_user.go).
	pendingAsks sync.Map
	askTimeout  time.Duration
	// idleScanner holds the idle-compaction scanner when started
	// (atomic.Value-typed via the sync primitives below; nil when off).
	idleScanner    atomic.Value
	fallback       *providers.FallbackChain
	channelManager interfaces.ChannelManager
	mediaStore     media.MediaStore
	transcriber    asr.Transcriber
	cmdRegistry    *commands.Registry
	mcp            mcpRuntime
	evolution      *evolutionBridge
	hookRuntime    hookRuntime
	steering       *steeringQueue
	pendingSkills  sync.Map
	pendingStops   sync.Map
	mu             sync.RWMutex

	// workerSem limits concurrent turn processing workers.
	workerSem chan struct{}

	// activeTurnStates tracks active turns per session to prevent duplicates.
	activeTurnStates sync.Map
	subTurnCounter   atomic.Int64

	// recoveryReminders holds pending restart-recovery re-reminders keyed by
	// session (fork feature, pkg/agent/restart_recovery.go).
	recoveryReminders sync.Map

	// approvalHook references the mounted HITL approval builtin (fork,
	// agentscope-go borrowing §一, approval_hook.go) so the inbound pump can
	// route /approve /deny replies to its pending waiters before steering.
	// nil unless hooks.builtins.approval is enabled.
	approvalHook *approvalHook

	// sessionModels holds per-session model overrides (fork: session-scoped
	// model selection). The override never touches config.json and never
	// mutates the agent's global model — it is resolved per turn.
	sessionModels *sessionModelRegistry

	// sessionModelGate serializes session-model writes (SetSessionModel)
	// against turn registration (registerActiveTurn). Without it, a write
	// could pass the busy check just before a turn registers and then close
	// the provider the turn resolves moments later. Held only for the
	// check+apply pair, never around LLM work.
	sessionModelGate sync.Mutex

	turnSeq atomic.Uint64

	// activeReqMu/activeReqCond/activeReqCount replace sync.WaitGroup to
	// avoid the "WaitGroup is reused before previous Wait has returned" panic
	// that occurs when Add(1) races with a goroutine-launched Wait().
	activeReqMu    sync.Mutex
	activeReqCond  *sync.Cond
	activeReqCount int

	reloadFunc func() error

	// configPath is where the active cfg was loaded from (guarded by mu); it
	// lets command handlers re-read the file to pick up post-startup edits.
	configPath string

	// checkpointStore is the workspace snapshot store backing
	// tools.checkpoint (trae borrowing 增量清单 §2.1); nil when the feature
	// is disabled. Read by the /revert command binding.
	checkpointStore *snapshot.Store
	// checkpointNotifier fans a completed /revert out to session clients
	// (gateway injects a pico broadcast). Nil = no fan-out.
	checkpointNotifier func(channel, chatID, sessionKey string, result *snapshot.RevertResult)

	providerFactory func(*config.ModelConfig) (providers.LLMProvider, string, error)
}

// CheckpointStore returns the workspace snapshot store, or nil when
// tools.checkpoint is disabled.
func (al *AgentLoop) CheckpointStore() *snapshot.Store {
	return al.checkpointStore
}

// processOptions configures how a message is processed
type processOptions struct {
	Dispatch                DispatchRequest // Normalized routed request boundary for this turn
	SessionKey              string          // Session identifier for history/context
	SessionAliases          []string        // Compatibility aliases for the session key
	Channel                 string          // Target channel for tool execution
	ChatID                  string          // Target chat ID for tool execution
	MessageID               string          // Current inbound platform message ID
	ReplyToMessageID        string          // Current inbound reply target message ID
	SenderID                string          // Current sender ID for dynamic context
	SenderDisplayName       string          // Current sender display name for dynamic context
	UserMessage             string          // User message content (may include prefix)
	ForcedSkills            []string        // Skills explicitly requested for this message
	TurnProfile             config.EffectiveTurnProfile
	SystemPromptOverride    string              // Override the default system prompt (Used by SubTurns)
	Media                   []string            // media:// refs from inbound message
	InitialSteeringMessages []providers.Message // Steering messages from refactor/agent
	DefaultResponse         string              // Response when LLM returns empty
	EnableSummary           bool                // Whether to trigger summarization
	SendResponse            bool                // Whether to send response via bus
	AllowInterimPicoPublish bool                // Whether pico tool-call interim text can be published when SendResponse is false
	SuppressToolFeedback    bool                // Whether to suppress inline tool feedback messages
	NoHistory               bool                // If true, don't load session history (for heartbeat)
	SkipInitialSteeringPoll bool                // If true, skip the steering poll at loop start (used by Continue)
	// IterationLimitResponse overrides the assistant message persisted when a
	// turn ends at max_tool_iterations — auto-continue sets a user-facing
	// transition note for intermediate segments (empty = toolLimitResponse).
	IterationLimitResponse string
	InboundContext         *bus.InboundContext    // Normalized inbound facts for events/hooks
	RouteResult            *routing.ResolvedRoute // Route decision snapshot for events/hooks
	SessionScope           *session.SessionScope  // Session scope snapshot for events/hooks
}

type continuationTarget struct {
	SessionKey string
	Channel    string
	ChatID     string
}

const (
	defaultResponse            = "The model returned an empty response. This may indicate a provider error or token limit."
	toolLimitResponse          = "I've reached `max_tool_iterations` without a final response. Increase `max_tool_iterations` in config.json if this task needs more tool steps."
	handledToolResponseSummary = "Requested output delivered via tool attachment."
	sessionKeyAgentPrefix      = "agent:"
	pendingTurnPrefix          = "pending-"
	providerReloadGracePeriod  = 30 * time.Second
	metadataKeyMessageKind     = "message_kind"
	metadataKeyToolCalls       = "tool_calls"
	metadataKeyOutboundKind    = "outbound_kind"
	messageKindThought         = "thought"
	messageKindToolFeedback    = "tool_feedback"
	messageKindProgressNote    = "progress_note"
	messageKindToolCalls       = "tool_calls"
	outboundKindFinal          = "final"
	metadataKeyAccountID       = "account_id"
	metadataKeyGuildID         = "guild_id"
	metadataKeyTeamID          = "team_id"
	metadataKeyReplyToMessage  = "reply_to_message_id"
	metadataKeyParentPeerKind  = "parent_peer_kind"
	metadataKeyParentPeerID    = "parent_peer_id"
)

// registerSharedTools registers tools that are shared across all agents (web, message, spawn).

func (al *AgentLoop) Run(ctx context.Context) error {
	al.running.Store(true)

	if err := al.ensureHooksInitialized(ctx); err != nil {
		return err
	}
	if err := al.ensureMCPInitialized(ctx); err != nil {
		return err
	}

	idleTicker := time.NewTicker(100 * time.Millisecond)
	defer idleTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-idleTicker.C:
			if !al.running.Load() {
				return nil
			}
		case msg, ok := <-al.bus.InboundChan():
			if !ok {
				return nil
			}

			// Resolve the session key for this message
			sessionKey, agentID, ok := al.resolveSteeringTarget(msg)
			if !ok {
				// Non-routable message (e.g., system) — process immediately.
				// Note: system messages are processed in the main goroutine,
				// so they block the receive loop but guarantee session serialization.
				al.processMessageSync(ctx, msg)
				continue
			}

			// Approval protocol tokens (/approve /deny and aliases — typed
			// or synthesized by the feishu approval card buttons) route here
			// ahead of everything else: they resolve a pending waiter or are
			// dropped as stale, and never enter the model context (fork, §一
			// approval hook).
			if al.tryHandleApprovalReply(ctx, msg, sessionKey) {
				continue
			}

			// Atomically claim the session key with a unique placeholder sentinel
			// to prevent a TOCTOU race where multiple messages for the same session
			// pass the Load check before either registers.
			// The placeholder ensures GetActiveTurnBySession() never returns nil
			// during turn setup. Each placeholder has a unique turnID to prevent
			// cross-worker cleanup issues.
			placeholder := &turnState{
				turnID: makePendingTurnID(sessionKey, al.turnSeq.Add(1)),
				phase:  TurnPhaseSetup,
				// Claim visibility (octop borrowing §四): the placeholder must
				// answer the turn-status probe (channel+chatID) during the
				// claim→runTurn window, or a page refresh in exactly that window
				// reports no live turn while one is about to start.
				channel: msg.Channel,
				chatID:  msg.ChatID,
			}
			if _, loaded := al.activeTurnStates.LoadOrStore(sessionKey, placeholder); loaded {
				if al.tryHandleStopCommand(ctx, msg, sessionKey) {
					continue
				}
				if al.tryHandleCompactCommand(ctx, msg, sessionKey) {
					continue
				}
				// /revert (trae borrowing 增量清单 §2.1): intercept before the
				// steering queue — a restore must never leak into the model
				// context, and `list` stays available while a turn is live.
				if al.tryHandleRevertCommand(ctx, msg, sessionKey) {
					continue
				}
				// ask_user replies（octop 借鉴 §三）：plain text（or /skip）
				// from the asking chat answers the pending question instead of
				// leaking into the steering queue.
				if al.tryHandleAskReply(ctx, msg, sessionKey) {
					continue
				}
				msg = al.prepareInboundMessageForAgent(ctx, msg)

				// Another turn is already active (or reserved) for this session — enqueue
				if err := al.enqueueSteeringMessage(sessionKey, agentID, providers.Message{
					Role:    "user",
					Content: msg.Content,
					Media:   append([]string(nil), msg.Media...),
				}); err != nil {
					logger.WarnCF("agent", "Failed to enqueue steering message",
						map[string]any{
							"error":       err.Error(),
							"channel":     msg.Channel,
							"chat_id":     msg.ChatID,
							"session_key": sessionKey,
						})
				} else if al.bus.NotifySteering(ctx, msg.Channel, msg.ChatID, sessionKey, msg.Content) {
					logger.DebugCF("agent", "Steering notice shown on streaming surface", map[string]any{
						"channel": msg.Channel,
						"chat_id": msg.ChatID,
					})
				}
				continue
			}

			// Session claimed — spawn a worker goroutine that acquires a semaphore
			// slot. The goroutine is spawned immediately so the main loop keeps
			// draining the inbound channel. The goroutine blocks on the semaphore.
			go func(m bus.InboundMessage, ph *turnState) {
				var releaseSession bool
				// Acquire semaphore slot (blocks if at capacity)
				select {
				case al.workerSem <- struct{}{}:
					// Got slot, start worker
				case <-ctx.Done():
					// Context canceled while waiting for a slot — clean up the
					// placeholder to prevent session-level deadlock.
					al.releaseSessionTurnState(sessionKey, nil)
					return
				}

				// Safety-net cleanup: if the placeholder was never replaced by a real
				// turnState (e.g., error before runTurn), delete it here. When runTurn
				// completes normally, clearActiveTurn deletes the real turnState and
				// this becomes a no-op (the key is already gone).
				defer func() {
					if releaseSession {
						// Conditional delete: only remove the entry if it still points
						// to our placeholder. A new message may have claimed the slot
						// between the panic and this defer.
						if actual, ok := al.activeTurnStates.Load(sessionKey); ok {
							if ts, ok := actual.(*turnState); ok && ts == ph {
								al.releaseSessionTurnState(sessionKey, ts)
							}
						}
						return
					}
					if actual, ok := al.activeTurnStates.Load(sessionKey); ok {
						if ts, ok := actual.(*turnState); ok && strings.HasPrefix(ts.turnID, pendingTurnPrefix) {
							// Placeholder still present — runTurn never replaced it.
							al.releaseSessionTurnState(sessionKey, ts)
						}
					}
				}()

				defer func() {
					if r := recover(); r != nil {
						releaseSession = true
						logger.RecoverPanicNoExit(r)
						logger.ErrorCF("agent", "Worker goroutine panicked",
							map[string]any{
								"session_key": sessionKey,
								"channel":     m.Channel,
								"chat_id":     m.ChatID,
								"panic":       fmt.Sprintf("%v", r),
							})
					}
				}()
				defer func() { <-al.workerSem }() // Release slot

				if al.channelManager != nil {
					defer al.channelManager.InvokeTypingStop(m.Channel, m.ChatID)
					// Turn-final signal for capable channels (pico
					// broadcasts turn.status{active:false}): fires after
					// every LLM/tool iteration of this dispatched message
					// is done — success, error, or panic.
					defer al.channelManager.InvokeTurnEnd(m.Channel, m.ChatID)
				}

				if al.takePendingStop(sessionKey) {
					al.releaseSessionTurnState(sessionKey, nil)
					target := &continuationTarget{
						SessionKey: sessionKey,
						Channel:    m.Channel,
						ChatID:     m.ChatID,
					}
					continued, continueErr := al.drainQueuedSteeringContinuations(ctx, target)
					if continueErr != nil {
						al.maybePublishError(ctx, m.Channel, m.ChatID, sessionKey, continueErr)
						return
					}
					if continued != "" {
						al.PublishResponseIfNeeded(ctx, target.Channel, target.ChatID, target.SessionKey, continued)
					}
					return
				}

				al.runTurnWithSteering(ctx, m)
			}(msg, placeholder)

			// TODO: Re-enable media cleanup after inbound media is properly consumed by the agent.
			// Currently disabled because files are deleted before the LLM can access their content.
			// defer func() {
			// 	if al.mediaStore != nil && msg.MediaScope != "" {
			// 		if releaseErr := al.mediaStore.ReleaseAll(msg.MediaScope); releaseErr != nil {
			// 			logger.WarnCF("agent", "Failed to release media", map[string]any{
			// 				"scope": msg.MediaScope,
			// 				"error": releaseErr.Error(),
			// 			})
			// 		}
			// 	}
			// }()
		}
	}
}

// processMessageSync processes a message synchronously (for non-routable/system messages).

// runTurnWithSteering runs a complete turn for a message and drains its steering queue.

// maybePublishError publishes an error response unless the error is context.Canceled.
// Returns true if processing should continue (non-cancellation error or no error),
// false if context was canceled and the caller should return.

// publishResponseOrError publishes the response, or an error message if processing failed.

func (al *AgentLoop) Stop() {
	al.running.Store(false)
}

// Close releases resources held by agent session stores. Call after Stop.
func (al *AgentLoop) Close() {
	// Drain in-flight memory commits first: they call into the MCP manager
	// closed just below, and losing them on shutdown was silent.
	al.memoryCommitter.Drain(memoryCommitDrainTimeout)

	// Drain in-flight async compactions: they write to the seahorse engine
	// whose DB should not be torn down underneath a running summarize call.
	al.drainCompact(compactDrainTimeout)

	mcpManager := al.mcp.takeManager()

	if mcpManager != nil {
		if err := mcpManager.Close(); err != nil {
			logger.ErrorCF("agent", "Failed to close MCP manager",
				map[string]any{
					"error": err.Error(),
				})
		}
	}
	evolution := al.currentEvolutionBridge()
	if evolution != nil {
		if err := evolution.Close(); err != nil {
			logger.ErrorCF("agent", "Failed to close evolution bridge",
				map[string]any{
					"error": err.Error(),
				})
		}
	}

	al.GetRegistry().Close()
	if al.hooks != nil {
		al.hooks.Close()
	}
	al.closeRuntimeEventLogger()
	if al.runtimeEvents != nil && al.ownsRuntimeEvents {
		if err := al.runtimeEvents.Close(); err != nil {
			logger.ErrorCF("agent", "Failed to close runtime event bus",
				map[string]any{
					"error": err.Error(),
				})
		}
	}
}

// MountHook registers an in-process hook on the agent loop.

// UnmountHook removes a previously registered in-process hook.

type turnEventScope struct {
	agentID    string
	sessionKey string
	turnID     string
	context    *TurnContext
}

// ReloadProviderAndConfig atomically swaps the provider and config with proper synchronization.
// It uses a context to allow timeout control from the caller.
// Returns an error if the reload fails or context is canceled.
func (al *AgentLoop) ReloadProviderAndConfig(
	ctx context.Context,
	provider providers.LLMProvider,
	cfg *config.Config,
) error {
	// Validate inputs
	if provider == nil {
		return fmt.Errorf("provider cannot be nil")
	}
	if cfg == nil {
		return fmt.Errorf("config cannot be nil")
	}

	var registry *AgentRegistry
	func() {
		defer func() {
			if r := recover(); r != nil {
				logger.RecoverPanicNoExit(r)
				logger.ErrorCF("agent", "Panic during registry creation",
					map[string]any{"panic": r})
				registry = nil
			}
		}()
		registry = NewAgentRegistry(cfg, provider)
	}()
	if registry == nil {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context canceled during registry creation: %w", err)
		}
		return fmt.Errorf("registry creation failed")
	}

	// Check context again before proceeding
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled after registry creation: %w", err)
	}

	// Ensure shared tools are re-registered on the new registry
	registerSharedTools(al, cfg, al.bus, registry, provider)

	newEvolution, evolutionErr := newEvolutionBridge(registry, cfg, provider)
	if evolutionErr != nil {
		logger.WarnCF("agent", "Failed to reinitialize evolution bridge during reload",
			map[string]any{"error": evolutionErr.Error()})
	}
	if newEvolution != nil {
		newEvolution.setCurrentCheck(al.isCurrentEvolutionBridge)
		if err := newEvolution.subscribeRuntimeEvents(al.runtimeEvents.Channel()); err != nil {
			logger.WarnCF("agent", "Failed to subscribe reloaded evolution bridge to runtime events",
				map[string]any{"error": err.Error()})
		}
	}

	// Atomically swap the config and registry under write lock
	// This ensures readers see a consistent pair
	al.mu.Lock()
	oldRegistry := al.registry
	oldEvolution := al.evolution
	oldMCPCfg := al.cfg.Tools.MCP

	// Store new values
	al.cfg = cfg
	al.registry = registry
	al.evolution = newEvolution

	// Also update fallback chain with new config; rebuild rate limiter registry.
	newRL := providers.NewRateLimiterRegistry()
	for _, agentID := range registry.ListAgentIDs() {
		if agent, ok := registry.GetAgent(agentID); ok {
			newRL.RegisterCandidates(agent.Candidates)
			newRL.RegisterCandidates(agent.LightCandidates)
		}
	}
	newCooldown := providers.NewCooldownTracker()
	newCooldown.SetEnabled(cfg.Agents.Defaults.EffectiveCooldownEnabled())
	al.fallback = providers.NewFallbackChain(newCooldown, newRL)

	al.mu.Unlock()
	al.refreshRuntimeEventLogger(cfg)

	// Hot-reload fast path (fork): when the MCP section is unchanged, keep
	// the existing manager instead of tearing every server connection down —
	// a model-only config touch used to pay a full MCP re-spawn (minutes of
	// stdio handshake) before the new model actually took effect.
	mcpChanged := mcpConfigChanged(oldMCPCfg, cfg.Tools.MCP)
	var oldMCPManager *mcp.Manager
	if mcpChanged {
		oldMCPManager = al.mcp.reset()
	} else {
		logger.InfoCF("agent", "MCP config unchanged; keeping existing MCP connections across reload", nil)
	}
	prevHooks := al.lastGoodHooks
	al.hookRuntime.reset(al)
	configureHookManagerFromConfig(al.hooks, cfg)
	initErr := al.ensureHooksInitialized(ctx)
	if initErr == nil {
		snapshot := cfg.Hooks
		al.lastGoodHooks = &snapshot
	} else if prevHooks != nil {
		// Rollback to the last known-good hooks config (review P2): the
		// old path only warned and the whole approval layer vanished —
		// every gated command fell open until the next successful reload.
		logger.ErrorCF("agent", "Configured hooks failed to reinitialize after reload; rolling back to the last known-good hook config",
			map[string]any{"error": initErr.Error()})
		al.mu.Lock()
		al.cfg.Hooks = *prevHooks
		al.mu.Unlock()
		al.hookRuntime.reset(al)
		configureHookManagerFromConfig(al.hooks, al.cfg)
		if retryErr := al.ensureHooksInitialized(ctx); retryErr != nil {
			logger.ErrorCF("agent", "Hook-config rollback ALSO failed; approval hooks are INACTIVE (fail-open) until fixed",
				map[string]any{"error": retryErr.Error()})
		}
	} else {
		logger.ErrorCF("agent", "Configured hooks failed to initialize on reload and no previous good hook config exists; approval hooks are INACTIVE (fail-open)",
			map[string]any{"error": initErr.Error()})
	}
	if mcpChanged {
		if oldMCPManager != nil {
			if err := oldMCPManager.Close(); err != nil {
				logger.WarnCF("agent", "Failed to close previous MCP manager during reload",
					map[string]any{"error": err.Error()})
			}
		}
	}
	if oldEvolution != nil {
		if err := oldEvolution.Close(); err != nil {
			logger.WarnCF("agent", "Failed to close previous evolution bridge during reload",
				map[string]any{"error": err.Error()})
		}
	}
	if mcpChanged {
		if err := al.ensureMCPInitialized(ctx); err != nil {
			logger.WarnCF("agent", "MCP failed to reinitialize after reload",
				map[string]any{"error": err.Error()})
		}
	}

	// Close old provider after releasing the lock
	// This prevents blocking readers while closing
	if oldProvider, ok := extractProvider(oldRegistry); ok {
		if stateful, ok := oldProvider.(providers.StatefulProvider); ok {
			al.closeReloadedProvider(ctx, stateful)
		}
	}

	logger.InfoCF("agent", "Provider and config reloaded successfully",
		map[string]any{
			"model": cfg.Agents.Defaults.GetModelName(),
		})

	return nil
}

// GetRegistry returns the current registry (thread-safe)

// GetConfig returns the current config (thread-safe)

// SetMediaStore injects a MediaStore for media lifecycle management.

// SetTranscriber injects a voice transcriber for agent-level audio transcription.

// SetReloadFunc sets the callback function for triggering config reload.

var audioAnnotationRe = regexp.MustCompile(`\[(voice|audio)(?::[^\]]*)?\]`)

// transcribeAudioInMessage resolves audio media refs, transcribes them, and
// replaces audio annotations in msg.Content with the transcribed text.
// Returns the (possibly modified) message and true if audio was transcribed.

// sendTranscriptionFeedback sends feedback to the user with the result of
// audio transcription if the option is enabled. It uses Manager.SendMessage
// which executes synchronously (rate limiting, splitting, retry) so that
// ordering with the subsequent placeholder is guaranteed.

// inferMediaType determines the media type ("image", "audio", "video", "file")
// from a filename and MIME content type.

// RecordLastChannel records the last active channel for this workspace.
// This uses the atomic state save mechanism to prevent data loss on crash.

// RecordLastChatID records the last active chat ID for this workspace.
// This uses the atomic state save mechanism to prevent data loss on crash.

// ProcessHeartbeat processes a heartbeat request without session history.
// Each heartbeat is independent and doesn't accumulate context.

// runAgentLoop remains the top-level shell that starts a turn and publishes
// any post-turn work. runTurn owns the full turn lifecycle.
func (al *AgentLoop) runAgentLoop(
	ctx context.Context,
	agent *AgentInstance,
	opts processOptions,
) (string, error) {
	opts = normalizeProcessOptions(opts)
	var err error
	opts, err = resolveTurnProfileOptions(al.GetConfig(), opts)
	if err != nil {
		return "", err
	}

	// Record last channel for heartbeat notifications (skip internal channels and cli)
	if opts.Dispatch.Channel() != "" &&
		opts.Dispatch.ChatID() != "" &&
		!constants.IsInternalChannel(opts.Dispatch.Channel()) {
		channelKey := fmt.Sprintf("%s:%s", opts.Dispatch.Channel(), opts.Dispatch.ChatID())
		if recordErr := al.RecordLastChannel(channelKey); recordErr != nil {
			logger.WarnCF(
				"agent",
				"Failed to record last channel",
				map[string]any{"error": recordErr.Error()},
			)
		}
	}

	ensureSessionMetadata(
		agent.Sessions,
		opts.Dispatch.SessionKey,
		opts.Dispatch.SessionScope,
		opts.Dispatch.SessionAliases,
	)

	// Turn-in-flight marker (fork feature, pkg/agent/restart_recovery.go):
	// write-ahead before the first segment does any work; the deferred clear
	// runs on every exit path below (error return, abort, completion). A
	// surviving marker after a restart means the process died mid-turn —
	// including mid-LLM-generation, which leaves a clean tail that the
	// dangling-tool-call seal cannot detect. NoHistory turns persist nothing,
	// so a marker for them would be unrecoverable noise.
	if !opts.NoHistory {
		if markerStore, ok := agent.Sessions.(session.InflightTurnStore); ok {
			modelMu := agent.modelStateMutex()
			modelMu.RLock()
			markerModel := agent.Model
			modelMu.RUnlock()
			markerStore.MarkTurnInFlight(opts.Dispatch.SessionKey, agent.ID, markerModel)
			defer markerStore.ClearTurnInFlight(opts.Dispatch.SessionKey)
		}
	}

	// Two-phase session titling: derived title now (cannot fail), light-model
	// upgrade armed in the background. Best effort, never blocks the turn.
	al.maybeTitleSession(agent, &opts)

	// Auto-continue (fork feature, docs/design/long-task-execution.zh.md §2):
	// when a segment ends by exhausting max_tool_iterations without a final
	// answer, spawn one more turn seeded with a continuation directive. Each
	// segment is a full turn — SetupTurn persists the directive, Assemble
	// re-compacts context, and the user sees one card per segment.
	autoContinue := al.GetConfig().Agents.Defaults.GetAutoContinueTurns()
	if autoContinue > 0 && !opts.NoHistory {
		// Arm the transition note for the FIRST segment too: if it hits the
		// limit, a continuation follows, so the honest card/history message is
		// the "continuing…" note — not the raw English toolLimitResponse that
		// tells the user to edit config.json for something about to happen
		// automatically. The last allowed segment clears this in-loop below.
		opts.IterationLimitResponse = fmt.Sprintf("⚙ 本轮工具步数达到上限，自动继续执行（第 1/%d 段）", autoContinue)
	}
	segment := 0
	var result turnResult
	var ts *turnState
	for {
		turnScope := al.newTurnEventScope(
			agent.ID,
			opts.Dispatch.SessionKey,
			newTurnContext(opts.Dispatch.InboundContext, opts.Dispatch.RouteResult, opts.Dispatch.SessionScope),
		)
		ts = newTurnState(agent, opts, turnScope)
		if segment > 0 {
			// Continuation segment: tag the turn so streaming panel headers can
			// render "续 k/N" (§8.3). First segment (0) stays unlabeled.
			ts.setSegmentLabel(fmt.Sprintf("续 %d/%d", segment, autoContinue))
		}
		pipeline := NewPipeline(al)
		segResult, segErr := al.runTurn(ctx, ts, pipeline)
		if segErr != nil {
			if al.publishTurnError(ctx, ts, segErr) {
				// The user already saw this failure; mark it so legacy error
				// paths (maybePublishError) do not send a duplicate message.
				segErr = &turnNotifiedError{err: segErr}
			}
			return "", segErr
		}
		result = segResult
		if result.status == TurnEndStatusAborted {
			return "", nil
		}

		for _, followUp := range result.followUps {
			if pubErr := al.bus.PublishInbound(ctx, followUp); pubErr != nil {
				logger.WarnCF("agent", "Failed to publish follow-up after turn",
					map[string]any{
						"turn_id": ts.turnID,
						"error":   pubErr.Error(),
					})
			}
		}

		// Stop unless this segment burned its tool-step budget mid-task and
		// more segments are allowed. NoHistory turns cannot carry context
		// forward, so continuing them is pointless.
		if !result.endedByIterationLimit || opts.NoHistory || segment >= autoContinue {
			break
		}
		// Segment-gap guard: runTurn's deferred clearActiveTurn already
		// released the session claim when the segment returned. If another
		// turn (user message, cron, followUp) claimed the session in that
		// gap, continuing would overwrite its registration and race two
		// turns on one session — bail instead. The task's state lives on in
		// history; the new turn's owner can ask to resume it.
		if al.getActiveTurnState(opts.Dispatch.SessionKey) != nil {
			logger.InfoCF("agent", "Auto-continue: session re-claimed during segment gap, dropping continuation",
				map[string]any{
					"agent_id":    agent.ID,
					"session_key": opts.Dispatch.SessionKey,
					"segment":     segment + 1,
				})
			// No outbound message: the segment-1 card already told the user a
			// continuation was starting; the claimant's own turn now owns the
			// reply stream. An extra transition note here would only mislead.
			result.finalContent = ""
			break
		}
		segment++
		opts.Dispatch.UserMessage = fmt.Sprintf(
			"[auto-continue segment %d/%d] The previous round ended because it hit the tool-step limit mid-task. "+
				"Continue the original task from where it stopped; do not restart it, do not ask for confirmation, "+
				"and finish with a final answer when done.",
			segment, autoContinue,
		)
		if segment >= autoContinue {
			// The upcoming segment is the last allowed one — if it also hits
			// the limit, the default toolLimitResponse (with its config
			// guidance) is the honest message, not a "continuing…" note.
			opts.IterationLimitResponse = ""
		} else {
			opts.IterationLimitResponse = fmt.Sprintf("⚙ 本轮工具步数达到上限，自动继续执行（第 %d/%d 段）", segment, autoContinue)
		}
		logger.InfoCF("agent", "Auto-continue: iteration limit hit, starting continuation segment",
			map[string]any{
				"agent_id":    agent.ID,
				"session_key": opts.Dispatch.SessionKey,
				"segment":     segment,
				"max":         autoContinue,
			})
	}

	if opts.SendResponse && result.finalContent != "" {
		// Display-path only: keep tool-call parrot replay text out of the
		// chat message (history and the "Response:" log keep the original).
		outboundContent := strings.TrimSpace(stripToolCallParrot(result.finalContent))
		if outboundContent != "" {
			agentID, sessionKey, scope := outboundTurnMetadata(
				agent.ID,
				opts.Dispatch.SessionKey,
				opts.Dispatch.SessionScope,
			)
			msg := bus.OutboundMessage{
				Context: outboundContextFromInbound(
					opts.Dispatch.InboundContext,
					opts.Dispatch.Channel(),
					opts.Dispatch.ChatID(),
					opts.Dispatch.ReplyToMessageID(),
				),
				AgentID:      agentID,
				SessionKey:   sessionKey,
				Scope:        scope,
				Content:      outboundContent,
				ContextUsage: al.SessionContextUsage(agent, opts.Dispatch.SessionKey),
			}
			if modelName := strings.TrimSpace(result.modelName); modelName != "" {
				if msg.Context.Raw == nil {
					msg.Context.Raw = make(map[string]string, 1)
				}
				msg.Context.Raw["model_name"] = modelName
			}
			markFinalOutbound(&msg)
			al.bus.PublishOutbound(ctx, msg)
		}
	}

	if result.finalContent != "" {
		responsePreview := utils.Truncate(result.finalContent, 120)
		logger.InfoCF("agent", fmt.Sprintf("Response: %s", responsePreview),
			map[string]any{
				"agent_id":     agent.ID,
				"session_key":  opts.Dispatch.SessionKey,
				"iterations":   ts.currentIteration(),
				"final_length": len(result.finalContent),
			})
	}

	return result.finalContent, nil
}

// turnNotifiedError marks a turn error whose user-facing notification was
// already published by publishTurnError. Legacy error paths (maybePublishError)
// consult it via errors.As to avoid sending a duplicate message for the same
// failure. Unwraps to the original error so classification keeps working.
type turnNotifiedError struct {
	err error
}

func (e *turnNotifiedError) Error() string { return e.err.Error() }
func (e *turnNotifiedError) Unwrap() error { return e.err }

// publishTurnError surfaces a failed turn to the user's chat. Without it a
// turn that dies mid-flight (e.g. all fallback models rate-limited) leaves
// nothing but a sealed streaming card, and the user cannot tell a model
// outage from a silent hang. Best effort: publishing failures are logged
// only. Returns true when the notification actually went out, so the caller
// can suppress duplicate legacy error messages.
func (al *AgentLoop) publishTurnError(ctx context.Context, ts *turnState, err error) bool {
	if ts == nil || err == nil || constants.IsInternalChannel(ts.channel) {
		return false
	}
	// A visible-output stream failure already sealed the live card (with the
	// partial answer and an interrupt status) — an extra plain-text error
	// would duplicate what the user just watched.
	if isConfiguredStreamingVisibleError(err) {
		return false
	}
	if ctx.Err() != nil {
		// The turn context (and maybe the whole request) is already gone;
		// deliver on a bounded detached context like the stream seal does.
		detached, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ctx = detached
	}
	text := mapTurnErrorToUserMessage(err)
	if pubErr := al.bus.PublishOutbound(ctx, outboundMessageForTurn(ts, text)); pubErr != nil {
		logger.WarnCF("agent", "Failed to publish turn error to user",
			map[string]any{
				"turn_id": ts.turnID,
				"error":   pubErr.Error(),
			})
		return false
	}
	return true
}

// selectCandidates returns the model candidates and resolved model name to use
// for a conversation turn. When model routing is configured and the incoming
// message scores below the complexity threshold, it returns the light model
// candidates instead of the primary ones.
//
// The returned (candidates, model) pair is used for all LLM calls within one
// turn — tool follow-up iterations use the same tier as the initial call so
// that a multi-step tool chain doesn't switch models mid-way.

// resolveContextManager selects the ContextManager implementation based on config.

// GetStartupInfo returns information about loaded tools and skills for logging.

// formatMessagesForLog formats messages for logging

// formatToolsForLog formats tool definitions for logging

// summarizeSession summarizes the conversation history for a session.
// findNearestUserMessage finds the nearest user message to the given index.
// It searches backward first, then forward if no user message is found.
// retryLLMCall calls the LLM with retry logic.
// summarizeBatch summarizes a batch of messages.
// estimateTokens estimates the number of tokens in a message list.
// Counts Content, ToolCalls arguments, and ToolCallID metadata so that
// tool-heavy conversations are not systematically undercounted.

// askSideQuestion handles /btw commands by creating an isolated provider instance
// that doesn't share state with the main conversation provider.

// shallowCloneLLMOptions creates a shallow copy of LLM options map.
// Note: This is a shallow copy - nested maps/slices are shared.

// hasMediaRefs checks if any message has media references.

// isolatedSideQuestionProvider creates a separate provider instance for /btw commands
// to avoid sharing state with the main conversation provider.

// sideQuestionModelConfig resolves the model config for side questions.

// sideQuestionModelName determines which model name to use for side questions.

// modelNameFromIdentityKey extracts the model name from an identity key.

// closeProviderIfStateful closes a provider if it implements StatefulProvider.

// makePendingTurnID generates a unique turn ID for placeholder turns.
// Format: "pending-{sessionKey}-{sequence}"

// isNativeSearchProvider reports whether the given LLM provider implements
// NativeSearchCapable and returns true for SupportsNativeSearch.

// filterClientWebSearch returns a copy of tools with the client-side
// web_search tool removed. Used when native provider search is preferred.

// Helper to extract provider from registry for cleanup

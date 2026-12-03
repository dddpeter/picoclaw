//go:build !mipsle && !netbsd && !(freebsd && arm)

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dddpeter/limulus/pkg/logger"
	"github.com/dddpeter/limulus/pkg/providers"
	"github.com/dddpeter/limulus/pkg/providers/protocoltypes"
	"github.com/dddpeter/limulus/pkg/seahorse"
	"github.com/dddpeter/limulus/pkg/session"
	"github.com/dddpeter/limulus/pkg/tokenizer"
)

// seahorseContextManager adapts seahorse.Engine to agent.ContextManager.
type seahorseContextManager struct {
	engine   *seahorse.Engine
	sessions session.SessionStore // for startup bootstrap
	al       *AgentLoop           // for resolving the agent that owns a session

	// bootstrapped tracks session keys whose bootstrap decision has been
	// made — either by the startup walk of the default agent's store, or by
	// the lazy probe on first Assemble. LoadOrStore guarantees a single
	// flyer per session, which engine.Bootstrap (no session-level locking)
	// requires from its callers.
	bootstrapped sync.Map
}

// newSeahorseContextManager creates a seahorse-backed ContextManager.
func newSeahorseContextManager(_ json.RawMessage, al *AgentLoop) (ContextManager, error) {
	if al == nil {
		return nil, fmt.Errorf("seahorse: AgentLoop is required")
	}

	// Resolve workspace for DB path
	// DB stores session data, so it goes in sessions/ directory
	agent := al.registry.GetDefaultAgent()
	dbPath := agent.Workspace + "/sessions/seahorse.db"

	// Create CompleteFn from provider
	completeFn := providerToCompleteFn(agent.Provider, agent.Model)

	// Create engine
	engine, err := seahorse.NewEngine(seahorse.Config{
		DBPath: dbPath,
	}, completeFn)
	if err != nil {
		return nil, fmt.Errorf("seahorse: create engine: %w", err)
	}

	mgr := &seahorseContextManager{
		engine:   engine,
		sessions: agent.Sessions,
		al:       al,
	}

	// Register seahorse tools with the agent's tool registry
	retrieval := mgr.engine.GetRetrieval()
	al.RegisterTool(seahorse.NewGrepTool(retrieval))
	al.RegisterTool(seahorse.NewExpandTool(retrieval))
	// Model-initiated compaction (fork, agentscope-go borrowing §二):
	// registered alongside the seahorse retrieval tools because its honesty
	// copy points at short_expand for recovering summarized detail — that
	// promise only holds under the seahorse engine. The flag it raises is
	// consumed by compactBeforeLLMCall regardless of the manager.
	al.RegisterTool(NewCompactContextTool())

	// Bootstrap all existing sessions of the default agent at startup and mark
	// them as handled. Sessions owned by routed agents are covered lazily on
	// first Assemble (see lazyBootstrapSession): the registry may not be fully
	// populated here, and agents added at runtime would be missed otherwise.
	if agent.Sessions != nil {
		ctx := context.Background()
		for _, sessionKey := range agent.Sessions.ListSessions() {
			mgr.bootstrapFromStore(ctx, agent.Sessions, sessionKey)
			mgr.bootstrapped.Store(sessionKey, struct{}{})
		}
	}

	return mgr, nil
}

// providerToCompleteFn wraps providers.LLMProvider as a seahorse.CompleteFn.
func providerToCompleteFn(provider providers.LLMProvider, model string) seahorse.CompleteFn {
	return func(ctx context.Context, prompt string, opts seahorse.CompleteOptions) (string, error) {
		resp, err := provider.Chat(
			ctx,
			[]providers.Message{{Role: "user", Content: prompt}},
			nil, // no tools for summarization
			model,
			map[string]any{
				"max_tokens":       opts.MaxTokens,
				"temperature":      opts.Temperature,
				"prompt_cache_key": "seahorse",
			},
		)
		if err != nil {
			return "", err
		}
		return resp.Content, nil
	}
}

// Assemble builds budget-aware context from seahorse SQLite.
func (m *seahorseContextManager) Assemble(ctx context.Context, req *AssembleRequest) (*AssembleResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("seahorse assemble: nil request")
	}

	// Recover history the startup bootstrap could not have covered: sessions
	// owned by routed (non-default) agents, agents registered after startup,
	// or a seahorse DB rebuilt after loss/corruption. JSONL is dual-written on
	// every turn, so it is always the complete recovery source.
	m.lazyBootstrapSession(ctx, req.SessionKey)

	budget := req.Budget
	if budget <= 0 {
		budget = 100000
	}

	// Reserve space for model response (spec lines 1400-1410)
	effectiveBudget := budget - req.MaxTokens
	if effectiveBudget <= 0 {
		// MaxTokens >= budget is a configuration problem
		// Use 50% as minimum to avoid guaranteed overflow
		logger.WarnCF("agent", "MaxTokens >= budget, using 50% fallback",
			map[string]any{"budget": budget, "max_tokens": req.MaxTokens})
		effectiveBudget = budget / 2
	}

	result, err := m.engine.Assemble(ctx, req.SessionKey, seahorse.AssembleInput{
		Budget: effectiveBudget,
	})
	if err != nil {
		return nil, fmt.Errorf("seahorse assemble: %w", err)
	}
	if result == nil {
		// Ignored/stateless sessions: the engine returns nil, nil. Heartbeat
		// turns run with NoHistory so this is defensive, but a direct Assemble
		// (or a user-configured stateless pattern) must not panic.
		return &AssembleResponse{}, nil
	}

	history := seahorseToProviderMessages(result)

	// Summary is already formatted as XML with system prompt addition by assembler
	return &AssembleResponse{
		History: history,
		Summary: result.Summary,
	}, nil
}

// Compact compresses conversation history via seahorse summarization.
func (m *seahorseContextManager) Compact(ctx context.Context, req *CompactRequest) error {
	_, err := m.CompactWithStats(ctx, req)
	return err
}

// CompactWithStats is Compact with engine-reported reclamation stats (the
// JSONL transcript never shrinks, so callers cannot derive them from message
// counts — review P1-5). Manual compactions narrow the protected fresh tail
// to manualCompactKeepTail (octop borrowing §五 keep-6).
func (m *seahorseContextManager) CompactWithStats(
	ctx context.Context,
	req *CompactRequest,
) (*compactEngineStats, error) {
	if req == nil {
		return nil, nil
	}

	// For retry (LLM overflow), use aggressive CompactUntilUnder to guarantee
	// context shrinks below budget (spec lines ~1410).
	if req.Reason == ContextCompressReasonRetry && req.Budget > 0 {
		res, err := m.engine.CompactUntilUnder(ctx, req.SessionKey, req.Budget)
		return engineStatsFrom(res), err
	}

	keepTail := 0
	if req.Reason == ContextCompressReasonManual {
		keepTail = manualCompactKeepTail
	}
	res, err := m.engine.Compact(ctx, req.SessionKey, seahorse.CompactInput{
		Force:    req.Reason == ContextCompressReasonRetry || req.Reason == ContextCompressReasonManual,
		Budget:   &req.Budget,
		KeepTail: keepTail,
	})
	return engineStatsFrom(res), err
}

// engineStatsFrom adapts the seahorse result; nil stays nil so callers can
// distinguish "stats unavailable" from "nothing happened".
func engineStatsFrom(res *seahorse.CompactResult) *compactEngineStats {
	if res == nil {
		return nil
	}
	return &compactEngineStats{
		TokensSaved: res.TokensSaved,
		Summaries:   res.LeafSummaries + res.CondensedSummaries,
	}
}

// Ingest records a message into seahorse SQLite.
// All existing sessions are bootstrapped at startup, so this only ingests new messages.
func (m *seahorseContextManager) Ingest(ctx context.Context, req *IngestRequest) error {
	if req == nil {
		return nil
	}

	msg := providerToSeahorseMessage(req.Message)
	_, err := m.engine.Ingest(ctx, req.SessionKey, []seahorse.Message{msg})
	return err
}

// Clear removes all stored context for a session (seahorse DB + JSONL).
func (m *seahorseContextManager) Clear(ctx context.Context, sessionKey string) error {
	if err := m.engine.ClearSession(ctx, sessionKey); err != nil {
		return err
	}
	// The session may belong to a routed (non-default) agent whose JSONL
	// store differs from the bootstrap store, so clear the owner's store.
	sessions := m.sessions
	if m.al != nil {
		if agent := m.al.agentForSession(sessionKey); agent != nil && agent.Sessions != nil {
			sessions = agent.Sessions
		}
	}
	if sessions != nil {
		sessions.SetHistory(sessionKey, []providers.Message{})
		sessions.SetSummary(sessionKey, "")
		return sessions.Save(sessionKey)
	}
	return nil
}

// lazyBootstrapSession runs once per session key (LoadOrStore): reconcile the
// owning agent's JSONL history into SQLite before the first assembly. Covers
// what the startup bootstrap misses — routed-agent sessions, agents
// registered after startup, or a seahorse DB that lost ground to the JSONL
// dual-write (migration, corruption, partial rebuild). engine.Bootstrap is
// reconcile semantics, so the steady state (DB already in sync) is a no-op
// compare; JSONL is dual-written every turn, making it the complete source.
// The done-marker keeps the steady-state cost at a map load plus one JSONL
// read for the lifetime of the process.
func (m *seahorseContextManager) lazyBootstrapSession(ctx context.Context, sessionKey string) {
	if m.al == nil {
		return
	}
	if _, done := m.bootstrapped.LoadOrStore(sessionKey, struct{}{}); done {
		return
	}
	if !m.engine.ShouldPersistSession(sessionKey) {
		return
	}
	// agentForSession walks every agent's store to locate the owner; run it
	// only on the miss path, mirroring how Clear resolves the owner.
	owner := m.al.agentForSession(sessionKey)
	if owner == nil || owner.Sessions == nil {
		return
	}
	m.bootstrapFromStore(ctx, owner.Sessions, sessionKey)
}

// bootstrapFromStore reconciles a session's JSONL history (from the given
// store) into seahorse SQLite. engine.Bootstrap is reconcile semantics:
// longest matching prefix plus delta, clear-and-rebuild on mismatch — safe to
// call against a DB that already holds part of the history.
func (m *seahorseContextManager) bootstrapFromStore(
	ctx context.Context,
	store session.SessionStore,
	sessionKey string,
) {
	if store == nil {
		return
	}

	history := store.GetHistory(sessionKey)
	if len(history) == 0 {
		return
	}

	// Convert provider messages to seahorse messages
	msgs := make([]seahorse.Message, len(history))
	for i, h := range history {
		msgs[i] = providerToSeahorseMessage(h)
	}

	if err := m.engine.Bootstrap(ctx, sessionKey, msgs); err != nil {
		logger.WarnCF("seahorse", "bootstrap", map[string]any{
			"session": sessionKey,
			"error":   err.Error(),
		})
		return
	}
	// Debug, not info: the reconcile no-ops when DB and JSONL are already in
	// sync, which is the common case on every fresh session's first Assemble.
	logger.DebugCF("seahorse", "bootstrapped session from JSONL", map[string]any{
		"session":  sessionKey,
		"messages": len(msgs),
	})
}

// providerToSeahorseMessage converts a providers.Message to a seahorse.Message.
func providerToSeahorseMessage(msg protocoltypes.Message) seahorse.Message {
	result := seahorse.Message{
		Role:             msg.Role,
		Content:          msg.Content,
		ModelName:        msg.ModelName,
		ReasoningContent: msg.ReasoningContent,
		TokenCount:       tokenizer.EstimateMessageTokens(msg),
		CreatedAt:        normalizeSeahorseMessageCreatedAt(msg.CreatedAt),
	}

	// Text part (fork, 2026-10-05): AddMessageWithPartsAndReasoning derives the
	// DB content column from Parts alone, so a message carrying tool_use/media
	// parts used to lose its text entirely — and replay then fed the derived
	// "[tool_use: ...]" marker lines back to the LLM as assistant prose (the
	// tool-call parrot root cause). Storing the text as a real part keeps it
	// retrievable and lets replay reconstruct clean content. Tool-result
	// messages already carry their text in the tool_result part; pure-text
	// messages keep going through the no-parts path, so bootstrap
	// parts-matching against pre-fork rows stays stable.
	if msg.Content != "" && msg.ToolCallID == "" && (len(msg.ToolCalls) > 0 || len(msg.Media) > 0) {
		result.Parts = append(result.Parts, seahorse.MessagePart{
			Type: "text",
			Text: msg.Content,
		})
	}

	// Convert ToolCalls → MessageParts
	for _, tc := range msg.ToolCalls {
		part := seahorse.MessagePart{
			Type:       "tool_use",
			Name:       tc.Function.Name,
			Arguments:  tc.Function.Arguments,
			ToolCallID: tc.ID,
		}
		result.Parts = append(result.Parts, part)
	}

	// Convert tool result
	if msg.ToolCallID != "" {
		part := seahorse.MessagePart{
			Type:       "tool_result",
			ToolCallID: msg.ToolCallID,
			Text:       msg.Content,
		}
		result.Parts = append(result.Parts, part)
	}

	// Convert media attachments
	for _, mediaURI := range msg.Media {
		part := seahorse.MessagePart{
			Type:     "media",
			MediaURI: mediaURI,
		}
		result.Parts = append(result.Parts, part)
	}

	return result
}

func normalizeSeahorseMessageCreatedAt(createdAt *time.Time) time.Time {
	if createdAt == nil || createdAt.IsZero() {
		return time.Time{}
	}
	return createdAt.UTC().Truncate(time.Second)
}

// seahorseToProviderMessages converts a seahorse.AssembleResult to []providers.Message.
func seahorseToProviderMessages(result *seahorse.AssembleResult) []protocoltypes.Message {
	messages := make([]protocoltypes.Message, 0, len(result.Messages))

	// Convert assembled messages (which already include summary XML messages)
	for _, msg := range result.Messages {
		pm := protocoltypes.Message{
			Role:      msg.Role,
			ModelName: msg.ModelName,
		}

		// Reconstruct content from text parts only (fork, 2026-10-05). The
		// DB content column holds partsToReadableContent output whose
		// "[tool_use: ...]"/"[tool_result ...]"/"[media: ...]" marker lines
		// must never reach the LLM as message prose — models that see enough
		// of them start parroting the format in their answers instead of
		// using the tool-call channel (observed 2026-10-05, MiniMax-M3).
		// Rows written before the text-part storage fix carry no text part;
		// they fall back to the readable column with marker lines stripped,
		// so legacy sessions stop feeding markers too. Tool-result text is
		// filled from its part in the loop below.
		if len(msg.Parts) > 0 {
			texts := make([]string, 0, 1)
			for _, part := range msg.Parts {
				if part.Type == "text" && part.Text != "" {
					texts = append(texts, part.Text)
				}
			}
			pm.Content = strings.Join(texts, "\n")
			if pm.Content == "" {
				pm.Content = stripToolCallParrot(msg.Content)
			}
		} else {
			pm.Content = msg.Content
		}
		pm.ReasoningContent = msg.ReasoningContent

		// Reconstruct ToolCalls from parts
		for _, part := range msg.Parts {
			if part.Type == "tool_use" {
				pm.ToolCalls = append(pm.ToolCalls, protocoltypes.ToolCall{
					ID:   part.ToolCallID,
					Type: "function", // Required by OpenAI-compatible APIs (GLM, etc.)
					Function: &protocoltypes.FunctionCall{
						Name:      part.Name,
						Arguments: part.Arguments,
					},
				})
			}
			if part.Type == "tool_result" {
				pm.ToolCallID = part.ToolCallID
				if pm.Content == "" && part.Text != "" {
					pm.Content = part.Text
				}
			}
			if part.Type == "media" && part.MediaURI != "" {
				pm.Media = append(pm.Media, part.MediaURI)
			}
		}

		// Assistant turns get one more pass: a parroted answer is stored
		// verbatim (history keeps the original), so its marker lines must be
		// dropped here too or the self-reinforcement loop never breaks.
		// User messages keep their content verbatim — a user quoting the
		// format is legitimate — and tool output is ground truth.
		if msg.Role == "assistant" {
			pm.Content = stripToolCallParrot(pm.Content)
		}

		messages = append(messages, pm)
	}

	return messages
}

func init() {
	if err := RegisterContextManager("seahorse", newSeahorseContextManager); err != nil {
		panic(fmt.Sprintf("register seahorse context manager: %v", err))
	}
}

package commands

import (
	"context"

	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/cron"
	"github.com/dddpeter/limulus/pkg/evolution"
)

type MCPServerInfo struct {
	Name      string
	Enabled   bool
	Deferred  bool
	Connected bool
	ToolCount int
}

type MCPToolParameterInfo struct {
	Name        string
	Type        string
	Description string
	Required    bool
}

type MCPToolInfo struct {
	Name        string
	Description string
	Parameters  []MCPToolParameterInfo
}

// ContextStats describes current session context window usage.
type ContextStats struct {
	UsedTokens        int
	TotalTokens       int // model context window
	HistoryTokens     int // history-only tokens (what maybeSummarize checks)
	CompressAtTokens  int // hard budget compression threshold
	SummarizeAtTokens int // soft summarization trigger
	UsedPercent       int // 0-100
	MessageCount      int
	// Segments partitions UsedTokens by origin (octop borrowing §五):
	// system_prompt / skills / tool_definitions / mcp / subagents /
	// conversation. Nil when unavailable.
	Segments []ContextSegment
}

// ContextSegment is one origin bucket of the context window usage.
type ContextSegment struct {
	Key    string
	Tokens int
}

// Compact outcome states for the /compact command (octop borrowing §五).
const (
	CompactStateDone        = "done"
	CompactStateScheduled   = "scheduled"
	CompactStateNothing     = "nothing_to_compact"
	CompactStateBusy        = "busy"
	CompactStateUnavailable = "unavailable"
)

// CompactOutcome reports a forced context compaction: message and token
// counts before/after, mirroring octop's CompactResult contract
// (summarized count + a usage delta the caller can show without a fresh
// model call).
type CompactOutcome struct {
	State            string // done | scheduled | nothing_to_compact | busy
	MessagesBefore   int
	MessagesAfter    int
	UsedBefore       int
	UsedAfter        int
	TotalTokens      int
	CompressAtTokens int
	// TokensSaved is the engine-reported reclamation (seahorse). The JSONL
	// transcript never shrinks, so MessagesAfter alone under-reports what
	// the live context window lost. 0 = engine stats unavailable (legacy).
	TokensSaved int
}

// StopResult describes the outcome of a stop request for the current session.
type StopResult struct {
	Stopped  bool
	TaskName string
}

// Runtime provides runtime dependencies to command handlers. It is constructed
// per-request by the agent loop so that per-request state (like session scope)
// can coexist with long-lived callbacks (like GetModelInfo).
type Runtime struct {
	Config             *config.Config
	GetModelInfo       func() (name, provider string)
	AskSideQuestion    func(ctx context.Context, question string) (string, error)
	ListAgentIDs       func() []string
	ListDefinitions    func() []Definition
	ListSkillNames     func() []string
	ListMCPServers     func(ctx context.Context) []MCPServerInfo
	ListMCPTools       func(ctx context.Context, serverName string) ([]MCPToolInfo, error)
	GetEnabledChannels func() []string
	GetActiveTurn      func() any // Returning any to avoid circular dependency with agent package
	GetContextStats    func() *ContextStats
	// RunCompact force-compacts the current session's context (octop
	// borrowing §五). Idle sessions run synchronously and report stats;
	// busy/active sessions schedule at turn end without blocking.
	RunCompact        func(ctx context.Context) (*CompactOutcome, error)
	GetStatusOverview func() *StatusOverview
	SwitchModel       func(value string) (oldModel string, err error)
	ResetModel        func() (model string, err error)
	SetSessionTitle   func(title string) bool
	GetSessionTitle   func() (title, source string, ok bool)
	SwitchChannel     func(value string) error
	ClearHistory      func() error
	// NewSession archives the current conversation into a fresh session and
	// clears the live one; archived reports whether anything was preserved.
	// When nil, /new falls back to ClearHistory (plain in-place wipe).
	NewSession func() (archived bool, err error)
	// RevertTurn undoes workspace checkpoint versions (trae borrowing
	// 增量清单 §2.1). arg: "" (undo newest), "list", or a version id.
	// When nil, /revert replies that snapshots are unavailable.
	RevertTurn     func(channel, chatID string, arg string) (string, error)
	ReloadConfig   func() error
	StopActiveTurn func() (StopResult, error)
	// Cron automation surface (all optional; nil entries make /cron
	// sub-commands reply with unavailableMsg).
	SkillDrafts           func() []evolution.SkillDraft
	DraftByID             func(id string) (evolution.SkillDraft, bool)
	DecideDraft           func(ctx context.Context, id string, accept bool) (evolution.SkillDraft, error)
	CronJobs              func() []cron.CronJob
	CronSuggestions       func() []cron.Suggestion
	AcceptCronSuggestion  func(channel, chatID, id string) (jobID string, err error)
	DismissCronSuggestion func(id string) error
}

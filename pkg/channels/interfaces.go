package channels

import (
	"context"
	"time"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/commands"
)

// TypingCapable — channels that can show a typing/thinking indicator.
// StartTyping begins the indicator and returns a stop function.
// The stop function MUST be idempotent and safe to call multiple times.
type TypingCapable interface {
	StartTyping(ctx context.Context, chatID string) (stop func(), err error)
}

// MessageEditor — channels that can edit an existing message.
// messageID is always string; channels convert platform-specific types internally.
type MessageEditor interface {
	EditMessage(ctx context.Context, chatID string, messageID string, content string) error
}

// MessageEditorWithPayload extends MessageEditor for channels that can update
// structured message metadata in addition to plain text content.
type MessageEditorWithPayload interface {
	EditMessageWithPayload(
		ctx context.Context,
		chatID string,
		messageID string,
		payload map[string]any,
	) error
}

// MessageDeleter — channels that can delete a message by ID.
type MessageDeleter interface {
	DeleteMessage(ctx context.Context, chatID string, messageID string) error
}

// ReactionCapable — channels that can add a reaction (e.g. 👀) to an inbound message.
// ReactToMessage adds a reaction and returns an undo function to remove it.
// The undo function MUST be idempotent and safe to call multiple times.
type ReactionCapable interface {
	ReactToMessage(ctx context.Context, chatID, messageID string) (undo func(), err error)
}

// PlaceholderCapable — channels that can send a placeholder message
// (e.g. "Thinking... 💭") that will later be edited to the actual response.
// The channel MUST also implement MessageEditor for the placeholder to be useful.
// SendPlaceholder returns the platform message ID of the placeholder so that
// Manager.preSend can later edit it via MessageEditor.EditMessage.
type PlaceholderCapable interface {
	SendPlaceholder(ctx context.Context, chatID string) (messageID string, err error)
}

// StreamingCapable — channels that can show partial LLM output in real-time.
// The channel SHOULD gracefully degrade if the platform rejects streaming
// (e.g. Telegram bot without forum mode). In that case, Update becomes a no-op
// and Finalize still delivers the final message.
type StreamingCapable interface {
	BeginStream(ctx context.Context, chatID string) (Streamer, error)
}

// SessionScopedBeginStreamer — optional StreamingCapable extension for
// channels that key streaming surfaces by chatID: the manager passes the
// turn's sessionKey so reuse can be scoped to one session. Without it,
// concurrent turns from different sessions in one chat (sender-scoped
// session dimensions) would share — and fight over — a single surface
// (docs/design/2026-10-04-feishu-streaming-card-bug-review.zh.md §3).
type SessionScopedBeginStreamer interface {
	BeginStreamForSession(ctx context.Context, chatID, sessionKey string) (Streamer, error)
}

// SteeringNotifyCapable — streaming channels that can acknowledge a steering
// message (a user message queued for the active turn) on the turn's streaming
// surface. sessionKey scopes the surface to the steering target's session;
// NotifySteeringInChat returns false when there is no active streaming
// surface for the chat.
type SteeringNotifyCapable interface {
	NotifySteeringInChat(ctx context.Context, chatID, sessionKey, preview string) bool
}

// Streamer is defined in pkg/bus to avoid circular imports.
// This alias keeps channel implementations using channels.Streamer unchanged.
type Streamer = bus.Streamer

// PlaceholderRecorder is injected into channels by Manager.
// Channels call these methods on inbound to register typing/placeholder state.
// Manager uses the registered state on outbound to stop typing and edit placeholders.
type PlaceholderRecorder interface {
	RecordPlaceholder(channel, chatID, placeholderID string)
	RecordTypingStop(channel, chatID string, stop func())
	RecordReactionUndo(channel, chatID string, undo func())
}

// TurnEndCapable is implemented by channels that want an explicit
// turn-final signal broadcast to their clients. The agent loop calls
// Manager.InvokeTurnEnd when a dispatched message finishes processing (all
// LLM/tool iterations included); channels that implement this interface get
// their NotifyTurnEnd invoked exactly once per dispatched message.
type TurnEndCapable interface {
	NotifyTurnEnd(chatID string)
}

// CommandRegistrarCapable is implemented by channels that can register
// command menus with their upstream platform (e.g. Telegram BotCommand).
// Channels that do not support platform-level command menus can ignore it.
type CommandRegistrarCapable interface {
	RegisterCommands(ctx context.Context, defs []commands.Definition) error
}

// ApprovalPrompt describes one pending tool-approval question for channels
// that can render it as an interactive card.
type ApprovalPrompt struct {
	SessionKey string
	AgentID    string
	Tool       string
	// Preview is the command (or argument JSON) about to run, already
	// bounded in length by the agent side.
	Preview string
	// Timeout is how long the agent will wait for an answer before
	// failing closed; show it so the user knows the question expires.
	Timeout time.Duration
}

// ApprovalPromptCapable is implemented by channels that render approval
// prompts as interactive cards (buttons) instead of plain text. The agent
// falls back to a text prompt when the target channel does not implement it
// or when rendering fails. Button clicks route back as the approval protocol
// replies (/approve /deny) through the normal inbound path.
type ApprovalPromptCapable interface {
	ShowApprovalPrompt(ctx context.Context, chatID string, prompt ApprovalPrompt) error
}

package session

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"github.com/dddpeter/limulus/pkg/memory"
	"github.com/dddpeter/limulus/pkg/providers"
)

// JSONLBackend adapts a memory.Store into the SessionStore interface.
// Write errors are logged rather than returned, matching the fire-and-forget
// contract of SessionManager that the agent loop relies on.
type JSONLBackend struct {
	store memory.Store
}

type metaAwareStore interface {
	GetSessionMeta(ctx context.Context, sessionKey string) (memory.SessionMeta, error)
	UpsertSessionMeta(ctx context.Context, sessionKey string, scope json.RawMessage, aliases []string) error
	ResolveSessionKey(ctx context.Context, sessionKey string) (string, bool, error)
}

type aliasPromotingStore interface {
	PromoteAliasHistory(ctx context.Context, sessionKey string, scope json.RawMessage, aliases []string) (bool, error)
}

// MetadataAwareSessionStore exposes structured session metadata operations.
type MetadataAwareSessionStore interface {
	EnsureSessionMetadata(sessionKey string, scope *SessionScope, aliases []string)
	ResolveSessionKey(sessionKey string) string
	GetSessionScope(sessionKey string) *SessionScope
}

// TitleAwareSessionStore exposes optional per-session title operations
// (two-phase title generation, see pkg/agent/session_title.go).
type TitleAwareSessionStore interface {
	SetSessionTitle(sessionKey, title, source string) bool
	GetSessionTitle(sessionKey string) (title, source string, ok bool)
}

// NewJSONLBackend wraps a memory.Store for use as a SessionStore.
func NewJSONLBackend(store memory.Store) *JSONLBackend {
	return &JSONLBackend{store: store}
}

func (b *JSONLBackend) resolveSessionKey(sessionKey string) string {
	metaStore, ok := b.store.(metaAwareStore)
	if !ok {
		return sessionKey
	}
	resolved, found, err := metaStore.ResolveSessionKey(context.Background(), sessionKey)
	if err != nil {
		log.Printf("session: resolve session key: %v", err)
		return sessionKey
	}
	if found && resolved != "" {
		return resolved
	}
	return sessionKey
}

// ResolveSessionKey maps aliases onto their canonical session key when the
// underlying store supports structured metadata. Unknown aliases fall back to
// the original input so existing callers remain compatible.
func (b *JSONLBackend) ResolveSessionKey(sessionKey string) string {
	return b.resolveSessionKey(sessionKey)
}

// EnsureSessionMetadata persists scope and alias metadata for a session.
func (b *JSONLBackend) EnsureSessionMetadata(sessionKey string, scope *SessionScope, aliases []string) {
	metaStore, ok := b.store.(metaAwareStore)
	if !ok {
		return
	}
	sessionKey = strings.TrimSpace(sessionKey)
	if sessionKey == "" {
		return
	}

	var rawScope json.RawMessage
	if scope != nil {
		data, err := json.Marshal(scope)
		if err != nil {
			log.Printf("session: encode session scope: %v", err)
			return
		}
		rawScope = data
	}
	ctx := context.Background()
	if err := metaStore.UpsertSessionMeta(ctx, sessionKey, rawScope, aliases); err != nil {
		log.Printf("session: upsert session metadata: %v", err)
		return
	}

	if promotingStore, ok := b.store.(aliasPromotingStore); ok {
		if _, err := promotingStore.PromoteAliasHistory(ctx, sessionKey, rawScope, aliases); err != nil {
			log.Printf("session: promote alias history: %v", err)
		}
	}
}

// GetSessionScope reads structured scope metadata for a session key or alias.
func (b *JSONLBackend) GetSessionScope(sessionKey string) *SessionScope {
	metaStore, ok := b.store.(metaAwareStore)
	if !ok {
		return nil
	}
	sessionKey = b.resolveSessionKey(sessionKey)
	meta, err := metaStore.GetSessionMeta(context.Background(), sessionKey)
	if err != nil {
		log.Printf("session: get session metadata: %v", err)
		return nil
	}
	if len(meta.Scope) == 0 {
		return nil
	}
	var scope SessionScope
	if err := json.Unmarshal(meta.Scope, &scope); err != nil {
		log.Printf("session: decode session scope: %v", err)
		return nil
	}
	return CloneScope(&scope)
}

type titleAwareStore interface {
	SetSessionTitle(ctx context.Context, sessionKey, title, source string) (bool, error)
}

type titleClearingStore interface {
	ClearSessionTitle(ctx context.Context, sessionKey string) error
}

// SetSessionTitle stores a session title honoring source priority
// (user > llm > derived); returns false when the store does not support
// titles or the existing title outranks the incoming one.
func (b *JSONLBackend) SetSessionTitle(sessionKey, title, source string) bool {
	ts, ok := b.store.(titleAwareStore)
	if !ok {
		return false
	}
	applied, err := ts.SetSessionTitle(context.Background(), b.resolveSessionKey(sessionKey), title, source)
	if err != nil {
		log.Printf("session: set session title: %v", err)
		return false
	}
	return applied
}

// ClearSessionTitle removes the stored title so the next turn re-derives one
// (used by /new session rotation). No-op when the store lacks title support.
func (b *JSONLBackend) ClearSessionTitle(sessionKey string) {
	ts, ok := b.store.(titleClearingStore)
	if !ok {
		return
	}
	if err := ts.ClearSessionTitle(context.Background(), b.resolveSessionKey(sessionKey)); err != nil {
		log.Printf("session: clear session title: %v", err)
	}
}

// ArchiveSessionMetadata copies scope metadata and the stored title from the
// live session onto the archive session (best-effort; used by /new rotation,
// see pkg/agent/session_rotate.go).
func (b *JSONLBackend) ArchiveSessionMetadata(liveKey, archiveKey string) {
	metaStore, ok := b.store.(metaAwareStore)
	if !ok {
		return
	}
	ctx := context.Background()
	meta, err := metaStore.GetSessionMeta(ctx, b.resolveSessionKey(liveKey))
	if err != nil {
		log.Printf("session: read session metadata for archive: %v", err)
		return
	}
	if err := metaStore.UpsertSessionMeta(ctx, archiveKey, meta.Scope, nil); err != nil {
		log.Printf("session: write archive session metadata: %v", err)
		return
	}
	if title := strings.TrimSpace(meta.Title); title != "" {
		if ts, ok := b.store.(titleAwareStore); ok {
			if _, err := ts.SetSessionTitle(ctx, archiveKey, title, meta.TitleSource); err != nil {
				log.Printf("session: set archive session title: %v", err)
			}
		}
	}
}

// GetSessionTitle returns the stored title and its source for a session.
func (b *JSONLBackend) GetSessionTitle(sessionKey string) (string, string, bool) {
	metaStore, ok := b.store.(metaAwareStore)
	if !ok {
		return "", "", false
	}
	meta, err := metaStore.GetSessionMeta(context.Background(), b.resolveSessionKey(sessionKey))
	if err != nil {
		return "", "", false
	}
	if meta.Title == "" {
		return "", "", false
	}
	return meta.Title, meta.TitleSource, true
}

func (b *JSONLBackend) AddMessage(sessionKey, role, content string) {
	sessionKey = b.resolveSessionKey(sessionKey)
	if err := b.store.AddMessage(context.Background(), sessionKey, role, content); err != nil {
		log.Printf("session: add message: %v", err)
	}
}

func (b *JSONLBackend) AddFullMessage(sessionKey string, msg providers.Message) {
	sessionKey = b.resolveSessionKey(sessionKey)
	if err := b.store.AddFullMessage(context.Background(), sessionKey, msg); err != nil {
		log.Printf("session: add full message: %v", err)
	}
}

func (b *JSONLBackend) GetHistory(key string) []providers.Message {
	key = b.resolveSessionKey(key)
	msgs, err := b.store.GetHistory(context.Background(), key)
	if err != nil {
		log.Printf("session: get history: %v", err)
		return []providers.Message{}
	}
	return msgs
}

func (b *JSONLBackend) GetSummary(key string) string {
	key = b.resolveSessionKey(key)
	summary, err := b.store.GetSummary(context.Background(), key)
	if err != nil {
		log.Printf("session: get summary: %v", err)
		return ""
	}
	return summary
}

func (b *JSONLBackend) SetSummary(key, summary string) {
	key = b.resolveSessionKey(key)
	if err := b.store.SetSummary(context.Background(), key, summary); err != nil {
		log.Printf("session: set summary: %v", err)
	}
}

func (b *JSONLBackend) SetHistory(key string, history []providers.Message) {
	key = b.resolveSessionKey(key)
	if err := b.store.SetHistory(context.Background(), key, history); err != nil {
		log.Printf("session: set history: %v", err)
	}
}

func (b *JSONLBackend) TruncateHistory(key string, keepLast int) {
	key = b.resolveSessionKey(key)
	if err := b.store.TruncateHistory(context.Background(), key, keepLast); err != nil {
		log.Printf("session: truncate history: %v", err)
	}
}

// Save persists session state. Since the JSONL store fsyncs every write
// immediately, the data is already durable. Save runs compaction to reclaim
// space from logically truncated messages (no-op when there are none).
func (b *JSONLBackend) Save(key string) error {
	key = b.resolveSessionKey(key)
	return b.store.Compact(context.Background(), key)
}

// Close releases resources held by the underlying store.
func (b *JSONLBackend) Close() error {
	return b.store.Close()
}

// ListSessions returns all known session keys.
func (b *JSONLBackend) ListSessions() []string {
	return b.store.ListSessions()
}

// LastModified exposes the underlying store's session-record mtime (used by
// restart recovery's notification window). Falls back to zero when the store
// cannot answer.
func (b *JSONLBackend) LastModified(sessionKey string) (time.Time, bool) {
	if lm, ok := b.store.(interface {
		LastModified(key string) (time.Time, bool)
	}); ok {
		return lm.LastModified(sessionKey)
	}
	return time.Time{}, false
}

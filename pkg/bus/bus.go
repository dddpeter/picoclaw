package bus

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	runtimeevents "github.com/dddpeter/limulus/pkg/events"
	"github.com/dddpeter/limulus/pkg/logger"
)

// ErrBusClosed is returned when publishing to a closed MessageBus.
var ErrBusClosed = errors.New("message bus closed")

// ErrBusBackpressure is returned when a publish attempt exceeds the configured
// backpressure wait budget and the message is dropped.
var ErrBusBackpressure = errors.New("message bus backpressure")

var (
	ErrMissingInboundContext       = errors.New("inbound message context is required")
	ErrMissingOutboundContext      = errors.New("outbound message context is required")
	ErrMissingOutboundMediaContext = errors.New("outbound media context is required")
)

const defaultBusBufferSize = 64

const (
	defaultAudioPublishTimeout = 150 * time.Millisecond
)

type publishPolicy struct {
	stream string
	// timeout is the backpressure drop budget. When positive, a full channel
	// causes the message to be dropped after this duration. When zero, the
	// publish blocks until context cancellation or bus close (no drop).
	timeout time.Duration
}

type streamStats struct {
	dropped       atomic.Uint64
	lastDropped   atomic.Int64
	lastWaitNanos atomic.Int64
}

type MessageBusStats struct {
	Inbound       StreamStats `json:"inbound"`
	Outbound      StreamStats `json:"outbound"`
	OutboundMedia StreamStats `json:"outbound_media"`
	AudioChunks   StreamStats `json:"audio_chunks"`
	VoiceControls StreamStats `json:"voice_controls"`
}

type StreamStats struct {
	Depth              int       `json:"depth"`
	Capacity           int       `json:"capacity"`
	DroppedTotal       uint64    `json:"dropped_total"`
	LastDroppedAt      time.Time `json:"last_dropped_at,omitempty"`
	LastDropWait       string    `json:"last_drop_wait,omitempty"`
	LastDropWaitMillis int64     `json:"last_drop_wait_ms,omitempty"`
}

// StreamDelegate is implemented by the channel Manager to provide streaming
// capabilities to the agent loop without tight coupling.
type StreamDelegate interface {
	// GetStreamer returns a Streamer for the given channel+chatID if the channel
	// supports streaming. Returns nil, false if streaming is unavailable.
	GetStreamer(ctx context.Context, channel, chatID, sessionKey string) (Streamer, bool)
}

// SteeringNotifyDelegate is an optional StreamDelegate extension: when a user
// message is queued as steering for an active turn, the delegate can surface a
// visual acknowledgement on the turn's streaming surface (e.g. the process
// panel of a streaming card). Best-effort; returns false when no active
// surface accepted the notice.
type SteeringNotifyDelegate interface {
	NotifySteering(ctx context.Context, channel, chatID, sessionKey, preview string) bool
}

// Streamer pushes incremental content to a streaming-capable channel.
// Defined here so the agent loop can use it without importing pkg/channels.
type Streamer interface {
	Update(ctx context.Context, content string) error
	Finalize(ctx context.Context, content string) error
	Cancel(ctx context.Context)
}

// CancelReasonStreamer can receive the cause of a cancellation (stable codes
// like "stop_command" or "stream_error") so the channel can show why a
// response was interrupted. Channels that don't implement it are canceled
// through plain Cancel.
type CancelReasonStreamer interface {
	Streamer
	CancelWithReason(ctx context.Context, reason string)
}

// ContextUsageStreamer can attach final context-window usage metadata when a
// streaming channel's final message replaces the normal outbound response.
type ContextUsageStreamer interface {
	Streamer
	FinalizeWithContext(ctx context.Context, content string, usage *ContextUsage) error
}

// ReasoningStreamer can show incremental model reasoning/thought content
// separately from the final user-visible answer stream.
type ReasoningStreamer interface {
	UpdateReasoning(ctx context.Context, content string) error
	FinalizeReasoning(ctx context.Context, content string) error
}

// ToolStep kinds label what kind of invocation a panel step represents, so
// channels can render peripheral calls (MCP, skills) distinctly from regular
// tool executions.
const (
	// ToolStepKindTool is the zero value: a regular agent tool execution.
	ToolStepKindTool = ""
	// ToolStepKindMCP marks a call routed to an MCP server tool.
	ToolStepKindMCP = "mcp"
	// ToolStepKindSkill marks skill context activated for the turn.
	ToolStepKindSkill = "skill"
	// ToolStepKindText archives a mid-turn assistant text: iterations that
	// continue with tool calls have their prose shown in the answer slot
	// only until the next iteration overwrites it, so the process panel
	// keeps a copy.
	ToolStepKindText = "text"
	// ToolStepKindProgress marks a transient progress beat (heartbeat /
	// stall notices): channels render it as a replaceable status line, not
	// as a timeline entry or a narration pin.
	ToolStepKindProgress = "progress"
)

// ToolStep describes a single tool execution for streaming panels that render
// the agent's tool-call timeline. Args and Result are display previews.
// ActivityEvent is one lightweight tool-execution signal for a live panel
// (P7 M1): no full command line, only a redacted one-line brief. It rides
// the existing streaming channel — no new connection.
type ActivityEvent struct {
	// Tool is the tool name (exec / read_file / mcp_x / …).
	Tool string
	// Brief is the display preview: first line, truncated, secrets stripped.
	Brief string
	// Seq is a monotonic per-turn counter (1,2,3…).
	Seq int
}

// ActivityStreamer can surface live tool-execution activity for panels that
// show progress ("🔧 第N轮 exec: …"). Optional: channels without it drop the
// signal (the bridge's own ledger is the consumer today).
type ActivityStreamer interface {
	AppendActivity(ctx context.Context, ev ActivityEvent) error
}

type ToolStep struct {
	Tool     string
	Args     string
	Result   string
	IsError  bool
	Duration time.Duration
	// Kind labels the invocation type (ToolStepKind*); empty means a regular
	// tool execution.
	Kind string
	// Running marks an in-flight invocation: published when the tool starts,
	// carrying no result yet. Panels render it as a live entry until the
	// completed step for the same call arrives.
	Running bool
}

// ToolStepStreamer can render tool execution steps as they happen, letting a
// channel show a chronological process panel alongside the answer stream.
type ToolStepStreamer interface {
	AppendToolStep(ctx context.Context, step ToolStep) error
}

type MessageBus struct {
	inbound       chan InboundMessage
	outbound      chan OutboundMessage
	outboundMedia chan OutboundMediaMessage
	audioChunks   chan AudioChunk
	voiceControls chan VoiceControl

	closeOnce      sync.Once
	done           chan struct{}
	closed         atomic.Bool
	wg             sync.WaitGroup
	publishMu      sync.Mutex
	streamMu       sync.RWMutex
	streamDelegate StreamDelegate // guarded by streamMu; may be replaced at runtime (a2a chaining)
	eventPublisher atomic.Value   // stores EventPublisher
	inboundStats   streamStats
	outboundStats  streamStats
	mediaStats     streamStats
	audioStats     streamStats
	voiceStats     streamStats
}

// EventPublisher is the minimal runtime event publisher used by MessageBus.
type EventPublisher interface {
	Publish(ctx context.Context, evt runtimeevents.Event) runtimeevents.PublishResult
	PublishNonBlocking(evt runtimeevents.Event) runtimeevents.PublishResult
}

func NewMessageBus() *MessageBus {
	return &MessageBus{
		inbound:       make(chan InboundMessage, defaultBusBufferSize),
		outbound:      make(chan OutboundMessage, defaultBusBufferSize),
		outboundMedia: make(chan OutboundMediaMessage, defaultBusBufferSize),
		audioChunks:   make(chan AudioChunk, defaultBusBufferSize*4), // Audio chunks need more buffer.
		voiceControls: make(chan VoiceControl, defaultBusBufferSize),
		done:          make(chan struct{}),
	}
}

func (mb *MessageBus) enterPublish(ctx context.Context) error {
	mb.publishMu.Lock()
	defer mb.publishMu.Unlock()

	if mb.closed.Load() {
		return ErrBusClosed
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-mb.done:
		return ErrBusClosed
	default:
	}

	mb.wg.Add(1)
	return nil
}

func publish[T any](
	ctx context.Context,
	mb *MessageBus,
	ch chan T,
	msg T,
	policy publishPolicy,
	stats *streamStats,
	scope runtimeevents.Scope,
) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := mb.enterPublish(ctx); err != nil {
		return err
	}
	defer mb.wg.Done()

	// timeout == 0 means no backpressure drop budget; block until context
	// cancellation or bus close. This is the default for critical streams
	// (inbound, outbound, outboundMedia, voiceControl) where dropping
	// messages silently is undesirable.
	if policy.timeout > 0 {
		timer := time.NewTimer(policy.timeout)
		defer timer.Stop()

		select {
		case ch <- msg:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			droppedTotal := stats.dropped.Add(1)
			now := time.Now()
			stats.lastDropped.Store(now.UnixNano())
			stats.lastWaitNanos.Store(policy.timeout.Nanoseconds())
			queueDepth := len(ch)
			queueCap := cap(ch)
			mb.publishDrop(
				policy.stream, scope, "queue_full_timeout",
				policy.timeout, queueDepth, queueCap, droppedTotal,
			)
			logger.WarnCF("bus", "Dropped bus message due to backpressure", map[string]any{
				"stream":         policy.stream,
				"wait_ms":        policy.timeout.Milliseconds(),
				"queue_depth":    queueDepth,
				"queue_capacity": queueCap,
				"dropped_total":  droppedTotal,
			})
			return fmt.Errorf("%w: %s queue full after %s", ErrBusBackpressure, policy.stream, policy.timeout)
		case <-mb.done:
			return ErrBusClosed
		}
	}

	select {
	case ch <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-mb.done:
		return ErrBusClosed
	}
}

func (mb *MessageBus) PublishInbound(ctx context.Context, msg InboundMessage) error {
	msg = NormalizeInboundMessage(msg)
	if msg.Context.isZero() {
		mb.publishFailure("inbound", runtimeScopeFromInboundContext(msg.Context), ErrMissingInboundContext)
		return ErrMissingInboundContext
	}
	if err := publish(ctx, mb, mb.inbound, msg, publishPolicy{
		stream: "inbound",
	}, &mb.inboundStats, runtimeScopeFromInboundContext(msg.Context)); err != nil {
		scope := runtimeScopeFromInboundContext(msg.Context)
		if !errors.Is(err, ErrBusBackpressure) {
			mb.publishFailure("inbound", scope, err)
		}
		return err
	}
	return nil
}

func (mb *MessageBus) InboundChan() <-chan InboundMessage {
	return mb.inbound
}

func (mb *MessageBus) PublishOutbound(ctx context.Context, msg OutboundMessage) error {
	msg = NormalizeOutboundMessage(msg)
	if msg.Context.isZero() {
		mb.publishFailure("outbound", runtimeScopeFromInboundContext(msg.Context), ErrMissingOutboundContext)
		return ErrMissingOutboundContext
	}
	if err := publish(ctx, mb, mb.outbound, msg, publishPolicy{
		stream: "outbound",
	}, &mb.outboundStats, runtimeScopeFromInboundContext(msg.Context)); err != nil {
		scope := runtimeScopeFromInboundContext(msg.Context)
		if !errors.Is(err, ErrBusBackpressure) {
			mb.publishFailure("outbound", scope, err)
		}
		return err
	}
	return nil
}

func (mb *MessageBus) OutboundChan() <-chan OutboundMessage {
	return mb.outbound
}

func (mb *MessageBus) PublishOutboundMedia(ctx context.Context, msg OutboundMediaMessage) error {
	msg = NormalizeOutboundMediaMessage(msg)
	if msg.Context.isZero() {
		mb.publishFailure("outbound_media", runtimeScopeFromInboundContext(msg.Context), ErrMissingOutboundMediaContext)
		return ErrMissingOutboundMediaContext
	}
	if err := publish(ctx, mb, mb.outboundMedia, msg, publishPolicy{
		stream: "outbound_media",
	}, &mb.mediaStats, runtimeScopeFromInboundContext(msg.Context)); err != nil {
		scope := runtimeScopeFromInboundContext(msg.Context)
		if !errors.Is(err, ErrBusBackpressure) {
			mb.publishFailure("outbound_media", scope, err)
		}
		return err
	}
	return nil
}

func (mb *MessageBus) OutboundMediaChan() <-chan OutboundMediaMessage {
	return mb.outboundMedia
}

func (mb *MessageBus) PublishAudioChunk(ctx context.Context, chunk AudioChunk) error {
	if err := publish(ctx, mb, mb.audioChunks, chunk, publishPolicy{
		stream:  "audio_chunk",
		timeout: defaultAudioPublishTimeout,
	}, &mb.audioStats, runtimeScopeFromAudioChunk(chunk)); err != nil {
		scope := runtimeScopeFromAudioChunk(chunk)
		if !errors.Is(err, ErrBusBackpressure) {
			mb.publishFailure("audio_chunk", scope, err)
		}
		return err
	}
	return nil
}

func (mb *MessageBus) AudioChunksChan() <-chan AudioChunk {
	return mb.audioChunks
}

func (mb *MessageBus) PublishVoiceControl(ctx context.Context, ctrl VoiceControl) error {
	if err := publish(ctx, mb, mb.voiceControls, ctrl, publishPolicy{
		stream: "voice_control",
	}, &mb.voiceStats, runtimeScopeFromVoiceControl(ctrl)); err != nil {
		scope := runtimeScopeFromVoiceControl(ctrl)
		if !errors.Is(err, ErrBusBackpressure) {
			mb.publishFailure("voice_control", scope, err)
		}
		return err
	}
	return nil
}

func (mb *MessageBus) VoiceControlsChan() <-chan VoiceControl {
	return mb.voiceControls
}

// SetStreamDelegate registers a StreamDelegate (typically the channel
// Manager). May be called again to replace the delegate (e.g. the gateway
// chaining the a2a registry in front of the manager) — hence the mutex
// instead of atomic.Value, whose Store panics when the concrete type
// changes across calls.
func (mb *MessageBus) SetStreamDelegate(d StreamDelegate) {
	mb.streamMu.Lock()
	mb.streamDelegate = d
	mb.streamMu.Unlock()
}

// SetEventPublisher registers a runtime event publisher for bus errors and lifecycle events.
func (mb *MessageBus) SetEventPublisher(p EventPublisher) {
	mb.eventPublisher.Store(p)
}

// GetStreamer returns a Streamer for the given channel+chatID+session via the delegate.
func (mb *MessageBus) GetStreamer(ctx context.Context, channel, chatID, sessionKey string) (Streamer, bool) {
	mb.streamMu.RLock()
	d := mb.streamDelegate
	mb.streamMu.RUnlock()
	if d != nil {
		return d.GetStreamer(ctx, channel, chatID, sessionKey)
	}
	return nil, false
}

// NotifySteering forwards a steering acknowledgement request to the delegate
// (if it supports it) so an active streaming surface can show the user that
// their mid-turn message was heard.
func (mb *MessageBus) NotifySteering(ctx context.Context, channel, chatID, sessionKey, preview string) bool {
	mb.streamMu.RLock()
	d := mb.streamDelegate
	mb.streamMu.RUnlock()
	if sd, ok := d.(SteeringNotifyDelegate); ok && sd != nil {
		return sd.NotifySteering(ctx, channel, chatID, sessionKey, preview)
	}
	return false
}

func (mb *MessageBus) Stats() MessageBusStats {
	if mb == nil {
		return MessageBusStats{}
	}
	return MessageBusStats{
		Inbound:       snapshotStreamStats(mb.inbound, &mb.inboundStats),
		Outbound:      snapshotStreamStats(mb.outbound, &mb.outboundStats),
		OutboundMedia: snapshotStreamStats(mb.outboundMedia, &mb.mediaStats),
		AudioChunks:   snapshotStreamStats(mb.audioChunks, &mb.audioStats),
		VoiceControls: snapshotStreamStats(mb.voiceControls, &mb.voiceStats),
	}
}

// HealthCheck returns a snapshot of queue depths and cumulative drop counts
// across all streams. It always reports ok=true: backpressure-induced drops are
// reflected in the message string for telemetry but do not affect the boolean.
// Callers that need readiness semantics (e.g. returning 503 when drops occur)
// should inspect Stats() directly and apply their own threshold logic.
func (mb *MessageBus) HealthCheck() (bool, string) {
	stats := mb.Stats()
	totalDropped := stats.Inbound.DroppedTotal +
		stats.Outbound.DroppedTotal +
		stats.OutboundMedia.DroppedTotal +
		stats.AudioChunks.DroppedTotal +
		stats.VoiceControls.DroppedTotal
	message := fmt.Sprintf(
		"in=%d/%d out=%d/%d media=%d/%d audio=%d/%d voice=%d/%d dropped=%d",
		stats.Inbound.Depth,
		stats.Inbound.Capacity,
		stats.Outbound.Depth,
		stats.Outbound.Capacity,
		stats.OutboundMedia.Depth,
		stats.OutboundMedia.Capacity,
		stats.AudioChunks.Depth,
		stats.AudioChunks.Capacity,
		stats.VoiceControls.Depth,
		stats.VoiceControls.Capacity,
		totalDropped,
	)

	return true, message
}

func snapshotStreamStats[T any](ch chan T, stats *streamStats) StreamStats {
	snapshot := StreamStats{
		DroppedTotal: stats.dropped.Load(),
	}
	if ch != nil {
		snapshot.Depth = len(ch)
		snapshot.Capacity = cap(ch)
	}
	if unixNano := stats.lastDropped.Load(); unixNano > 0 {
		snapshot.LastDroppedAt = time.Unix(0, unixNano)
	}
	if waitNanos := stats.lastWaitNanos.Load(); waitNanos > 0 {
		wait := time.Duration(waitNanos)
		snapshot.LastDropWait = wait.String()
		snapshot.LastDropWaitMillis = wait.Milliseconds()
	}
	return snapshot
}

func (mb *MessageBus) Close() {
	mb.closeOnce.Do(func() {
		mb.publishCloseEvent(runtimeevents.KindBusCloseStarted, 0)

		mb.publishMu.Lock()
		mb.closed.Store(true)
		close(mb.done)
		mb.publishMu.Unlock()

		// wait for all ongoing Publish calls to finish, ensuring all messages have been sent to channels or exited
		mb.wg.Wait()

		// close channels safely
		close(mb.inbound)
		close(mb.outbound)
		close(mb.outboundMedia)
		close(mb.audioChunks)
		close(mb.voiceControls)

		// clean up any remaining messages in channels
		drained := 0
		for range mb.inbound {
			drained++
		}
		for range mb.outbound {
			drained++
		}
		for range mb.outboundMedia {
			drained++
		}
		for range mb.audioChunks {
			drained++
		}
		for range mb.voiceControls {
			drained++
		}

		if drained > 0 {
			logger.DebugCF("bus", "Drained buffered messages during close", map[string]any{
				"count": drained,
			})
			mb.publishCloseEvent(runtimeevents.KindBusCloseDrained, drained)
		}
		mb.publishCloseEvent(runtimeevents.KindBusCloseCompleted, drained)
	})
}

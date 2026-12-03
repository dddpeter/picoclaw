package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	"github.com/dddpeter/limulus/pkg/bus"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/providers"
)

type configuredStreamingProvider struct {
	chatCalls    int
	streamCalls  int
	eventCalls   int
	chatModels   []string
	streamModels []string

	chatErr      error
	chatResponse *providers.LLMResponse
	streamPlan   []configuredStreamingCall
	eventPlan    []configuredStreamingEventCall
}

type configuredStreamingCall struct {
	chunks   []string
	response *providers.LLMResponse
	err      error
}

type configuredStreamingEventCall struct {
	chunks   []providers.StreamChunk
	response *providers.LLMResponse
	err      error
}

func (p *configuredStreamingProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
) (*providers.LLMResponse, error) {
	p.chatCalls++
	p.chatModels = append(p.chatModels, model)
	if p.chatErr != nil {
		return nil, p.chatErr
	}
	if p.chatResponse != nil {
		return p.chatResponse, nil
	}
	return &providers.LLMResponse{Content: "chat response"}, nil
}

func (p *configuredStreamingProvider) ChatStream(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
	onChunk func(accumulated string),
) (*providers.LLMResponse, error) {
	p.streamCalls++
	p.streamModels = append(p.streamModels, model)
	var plan configuredStreamingCall
	if len(p.streamPlan) >= p.streamCalls {
		plan = p.streamPlan[p.streamCalls-1]
	}
	for _, chunk := range plan.chunks {
		onChunk(chunk)
	}
	if plan.err != nil {
		return nil, plan.err
	}
	if plan.response != nil {
		return plan.response, nil
	}
	return &providers.LLMResponse{Content: "stream response"}, nil
}

func (p *configuredStreamingProvider) ChatStreamEvents(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
	onChunk func(providers.StreamChunk),
) (*providers.LLMResponse, error) {
	p.eventCalls++
	p.streamCalls++
	p.streamModels = append(p.streamModels, model)
	var plan configuredStreamingEventCall
	if len(p.eventPlan) >= p.eventCalls {
		plan = p.eventPlan[p.eventCalls-1]
	} else if len(p.streamPlan) >= p.eventCalls {
		legacyPlan := p.streamPlan[p.eventCalls-1]
		plan.response = legacyPlan.response
		plan.err = legacyPlan.err
		for _, chunk := range legacyPlan.chunks {
			plan.chunks = append(plan.chunks, providers.StreamChunk{Content: chunk})
		}
	}
	for _, chunk := range plan.chunks {
		onChunk(chunk)
	}
	if plan.err != nil {
		return nil, plan.err
	}
	if plan.response != nil {
		return plan.response, nil
	}
	return &providers.LLMResponse{Content: "stream response"}, nil
}

func (p *configuredStreamingProvider) GetDefaultModel() string {
	return "mock-model"
}

type configuredStreamingChatOnlyProvider struct {
	chatCalls int
}

func (p *configuredStreamingChatOnlyProvider) Chat(
	ctx context.Context,
	messages []providers.Message,
	tools []providers.ToolDefinition,
	model string,
	opts map[string]any,
) (*providers.LLMResponse, error) {
	p.chatCalls++
	return &providers.LLMResponse{Content: "chat only"}, nil
}

func (p *configuredStreamingChatOnlyProvider) GetDefaultModel() string {
	return "mock-model"
}

type configuredStreamingDelegate struct {
	streamer bus.Streamer
}

func (d configuredStreamingDelegate) GetStreamer(
	ctx context.Context,
	channel, chatID, sessionKey string,
) (bus.Streamer, bool) {
	if d.streamer == nil {
		return nil, false
	}
	return d.streamer, true
}

type recordingStreamer struct {
	updates            []string
	finalized          []string
	reasoningUpdates   []string
	reasoningFinalized []string
	events             []string
	canceled           int
}

func (s *recordingStreamer) Update(ctx context.Context, content string) error {
	s.updates = append(s.updates, content)
	s.events = append(s.events, "content:"+content)
	return nil
}

func (s *recordingStreamer) Finalize(ctx context.Context, content string) error {
	s.finalized = append(s.finalized, content)
	s.events = append(s.events, "final:"+content)
	return nil
}

func (s *recordingStreamer) UpdateReasoning(ctx context.Context, content string) error {
	s.reasoningUpdates = append(s.reasoningUpdates, content)
	s.events = append(s.events, "reasoning:"+content)
	return nil
}

func (s *recordingStreamer) FinalizeReasoning(ctx context.Context, content string) error {
	s.reasoningFinalized = append(s.reasoningFinalized, content)
	s.events = append(s.events, "reasoning-final:"+content)
	return nil
}

func (s *recordingStreamer) Cancel(context.Context) {
	s.canceled++
}

type cleanableRecordingStreamer struct {
	recordingStreamer
	clearMarkers int
}

func (s *cleanableRecordingStreamer) ClearFinalizedStreamMarker() {
	s.clearMarkers++
}

type failingFinalizeStreamer struct {
	recordingStreamer
	err error
}

func (s *failingFinalizeStreamer) Finalize(ctx context.Context, content string) error {
	s.finalized = append(s.finalized, content)
	return s.err
}

type failingUpdateStreamer struct {
	recordingStreamer
	err error
}

func (s *failingUpdateStreamer) Update(ctx context.Context, content string) error {
	s.updates = append(s.updates, content)
	return s.err
}

type failNthUpdateStreamer struct {
	recordingStreamer
	failOn int
	err    error
}

func (s *failNthUpdateStreamer) Update(ctx context.Context, content string) error {
	s.updates = append(s.updates, content)
	if len(s.updates) == s.failOn {
		return s.err
	}
	return nil
}

type configuredStreamingAfterHook struct {
	content string
	action  HookAction
}

func (h configuredStreamingAfterHook) BeforeLLM(
	ctx context.Context,
	req *LLMHookRequest,
) (*LLMHookRequest, HookDecision, error) {
	return req, HookDecision{Action: HookActionContinue}, nil
}

func (h configuredStreamingAfterHook) AfterLLM(
	ctx context.Context,
	resp *LLMHookResponse,
) (*LLMHookResponse, HookDecision, error) {
	if h.action == HookActionAbortTurn || h.action == HookActionHardAbort {
		return resp, HookDecision{Action: h.action}, nil
	}
	next := resp.Clone()
	next.Response.Content = h.content
	return next, HookDecision{Action: HookActionModify}, nil
}

type configuredStreamingBeforeModelHook struct {
	model string
}

func (h configuredStreamingBeforeModelHook) BeforeLLM(
	ctx context.Context,
	req *LLMHookRequest,
) (*LLMHookRequest, HookDecision, error) {
	next := req.Clone()
	next.Model = h.model
	return next, HookDecision{Action: HookActionModify}, nil
}

func (h configuredStreamingBeforeModelHook) AfterLLM(
	ctx context.Context,
	resp *LLMHookResponse,
) (*LLMHookResponse, HookDecision, error) {
	return resp, HookDecision{Action: HookActionContinue}, nil
}

func TestConfiguredStreamingEligibilityGates(t *testing.T) {
	tests := []struct {
		name               string
		channel            string
		channelStreaming   bool
		modelStreaming     bool
		modelStreamingOmit bool
		fallbacks          []string
		streamingProvider  bool
		streamDelegate     bool
		wantStreamCalls    int
		wantChatCalls      int
	}{
		{
			name:              "channel and model enabled streams",
			channel:           "pico",
			channelStreaming:  true,
			modelStreaming:    true,
			streamingProvider: true,
			streamDelegate:    true,
			wantStreamCalls:   1,
		},
		{
			name:              "wecom channel and model enabled streams",
			channel:           "wecom",
			channelStreaming:  true,
			modelStreaming:    true,
			streamingProvider: true,
			streamDelegate:    true,
			wantStreamCalls:   1,
		},
		{
			name:              "channel disabled uses chat",
			channel:           "pico",
			modelStreaming:    true,
			streamingProvider: true,
			streamDelegate:    true,
			wantChatCalls:     1,
		},
		{
			name:              "model disabled uses chat",
			channel:           "pico",
			channelStreaming:  true,
			streamingProvider: true,
			streamDelegate:    true,
			wantChatCalls:     1,
		},
		{
			// Fork default-on: a model entry that omits the streaming block
			// (nil *bool) streams as long as the channel switch is on.
			name:               "model omitted still streams",
			channel:            "pico",
			channelStreaming:   true,
			modelStreamingOmit: true,
			streamingProvider:  true,
			streamDelegate:     true,
			wantStreamCalls:    1,
		},
		{
			name:             "provider without streaming uses chat",
			channel:          "pico",
			channelStreaming: true,
			modelStreaming:   true,
			streamDelegate:   true,
			wantChatCalls:    1,
		},
		{
			name:              "multi candidate fallback still streams primary",
			channel:           "pico",
			channelStreaming:  true,
			modelStreaming:    true,
			fallbacks:         []string{"fallback-model"},
			streamingProvider: true,
			streamDelegate:    true,
			wantStreamCalls:   1,
		},
		{
			name:              "missing streamer uses chat",
			channel:           "pico",
			channelStreaming:  true,
			modelStreaming:    true,
			streamingProvider: true,
			wantChatCalls:     1,
		},
		{
			name:              "omitted fields use chat",
			channel:           "pico",
			streamingProvider: true,
			streamDelegate:    true,
			wantChatCalls:     1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newConfiguredStreamingTestConfig(
				t,
				tt.channelStreaming,
				tt.modelStreaming,
				tt.fallbacks,
				tt.modelStreamingOmit,
			)
			msgBus := bus.NewMessageBus()
			if tt.streamDelegate {
				msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: &recordingStreamer{}})
			}

			if tt.streamingProvider {
				provider := &configuredStreamingProvider{}
				al := NewAgentLoop(cfg, msgBus, provider)
				runConfiguredStreamingTurn(t, al, tt.channel)
				if provider.streamCalls != tt.wantStreamCalls {
					t.Fatalf("ChatStream calls = %d, want %d", provider.streamCalls, tt.wantStreamCalls)
				}
				if provider.chatCalls != tt.wantChatCalls {
					t.Fatalf("Chat calls = %d, want %d", provider.chatCalls, tt.wantChatCalls)
				}
				return
			}

			provider := &configuredStreamingChatOnlyProvider{}
			al := NewAgentLoop(cfg, msgBus, provider)
			runConfiguredStreamingTurn(t, al, tt.channel)
			if provider.chatCalls != tt.wantChatCalls {
				t.Fatalf("Chat calls = %d, want %d", provider.chatCalls, tt.wantChatCalls)
			}
		})
	}
}

func TestConfiguredStreamingPreChunkFailureFallsBackToChat(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	msgBus := bus.NewMessageBus()
	streamer := &recordingStreamer{}
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			err: errors.New("stream setup failed"),
		}},
		chatResponse: &providers.LLMResponse{Content: "chat after stream failure"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "chat after stream failure" {
		t.Fatalf("response = %q, want chat fallback response", got)
	}
	if provider.streamCalls != 1 || provider.chatCalls != 1 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:1", provider.streamCalls, provider.chatCalls)
	}
	// The live card survives the pre-output failure and the chain's answer
	// is finalized INTO it (hermes-style) — no plain-text fallback outbound,
	// no interrupt-seal.
	if len(streamer.finalized) != 1 || streamer.finalized[0] != "chat after stream failure" {
		t.Fatalf("streamer finalized = %v, want [chat after stream failure]", streamer.finalized)
	}
	if streamer.canceled != 0 {
		t.Fatalf("streamer canceled = %d, want 0 (card must stay alive)", streamer.canceled)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected plain-text outbound (card carries the answer): %q", outbound.Content)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestConfiguredStreamingDisabledForInternalTurnWithoutUserVisibleOutput(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"internal stream"},
			response: &providers.LLMResponse{Content: "stream response"},
		}},
		chatResponse: &providers.LLMResponse{Content: "chat response"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	opts := configuredStreamingProcessOptions("pico")
	opts.SendResponse = false
	opts.AllowInterimPicoPublish = false

	got, err := al.runAgentLoop(context.Background(), al.GetRegistry().GetDefaultAgent(), opts)
	if err != nil {
		t.Fatalf("runAgentLoop() error = %v", err)
	}
	if got != "chat response" {
		t.Fatalf("response = %q, want chat response", got)
	}
	if provider.streamCalls != 0 || provider.chatCalls != 1 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:0 chat:1", provider.streamCalls, provider.chatCalls)
	}
	if len(streamer.updates) != 0 || len(streamer.finalized) != 0 {
		t.Fatalf("streamer updates=%v finalized=%v, want no streaming output", streamer.updates, streamer.finalized)
	}
}

func TestConfiguredStreamingVisibleSendResponseFalseRetainsFinalizedStreamMarker(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &cleanableRecordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"visible stream"},
			response: &providers.LLMResponse{Content: "stream response"},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "stream response" {
		t.Fatalf("response = %q, want stream response", got)
	}
	if streamer.clearMarkers != 0 {
		t.Fatalf("clear markers = %d, want 0", streamer.clearMarkers)
	}
}

func TestConfiguredStreamingStreamsPicoReasoningBeforeAnswerContent(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		eventPlan: []configuredStreamingEventCall{{
			chunks: []providers.StreamChunk{
				{ReasoningContent: "thinking"},
				{ReasoningContent: "thinking more"},
				{Content: "answer"},
			},
			response: &providers.LLMResponse{
				Content:          "answer",
				ReasoningContent: "thinking more",
			},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")
	if got != "answer" {
		t.Fatalf("response = %q, want answer", got)
	}
	if provider.eventCalls != 1 {
		t.Fatalf("ChatStreamEvents calls = %d, want 1", provider.eventCalls)
	}
	if len(streamer.reasoningUpdates) != 2 {
		t.Fatalf("reasoning updates = %v, want two streamed updates", streamer.reasoningUpdates)
	}
	if len(streamer.updates) != 1 || streamer.updates[0] != "answer" {
		t.Fatalf("content updates = %v, want [answer]", streamer.updates)
	}
	if len(streamer.events) < 3 ||
		streamer.events[0] != "reasoning:thinking" ||
		streamer.events[1] != "reasoning:thinking more" ||
		streamer.events[2] != "content:answer" {
		t.Fatalf("stream event order = %v, want reasoning before answer content", streamer.events)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("expected streamed reasoning to avoid a later thought outbound, got %+v", outbound)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestConfiguredStreamingSuppressesPicoReasoningWhenThinkingOff(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	cfg.ModelList[0].ThinkingLevel = "off"
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		eventPlan: []configuredStreamingEventCall{{
			chunks: []providers.StreamChunk{
				{ReasoningContent: "thinking"},
				{Content: "answer"},
			},
			response: &providers.LLMResponse{
				Content:          "answer",
				ReasoningContent: "thinking",
			},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")
	if got != "answer" {
		t.Fatalf("response = %q, want answer", got)
	}
	if len(streamer.reasoningUpdates) != 0 {
		t.Fatalf("reasoning updates = %v, want none when thinking is off", streamer.reasoningUpdates)
	}
	if len(streamer.reasoningFinalized) != 0 {
		t.Fatalf("reasoning finalized = %v, want none when thinking is off", streamer.reasoningFinalized)
	}
	if len(streamer.updates) != 1 || streamer.updates[0] != "answer" {
		t.Fatalf("content updates = %v, want [answer]", streamer.updates)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("expected no reasoning outbound when thinking is off, got %+v", outbound)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestConfiguredStreamingFinalFlushFailureAfterVisibleOutputReturnsErrorWithoutFallbackOrCancel(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &failingFinalizeStreamer{err: errors.New("final failed")}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"partial stream"},
			response: &providers.LLMResponse{Content: "stream response"},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	_, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected final flush failure after visible output to return an error")
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected fallback outbound after visible final flush failure: %#v", outbound)
	default:
	}
	// Finalize consumed the publisher attempting the seal, so the turn-end
	// cleanup has nothing left to cancel.
	if streamer.canceled != 0 {
		t.Fatalf("streamer canceled = %d, want 0 for already-visible final flush failure", streamer.canceled)
	}
}

func TestConfiguredStreamingFinalFlushFailureBeforeVisibleOutputPublishesFallback(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &failingFinalizeStreamer{err: errors.New("final failed")}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			response: &providers.LLMResponse{Content: "stream response"},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "stream response" {
		t.Fatalf("response = %q, want stream response", got)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		if outbound.Content != "stream response" {
			t.Fatalf("fallback outbound content = %q, want stream response", outbound.Content)
		}
		if got := outbound.Context.Raw["model_name"]; got != "test-model" {
			t.Fatalf("fallback outbound model_name = %q, want %q", got, "test-model")
		}
	case <-time.After(time.Second):
		t.Fatal("expected fallback outbound after invisible final stream flush failure")
	}
	if streamer.canceled != 1 {
		t.Fatalf("streamer canceled = %d, want 1", streamer.canceled)
	}
}

func TestConfiguredStreamingFinalFlushFailureBeforeVisibleOutputKeepsNormalOutbound(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &failingFinalizeStreamer{err: errors.New("final failed")}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			response: &providers.LLMResponse{Content: "stream response"},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	opts := configuredStreamingProcessOptions("pico")
	opts.SendResponse = true

	got, err := al.runAgentLoop(context.Background(), al.GetRegistry().GetDefaultAgent(), opts)
	if err != nil {
		t.Fatalf("runAgentLoop() error = %v", err)
	}
	if got != "stream response" {
		t.Fatalf("response = %q, want stream response", got)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		if outbound.Content != "stream response" {
			t.Fatalf("normal outbound content = %q, want stream response", outbound.Content)
		}
	case <-time.After(time.Second):
		t.Fatal("expected normal outbound after invisible final stream flush failure")
	}
	if streamer.canceled != 1 {
		t.Fatalf("streamer canceled = %d, want 1", streamer.canceled)
	}
}

func TestConfiguredStreamingUpdateFailureThenStreamErrorFallsBackToChat(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	msgBus := bus.NewMessageBus()
	streamer := &failingUpdateStreamer{err: errors.New("draft failed")}
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks: []string{"not visible"},
			err:    errors.New("stream failed after invisible update"),
		}},
		chatResponse: &providers.LLMResponse{Content: "chat fallback after invisible update"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "chat fallback after invisible update" {
		t.Fatalf("response = %q, want chat fallback", got)
	}
	if provider.streamCalls != 1 || provider.chatCalls != 1 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:1", provider.streamCalls, provider.chatCalls)
	}
	if streamer.canceled != 0 {
		t.Fatalf("streamer canceled = %d, want 0 (card must stay alive for the chain answer)", streamer.canceled)
	}
	if len(streamer.finalized) != 1 || streamer.finalized[0] != "chat fallback after invisible update" {
		t.Fatalf("streamer finalized = %v, want [chat fallback after invisible update]", streamer.finalized)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected plain-text outbound (card carries the answer): %q", outbound.Content)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestConfiguredStreamingUpdateFailureThenStreamSuccessFallsBackToChat(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	msgBus := bus.NewMessageBus()
	streamer := &failingUpdateStreamer{err: errors.New("draft failed")}
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"not visible"},
			response: &providers.LLMResponse{Content: "stream response"},
		}},
		chatResponse: &providers.LLMResponse{Content: "chat fallback after invisible update"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "chat fallback after invisible update" {
		t.Fatalf("response = %q, want chat fallback", got)
	}
	if provider.streamCalls != 1 || provider.chatCalls != 1 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:1", provider.streamCalls, provider.chatCalls)
	}
	if len(streamer.finalized) != 1 || streamer.finalized[0] != "chat fallback after invisible update" {
		t.Fatalf("streamer finalized = %v, want [chat fallback after invisible update]", streamer.finalized)
	}
	if streamer.canceled != 0 {
		t.Fatalf("streamer canceled = %d, want 0 (card must stay alive)", streamer.canceled)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected plain-text outbound (card carries the answer): %q", outbound.Content)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestConfiguredStreamingLaterUpdateFailureThenStreamSuccessReturnsVisibleError(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	msgBus := bus.NewMessageBus()
	streamer := &failNthUpdateStreamer{failOn: 2, err: errors.New("draft failed")}
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"visible chunk", "failed later chunk"},
			response: &providers.LLMResponse{Content: "stream response"},
		}},
		chatResponse: &providers.LLMResponse{Content: "chat fallback after later update failure"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	_, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected post-visible update failure to return an error")
	}
	if provider.streamCalls != 1 || provider.chatCalls != 0 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:0", provider.streamCalls, provider.chatCalls)
	}
	// The turn ends in error with the publisher retained, so the turn-end
	// cleanup seals the live card (one cancel) instead of stranding it.
	if streamer.canceled != 1 {
		t.Fatalf("streamer canceled = %d, want 1 (turn-end seal)", streamer.canceled)
	}
	if len(streamer.finalized) != 0 {
		t.Fatalf("stream finalized = %v, want none", streamer.finalized)
	}
	select {
	case outbound := <-msgBus.OutboundChan():
		t.Fatalf("unexpected fallback outbound after post-visible update failure: %#v", outbound)
	default:
	}
}

func TestConfiguredStreamingBeforeLLMModelRewriteReevaluatesModelStreaming(t *testing.T) {
	tests := []struct {
		name                   string
		initialModelStreaming  bool
		rewriteModel           string
		rewriteModelStreaming  bool
		fallbacks              []string
		wantStreamCalls        int
		wantChatCalls          int
		wantFinalizedResponses int
	}{
		{
			name:                  "rewrite to disabled model uses chat",
			initialModelStreaming: true,
			rewriteModel:          "hook-disabled-model",
			wantChatCalls:         1,
		},
		{
			name:                   "rewrite to enabled model streams",
			rewriteModel:           "hook-enabled-model",
			rewriteModelStreaming:  true,
			fallbacks:              []string{"fallback-model"},
			wantStreamCalls:        1,
			wantFinalizedResponses: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newConfiguredStreamingTestConfig(t, true, tt.initialModelStreaming, tt.fallbacks)
			cfg.ModelList = append(cfg.ModelList, &config.ModelConfig{
				ModelName: tt.rewriteModel,
				Provider:  "openai",
				Model:     "openai/" + tt.rewriteModel,
				Streaming: config.ModelStreamingConfig{Enabled: boolPtr(tt.rewriteModelStreaming)},
			})
			streamer := &recordingStreamer{}
			msgBus := bus.NewMessageBus()
			msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
			provider := &configuredStreamingProvider{
				streamPlan: []configuredStreamingCall{{
					chunks:   []string{"streamed after hook model rewrite"},
					response: &providers.LLMResponse{Content: "stream response"},
				}},
			}
			al := NewAgentLoop(cfg, msgBus, provider)
			if err := al.MountHook(NamedHook("rewrite-model", configuredStreamingBeforeModelHook{
				model: tt.rewriteModel,
			})); err != nil {
				t.Fatalf("MountHook() error = %v", err)
			}

			got := runConfiguredStreamingTurn(t, al, "pico")

			if provider.streamCalls != tt.wantStreamCalls {
				t.Fatalf("ChatStream calls = %d, want %d", provider.streamCalls, tt.wantStreamCalls)
			}
			if provider.chatCalls != tt.wantChatCalls {
				t.Fatalf("Chat calls = %d, want %d", provider.chatCalls, tt.wantChatCalls)
			}
			if len(streamer.finalized) != tt.wantFinalizedResponses {
				t.Fatalf("stream finalized = %v, want %d responses", streamer.finalized, tt.wantFinalizedResponses)
			}
			if tt.wantChatCalls == 1 && got != "chat response" {
				t.Fatalf("response = %q, want chat response", got)
			}
			if tt.wantStreamCalls == 1 && got != "stream response" {
				t.Fatalf("response = %q, want stream response", got)
			}
			wantResolvedModel := "openai/" + tt.rewriteModel
			if tt.wantStreamCalls == 1 &&
				(len(provider.streamModels) != 1 || provider.streamModels[0] != wantResolvedModel) {
				t.Fatalf("stream models = %v, want [%s]", provider.streamModels, wantResolvedModel)
			}
			if tt.wantChatCalls == 1 && (len(provider.chatModels) != 1 || provider.chatModels[0] != wantResolvedModel) {
				t.Fatalf("chat models = %v, want [%s]", provider.chatModels, wantResolvedModel)
			}
		})
	}
}

func TestConfiguredStreamingPostChunkFailureDoesNotFallBackToChat(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks: []string{"partial"},
			err:    errors.New("stream failed after chunk"),
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	_, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected post-chunk stream failure to return an error")
	}
	if provider.streamCalls != 1 || provider.chatCalls != 0 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:0", provider.streamCalls, provider.chatCalls)
	}
	if len(streamer.updates) != 1 || streamer.updates[0] != "partial" {
		t.Fatalf("stream updates = %v, want [partial]", streamer.updates)
	}
	// The turn ends in error, so the turn-end cleanup seals the live card
	// (one cancel) instead of stranding it in streaming mode.
	if streamer.canceled != 1 {
		t.Fatalf("streamer canceled = %d, want 1 (turn-end seal) for already-visible stream failure", streamer.canceled)
	}
}

func TestConfiguredStreamingPostChunkEOFDoesNotRetryOrCancelVisibleOutput(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks: []string{"partial"},
			err:    io.EOF,
		}},
		chatResponse: &providers.LLMResponse{Content: "chat retry"},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	_, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions("pico"),
	)
	if err == nil {
		t.Fatal("expected post-chunk EOF to return an error")
	}
	if provider.streamCalls != 1 || provider.chatCalls != 0 {
		t.Fatalf("calls = stream:%d chat:%d, want stream:1 chat:0", provider.streamCalls, provider.chatCalls)
	}
	if len(streamer.updates) != 1 || streamer.updates[0] != "partial" {
		t.Fatalf("stream updates = %v, want [partial]", streamer.updates)
	}
	// The turn ends in error, so the turn-end cleanup seals the live card
	// (one cancel) instead of stranding it in streaming mode.
	if streamer.canceled != 1 {
		t.Fatalf("streamer canceled = %d, want 1 (turn-end seal) for already-visible stream EOF", streamer.canceled)
	}
}

func TestConfiguredStreamingFinalizesAfterAfterLLMHookMutation(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"partial"},
			response: &providers.LLMResponse{Content: "original streamed response"},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	if err := al.MountHook(NamedHook("rewrite-stream-response", configuredStreamingAfterHook{
		content: "hooked final response",
	})); err != nil {
		t.Fatalf("MountHook() error = %v", err)
	}

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "hooked final response" {
		t.Fatalf("response = %q, want hook-modified response", got)
	}
	if len(streamer.finalized) != 1 || streamer.finalized[0] != "hooked final response" {
		t.Fatalf("stream finalized = %v, want [hooked final response]", streamer.finalized)
	}
}

func TestConfiguredStreamingAfterLLMAbortCancelsPublishedStream(t *testing.T) {
	tests := []struct {
		name   string
		action HookAction
	}{
		{name: "abort turn", action: HookActionAbortTurn},
		{name: "hard abort", action: HookActionHardAbort},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
			streamer := &recordingStreamer{}
			msgBus := bus.NewMessageBus()
			msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
			provider := &configuredStreamingProvider{
				streamPlan: []configuredStreamingCall{{
					chunks:   []string{"partial before abort"},
					response: &providers.LLMResponse{Content: "should not be visible"},
				}},
			}
			al := NewAgentLoop(cfg, msgBus, provider)
			if err := al.MountHook(NamedHook("abort-stream-response", configuredStreamingAfterHook{
				action: tt.action,
			})); err != nil {
				t.Fatalf("MountHook() error = %v", err)
			}

			_, _ = al.runAgentLoop(
				context.Background(),
				al.GetRegistry().GetDefaultAgent(),
				configuredStreamingProcessOptions("pico"),
			)

			if streamer.canceled != 1 {
				t.Fatalf("streamer canceled = %d, want 1", streamer.canceled)
			}
			if len(streamer.finalized) != 0 {
				t.Fatalf("stream finalized = %v, want none", streamer.finalized)
			}
		})
	}
}

func TestConfiguredStreamingFinalizesWithDefaultResponseWhenContentEmpty(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{{
			chunks:   []string{"partial response"},
			response: &providers.LLMResponse{},
		}},
	}
	al := NewAgentLoop(cfg, msgBus, provider)

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != defaultResponse {
		t.Fatalf("response = %q, want default response", got)
	}
	if len(streamer.finalized) != 1 || streamer.finalized[0] != defaultResponse {
		t.Fatalf("stream finalized = %v, want [%q]", streamer.finalized, defaultResponse)
	}
}

func TestConfiguredStreamingToolCallsUseCompleteStreamResponse(t *testing.T) {
	cfg := newConfiguredStreamingTestConfig(t, true, true, nil)
	streamer := &recordingStreamer{}
	msgBus := bus.NewMessageBus()
	msgBus.SetStreamDelegate(configuredStreamingDelegate{streamer: streamer})
	provider := &configuredStreamingProvider{
		streamPlan: []configuredStreamingCall{
			{
				chunks: []string{"partial tool-call response"},
				response: &providers.LLMResponse{
					Content: "need a tool",
					ToolCalls: []providers.ToolCall{{
						ID:        "call-1",
						Type:      "function",
						Name:      "tool_limit_test_tool",
						Arguments: map[string]any{"value": "x"},
					}},
				},
			},
			{
				response: &providers.LLMResponse{Content: "tool call handled"},
			},
		},
	}
	al := NewAgentLoop(cfg, msgBus, provider)
	agent := al.GetRegistry().GetDefaultAgent()
	agent.Tools.Register(&toolLimitTestTool{})

	got := runConfiguredStreamingTurn(t, al, "pico")

	if got != "tool call handled" {
		t.Fatalf("response = %q, want tool call handled", got)
	}
	if provider.streamCalls != 2 {
		t.Fatalf("ChatStream calls = %d, want 2", provider.streamCalls)
	}
	if provider.chatCalls != 0 {
		t.Fatalf("Chat calls = %d, want 0", provider.chatCalls)
	}
	if streamer.canceled != 0 {
		t.Fatalf("streamer canceled = %d, want 0: the card stays alive across tool iterations", streamer.canceled)
	}
	if len(streamer.finalized) != 1 || streamer.finalized[0] != "tool call handled" {
		t.Fatalf("stream finalized = %v, want [tool call handled]", streamer.finalized)
	}
}

func newConfiguredStreamingTestConfig(
	t *testing.T,
	channelStreaming bool,
	modelStreaming bool,
	fallbacks []string,
	modelStreamingOmit ...bool,
) *config.Config {
	t.Helper()
	tmpDir, err := os.MkdirTemp("", "configured-streaming-agent-test-*")
	if err != nil {
		t.Fatalf("MkdirTemp() error = %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(tmpDir) })
	omitStreaming := len(modelStreamingOmit) > 0 && modelStreamingOmit[0]

	cfg := &config.Config{
		Agents: config.AgentsConfig{
			Defaults: config.AgentDefaults{
				Workspace:         tmpDir,
				ModelName:         "test-model",
				ModelFallbacks:    append([]string(nil), fallbacks...),
				MaxTokens:         4096,
				MaxToolIterations: 3,
			},
		},
		Channels: config.ChannelsConfig{
			"pico":  newConfiguredStreamingPicoChannel(t, channelStreaming),
			"wecom": newConfiguredStreamingWeComChannel(t, channelStreaming),
		},
		ModelList: []*config.ModelConfig{{
			ModelName: "test-model",
			Provider:  "openai",
			Model:     "openai/test-model",
			Streaming: newModelStreamingSetting(modelStreaming, omitStreaming),
		}},
	}
	if len(fallbacks) > 0 {
		cfg.ModelList = append(cfg.ModelList, &config.ModelConfig{
			ModelName: "fallback-model",
			Provider:  "openai",
			Model:     "openai/fallback-model",
			Streaming: newModelStreamingSetting(true, false),
		})
	}
	if err := config.InitChannelList(cfg.Channels); err != nil {
		t.Fatalf("InitChannelList() error = %v", err)
	}
	return cfg
}

// newModelStreamingSetting builds the model-side streaming switch: omitted
// leaves the zero value (nil *bool, fork default-on), otherwise explicit.
func newModelStreamingSetting(enabled, omit bool) config.ModelStreamingConfig {
	if omit {
		return config.ModelStreamingConfig{}
	}
	return config.ModelStreamingConfig{Enabled: boolPtr(enabled)}
}

func newConfiguredStreamingWeComChannel(t *testing.T, enabled bool) *config.Channel {
	t.Helper()
	settings := config.WeComSettings{
		BotID: "bot-1",
		Streaming: config.StreamingConfig{
			Enabled:         enabled,
			ThrottleSeconds: 1,
			MinGrowthChars:  40,
		},
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("Marshal settings error = %v", err)
	}
	return &config.Channel{
		Type:     config.ChannelWeCom,
		Enabled:  true,
		Settings: config.RawNode(raw),
	}
}

func newConfiguredStreamingPicoChannel(t *testing.T, enabled bool) *config.Channel {
	t.Helper()
	settings := config.PicoSettings{
		Streaming: config.StreamingConfig{
			Enabled:         enabled,
			ThrottleSeconds: 1,
			MinGrowthChars:  40,
		},
	}
	settings.SetToken("test-token")
	raw, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("Marshal settings error = %v", err)
	}
	return &config.Channel{
		Type:     config.ChannelPico,
		Enabled:  true,
		Settings: config.RawNode(raw),
	}
}

func configuredStreamingProcessOptions(channel string) processOptions {
	return processOptions{
		SessionKey:              "agent:main:" + channel + ":session-1",
		Channel:                 channel,
		ChatID:                  "session-1",
		UserMessage:             "hello",
		DefaultResponse:         defaultResponse,
		EnableSummary:           false,
		SendResponse:            false,
		AllowInterimPicoPublish: true,
		NoHistory:               true,
	}
}

func runConfiguredStreamingTurn(t *testing.T, al *AgentLoop, channel string) string {
	t.Helper()
	got, err := al.runAgentLoop(
		context.Background(),
		al.GetRegistry().GetDefaultAgent(),
		configuredStreamingProcessOptions(channel),
	)
	if err != nil {
		t.Fatalf("runAgentLoop() error = %v", err)
	}
	return got
}

// scriptedUpdateStreamer fails Update calls according to the script: errs[i]
// is returned by call i (nil = success); calls past the script succeed.
type scriptedUpdateStreamer struct {
	recordingStreamer
	errs  []error
	calls int
}

func (s *scriptedUpdateStreamer) Update(ctx context.Context, content string) error {
	s.updates = append(s.updates, content)
	i := s.calls
	s.calls++
	if i < len(s.errs) {
		return s.errs[i]
	}
	return nil
}

// toolStepUpdatingStreamer records panel writes so the breaker's effect on the
// heartbeat path can be asserted.
type toolStepUpdatingStreamer struct {
	recordingStreamer
	steps int
}

func (s *toolStepUpdatingStreamer) AppendToolStep(context.Context, bus.ToolStep) error {
	s.steps++
	return nil
}

type failingReasoningStreamer struct {
	recordingStreamer
	err error
}

func (s *failingReasoningStreamer) UpdateReasoning(ctx context.Context, content string) error {
	s.reasoningUpdates = append(s.reasoningUpdates, content)
	return s.err
}

// A surface that is dead before any content became visible must stop retrying
// AND keep the error: the caller uses it to fall back to the non-streaming
// chain (pipeline_streaming.go runConfiguredStreaming).
func TestStreamingPublisherBreakerTripsBeforeVisibleOutput(t *testing.T) {
	streamer := &failingUpdateStreamer{err: errors.New("no active connections")}
	pub := &streamingChunkPublisher{streamer: streamer, channel: "pico", chatID: "chat-1"}

	for i := 0; i < 8; i++ {
		pub.Update(context.Background(), "chunk")
	}

	if got := len(streamer.updates); got != streamingPublisherFailureLimit {
		t.Fatalf("streamer saw %d update attempts, want %d", got, streamingPublisherFailureLimit)
	}
	if !pub.contentUpdatesDisabled() {
		t.Fatal("answer lane breaker did not trip")
	}
	if pub.Err() == nil {
		t.Fatal("pre-visible failures must keep the fallback error")
	}
}

func TestStreamingPublisherBreakerSuccessResetsStreak(t *testing.T) {
	streamer := &scriptedUpdateStreamer{errs: []error{
		errors.New("transient 1"),
		errors.New("transient 2"),
		nil,
		errors.New("transient 3"),
	}}
	pub := &streamingChunkPublisher{streamer: streamer, channel: "feishu", chatID: "chat-2"}

	for i := 0; i < 4; i++ {
		pub.Update(context.Background(), "chunk")
	}

	if got := len(streamer.updates); got != 4 {
		t.Fatalf("streamer saw %d updates, want 4", got)
	}
	if pub.contentUpdatesDisabled() {
		t.Fatal("breaker tripped despite a success resetting the streak")
	}
	if !pub.Published() {
		t.Fatal("publisher should be marked published after a successful update")
	}
}

// The breaker suppresses retries only: a post-visible write failure still
// surfaces to the caller exactly as before (the turn fails and seals the card).
func TestStreamingPublisherBreakerStillSurfacesPostVisibleError(t *testing.T) {
	streamer := &scriptedUpdateStreamer{errs: []error{
		nil,
		errors.New("surface died"),
		errors.New("surface died"),
		errors.New("surface died"),
		errors.New("surface died"),
	}}
	pub := &streamingChunkPublisher{streamer: streamer, channel: "feishu", chatID: "chat-3"}

	for i := 0; i < 5; i++ {
		pub.Update(context.Background(), "chunk")
	}

	if got, want := len(streamer.updates), 1+streamingPublisherFailureLimit; got != want {
		t.Fatalf("streamer saw %d update attempts, want %d", got, want)
	}
	if !pub.contentUpdatesDisabled() {
		t.Fatal("answer lane breaker did not trip")
	}
	if pub.Err() == nil {
		t.Fatal("post-visible failures must keep surfacing to the caller")
	}
}

// The reasoning lane and the answer lane are independent surfaces: three bad
// reasoning deltas must not silence answer streaming.
func TestStreamingPublisherReasoningBreakerKeepsAnswerLane(t *testing.T) {
	streamer := &failingReasoningStreamer{err: errors.New("no active connections")}
	pub := &streamingChunkPublisher{streamer: streamer, channel: "pico", chatID: "chat-4"}

	for i := 0; i < streamingPublisherFailureLimit+2; i++ {
		pub.UpdateReasoning(context.Background(), "thinking")
	}
	if got := len(streamer.reasoningUpdates); got != streamingPublisherFailureLimit {
		t.Fatalf("reasoning attempts = %d, want %d", got, streamingPublisherFailureLimit)
	}
	if !pub.reasoningBreaker.disabled {
		t.Fatal("reasoning lane breaker did not trip")
	}

	pub.Update(context.Background(), "answer")
	if got := len(streamer.updates); got != 1 {
		t.Fatalf("answer lane attempts after reasoning trip = %d, want 1", got)
	}
	if pub.contentUpdatesDisabled() {
		t.Fatal("reasoning failures must not disable the answer lane")
	}
}

// Heartbeat panel writes ride the answer lane: once it is disabled they must
// not touch the surface either.
func TestStreamingPublisherBreakerStopsToolSteps(t *testing.T) {
	streamer := &toolStepUpdatingStreamer{}
	pub := &streamingChunkPublisher{streamer: streamer, channel: "feishu", chatID: "chat-5"}

	pub.AppendToolStep(context.Background(), bus.ToolStep{Tool: "exec"})
	if streamer.steps != 1 {
		t.Fatalf("tool steps before trip = %d, want 1", streamer.steps)
	}

	pub.publishMu.Lock()
	pub.contentBreaker.disabled = true
	pub.publishMu.Unlock()

	pub.AppendToolStep(context.Background(), bus.ToolStep{Tool: "exec"})
	if streamer.steps != 1 {
		t.Fatalf("tool steps after trip = %d, want 1", streamer.steps)
	}
}

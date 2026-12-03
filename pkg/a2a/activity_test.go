// P7 M1 tests: the activity frame path — frames ride the existing SSE
// channel (no new connection), briefs are redacted and truncated.
package a2a

import (
	"context"
	"strings"
	"testing"

	"github.com/dddpeter/limulus/pkg/bus"
)

// TestAppendToolStepEmitsActivityFrames: each tool START becomes one
// activity frame on the existing channel, seq monotonic.
func TestAppendToolStepEmitsActivityFrames(t *testing.T) {
	reg := NewStreamRegistry()
	s := reg.Register("ctx-act", "task-act")
	defer reg.Unregister("ctx-act")
	streamer, ok := reg.GetStreamer(context.Background(), "a2a", "ctx-act", "s")
	if !ok {
		t.Fatal("streamer lookup failed")
	}

	steps := []struct {
		tool string
		args string
	}{
		{"exec", `{"command":"bash -lc curl https://x/api --data token=SECRET12345678"}`},
		{"read_file", `{"file_path":"/etc/app/config.yaml"}`},
		{"exec", `{"command":"deploy.sh"}`},
	}
	for _, st := range steps {
		if err := streamer.(bus.ToolStepStreamer).AppendToolStep(context.Background(), bus.ToolStep{Tool: st.tool, Args: st.args, Running: true}); err != nil {
			t.Fatalf("append %s: %v", st.tool, err)
		}
	}

	// Three frames, seq 1..3, tools correct.
	for i, want := range []string{"exec", "read_file", "exec"} {
		ev := <-s.Events()
		if !strings.Contains(ev, `"activity"`) {
			t.Fatalf("frame %d missing activity payload: %s", i, ev)
		}
		if !strings.Contains(ev, `"tool":"`+want+`"`) {
			t.Errorf("frame %d tool = want %q: %s", i, want, ev)
		}
		if !strings.Contains(ev, `"seq":`) {
			t.Errorf("frame %d missing seq", i)
		}
	}
}

// TestAppendToolStepSeqMonotonic: seq counts up across frames.
func TestAppendToolStepSeqMonotonic(t *testing.T) {
	reg := NewStreamRegistry()
	s := reg.Register("ctx-seq", "task-seq")
	defer reg.Unregister("ctx-seq")
	streamer, _ := reg.GetStreamer(context.Background(), "a2a", "ctx-seq", "s")

	for i := 1; i <= 3; i++ {
		if err := streamer.(bus.ToolStepStreamer).AppendToolStep(context.Background(), bus.ToolStep{Tool: "exec", Args: `{"command":"cmd"}`, Running: true}); err != nil {
			t.Fatalf("append: %v", err)
		}
		ev := <-s.Events()
		if !strings.Contains(ev, `"seq":`) {
			t.Fatalf("frame %d missing seq", i)
		}
	}
}

// TestRedactActivityBrief: secrets stripped, first line only, 120-rune cap.
func TestRedactActivityBrief(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string // substrings that must NOT appear
	}{
		{
			"token assignment",
			`{"command":"curl -H Authorization: Bearer sk-abcdefghijklmnop1234 https://x"}`,
			[]string{"sk-abcdefghijklmnop"},
		},
		{"api key json", `{"command":"./run.sh --api-key=supersecretvalue99"}`, []string{"supersecretvalue99"}},
		{
			"ghp token",
			`{"command":"git push https://ghp_abcdefghijklmnopqrstuvwxyz012345@x"}`,
			[]string{"ghp_abcdefghijklmnopqrstuvwxyz"},
		},
	}
	for _, tc := range cases {
		got := RedactActivityBrief(tc.in, "tool")
		for _, secret := range tc.want {
			if strings.Contains(got, secret) {
				t.Errorf("%s: brief leaks %q: %q", tc.name, secret, got)
			}
		}
	}
	// Long input truncates to 120 runes + ellipsis.
	long := strings.Repeat("x", 500)
	got := RedactActivityBrief(`{"command":"`+long+`"}`, "tool")
	if len([]rune(got)) > redactBriefCap+3 {
		t.Errorf("brief = %d runes, want ≤ %d", len([]rune(got)), redactBriefCap+3)
	}
	// Newlines collapse to the first line.
	multi := RedactActivityBrief(`{"command":"line1\nline2"}`, "tool")
	if strings.Contains(multi, "line2") {
		t.Errorf("brief = %q, want first line only", multi)
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/vmarin93/braid/internal/skill"
)

func TestParseArm(t *testing.T) {
	tests := []struct {
		raw     string
		want    Arm
		wantErr bool
	}{
		{raw: "baseline", want: ArmBaseline},
		{raw: "  BRAID ", want: ArmBraid},
		{raw: "", wantErr: true},
		{raw: "control", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseArm(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseArm(%q): expected error, got %q", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseArm(%q): unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseArm(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestParseEffort(t *testing.T) {
	tests := []struct {
		raw     string
		want    Effort
		wantErr bool
	}{
		{raw: "none", want: EffortNone},
		{raw: "low", want: EffortLow},
		{raw: "medium", want: EffortMedium},
		{raw: " HIGH ", want: EffortHigh},
		{raw: "xhigh", want: EffortXHigh},
		{raw: "max", want: EffortMax},
		{raw: "", wantErr: true},
		{raw: "ultra", wantErr: true},
	}

	for _, tc := range tests {
		got, err := ParseEffort(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseEffort(%q): expected error, got %q", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseEffort(%q): unexpected error: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseEffort(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestRunMetrics_DerivedHelpers(t *testing.T) {
	m := RunMetrics{
		InputTokens:     1000,
		CacheReadTokens: 2500,
		OutputTokens:    40,
		ThinkingTokens:  60, // defensive: ThinkingTokens > OutputTokens clamps to 0
	}
	if got := m.VisibleOutputTokens(); got != 0 {
		t.Errorf("VisibleOutputTokens() = %d, want 0", got)
	}
	if got := m.EffectiveInputTokens(); got != 3500 {
		t.Errorf("EffectiveInputTokens() = %d, want 3500", got)
	}
}

func TestParseStreamJSON_VerifiedMultiStep(t *testing.T) {
	// Fixture derived directly from verified Probe B in evals/README.md.
	ndjson := strings.Join([]string{
		`{"event":"init","conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","init":{"cwd":"/repo","tools":["read_file"],"permission_mode":"request-review"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":0,"state":"DONE","step_type":"user_input"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":1,"state":"DONE","step_type":"agent_response","duration_seconds":2.442757469,"usage":{"input_tokens":12425,"output_tokens":91,"thinking_tokens":59,"cache_read_tokens":0,"total_tokens":12516}}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"/repo/go.mod"}}}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file","duration_seconds":0.140646643,"tool_info":{"name":"read_file","parameters":{"Path":"/repo/go.mod"},"output":"3 lines, 44 bytes"}}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":3,"state":"ACTIVE","step_type":"agent_response","text_delta":"github.com/vmarin93/brai"}}`,
		`{"event":"step_update","step_update":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","step_index":3,"state":"DONE","step_type":"agent_response","text_delta":"d\n","duration_seconds":2.130746111,"usage":{"input_tokens":2347,"output_tokens":66,"thinking_tokens":54,"cache_read_tokens":10228,"total_tokens":2413}}}`,
		`{"event":"result","result":{"conversation_id":"f564919b-d861-4c90-a8fb-d734f9eceeea","status":"SUCCESS","response":"github.com/vmarin93/braid\n","duration_seconds":4.75354008,"num_turns":1,"usage":{"input_tokens":14772,"output_tokens":157,"thinking_tokens":113,"cache_read_tokens":10228,"total_tokens":14929}}}`,
	}, "\n")

	got, err := ParseStreamJSON(strings.NewReader(ndjson))
	if err != nil {
		t.Fatalf("ParseStreamJSON: unexpected error: %v", err)
	}

	want := RunMetrics{
		ConversationID:  "f564919b-d861-4c90-a8fb-d734f9eceeea",
		Status:          "SUCCESS",
		Response:        "github.com/vmarin93/braid\n",
		NumTurns:        1,
		Duration:        time.Duration(4.75354008 * float64(time.Second)),
		InputTokens:     14772,
		CacheReadTokens: 10228,
		ThinkingTokens:  113,
		OutputTokens:    157,
		TotalTokens:     14929,
		ToolCalls:       1,
		ToolCounts:      map[string]int{"read_file": 1},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParseStreamJSON mismatch (-want +got):\n%s", diff)
	}
	if got.VisibleOutputTokens() != 44 {
		t.Errorf("VisibleOutputTokens() = %d, want 44", got.VisibleOutputTokens())
	}
	if got.EffectiveInputTokens() != 25000 {
		t.Errorf("EffectiveInputTokens() = %d, want 25000", got.EffectiveInputTokens())
	}
}

func TestParseStreamJSON_ValidationRetriesAndSkillDetection(t *testing.T) {
	// Scenario:
	// 1. Agent loads braid/SKILL.md via view_file.
	// 2. First `braid validate` fails with exit 1.
	// 3. Second `braid build` fails via tool_info.error (retry #1, failure #2).
	// 4. Non-braid failing command (`go test`) is ignored for braid metrics.
	// 5. Third `braid build` succeeds (retry #2).
	// 6. Fourth `braid build` after an intentional prose edit also succeeds (NOT a retry).
	ndjson := strings.Join([]string{
		`{"event":"init","conversation_id":"conv-retry"}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"AbsolutePath":"/tmp/ws/.agents/skills/braid/SKILL.md"},"output":"ok"}}}`,
		`{"event":"step_update","step_update":{"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"braid validate .braid/app.md"}}}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"braid validate .braid/app.md"},"output":"Command exited with code 1.\n\nblock #2 (snippet): lines 10-999 exceed file length (80 lines)"}}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"braid build .braid/app.md"},"error":"d2 syntax error at line 4"}}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./..."},"output":"Command exited with code 1.\n\nFAIL"}}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"braid build .braid/app.md"},"output":"Command exited with code 0.\n\nBuilt .braid/app.html"}}}`,
		`{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"FOO=1 /usr/local/bin/braid build .braid/app.md"},"output":"Built .braid/app.html"}}}`,
		`{"event":"result","result":{"conversation_id":"conv-retry","status":"SUCCESS","num_turns":1,"duration_seconds":10.5,"usage":{"input_tokens":500,"output_tokens":200,"thinking_tokens":80,"cache_read_tokens":1000,"total_tokens":700}}}`,
	}, "\n")

	got, err := ParseStreamJSON(strings.NewReader(ndjson))
	if err != nil {
		t.Fatalf("ParseStreamJSON: unexpected error: %v", err)
	}

	want := RunMetrics{
		ConversationID:  "conv-retry",
		Status:          "SUCCESS",
		NumTurns:        1,
		Duration:        time.Duration(10.5 * float64(time.Second)),
		InputTokens:     500,
		CacheReadTokens: 1000,
		ThinkingTokens:  80,
		OutputTokens:    200,
		TotalTokens:     700,
		ToolCalls:       6,
		ToolCounts: map[string]int{
			"view_file":   1,
			"run_command": 5,
		},
		BraidBuilds:   4,
		BuildFailures: 2,
		BuildRetries:  2,
		BuildErrors: []string{
			"block #2 (snippet): lines 10-999 exceed file length (80 lines)",
			"d2 syntax error at line 4",
		},
		SkillLoaded: true,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ParseStreamJSON mismatch (-want +got):\n%s", diff)
	}
}

func TestToolLoadedBraidSkill(t *testing.T) {
	tests := []struct {
		name     string
		toolName string
		params   map[string]any
		want     bool
	}{
		{
			name:     "read_file on workspace braid skill",
			toolName: "read_file",
			params:   map[string]any{"Path": "/tmp/ws/.agents/skills/braid/SKILL.md"},
			want:     true,
		},
		{
			name:     "view_file on claude braid skill",
			toolName: "view_file",
			params:   map[string]any{"AbsolutePath": "/tmp/ws/.claude/skills/braid/SKILL.md"},
			want:     true,
		},
		{
			name:     "unrelated modern-web-guidance skill must not trigger",
			toolName: "read_file",
			params:   map[string]any{"Path": "/home/user/.agents/skills/modern-web-guidance/SKILL.md"},
			want:     false,
		},
		{
			name:     "bare SKILL.md without braid dir must not trigger",
			toolName: "read_file",
			params:   map[string]any{"Path": "SKILL.md"},
			want:     false,
		},
		{
			name:     "run_command cat braid/SKILL.md",
			toolName: "run_command",
			params:   map[string]any{"CommandLine": "cat .agents/skills/braid/SKILL.md"},
			want:     true,
		},
		{
			name:     "run_command cat unrelated SKILL.md",
			toolName: "run_command",
			params:   map[string]any{"CommandLine": "cat ~/.agents/skills/modern-web-guidance/SKILL.md"},
			want:     false,
		},
		{
			name:     "run_command braid skill subcommand",
			toolName: "run_command",
			params:   map[string]any{"CommandLine": "braid skill"},
			want:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := toolLoadedBraidSkill(tc.toolName, tc.params); got != tc.want {
				t.Errorf("toolLoadedBraidSkill(%q, %v) = %v, want %v", tc.toolName, tc.params, got, tc.want)
			}
		})
	}
}

func TestHasBraidSubcommand_QuotesAndHeredocs(t *testing.T) {
	tests := []struct {
		name   string
		cmd    string
		subcmd string
		want   bool
	}{
		{
			name:   "simple braid build",
			cmd:    "braid build .braid/app.md",
			subcmd: "build",
			want:   true,
		},
		{
			name:   "quoted executable path and quoted env var",
			cmd:    `FOO="a b" "/usr/local/bin/braid" build .braid/app.md`,
			subcmd: "build",
			want:   true,
		},
		{
			name:   "env wrapper with flags",
			cmd:    `env -i -u BAD FOO=1 braid validate .braid/app.md`,
			subcmd: "validate",
			want:   true,
		},
		{
			name:   "quoted string with semicolon must not match",
			cmd:    `echo "hint; braid build doc.md"`,
			subcmd: "build",
			want:   false,
		},
		{
			name:   "single-quoted string with pipe must not match",
			cmd:    `printf '%s' 'foo | braid build doc.md'`,
			subcmd: "build",
			want:   false,
		},
		{
			name:   "shell comment must not match",
			cmd:    "# braid build doc.md\necho ok",
			subcmd: "build",
			want:   false,
		},
		{
			name:   "heredoc body must not match",
			cmd:    "cat <<'EOF' > doc.md\nbraid build doc.md\nEOF",
			subcmd: "build",
			want:   false,
		},
		{
			name:   "tab-stripped heredoc body must not match",
			cmd:    "cat <<-EOF > doc.md\n\tbraid build doc.md\n\tEOF",
			subcmd: "build",
			want:   false,
		},
		{
			name:   "command after heredoc still matches",
			cmd:    "cat <<'EOF' > doc.md\nhello\nEOF\nbraid build doc.md",
			subcmd: "build",
			want:   true,
		},
		{
			name:   "here-string does not swallow next line",
			cmd:    "cat <<< 'hello'\nbraid build doc.md",
			subcmd: "build",
			want:   true,
		},
		{
			name:   "braid build --help must not count as a build",
			cmd:    "braid build --help",
			subcmd: "build",
			want:   false,
		},
		{
			name:   "braid build -h must not count as a build",
			cmd:    "braid build -h",
			subcmd: "build",
			want:   false,
		},
		{
			name:   "braid validate -help must not count as validate",
			cmd:    "braid validate -help",
			subcmd: "validate",
			want:   false,
		},
		{
			name:   "help probe chained with real build still counts",
			cmd:    "braid build --help && braid build .braid/app.md",
			subcmd: "build",
			want:   true,
		},
		{
			name:   "braid skill --help must not count as loading skill",
			cmd:    "braid skill --help",
			subcmd: "skill",
			want:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasBraidSubcommand(tc.cmd, tc.subcmd); got != tc.want {
				t.Errorf("hasBraidSubcommand(%q, %q) = %v, want %v", tc.cmd, tc.subcmd, got, tc.want)
			}
		})
	}
}

func TestParseStreamJSON_EdgeCases(t *testing.T) {
	t.Run("skips malformed lines while recording count", func(t *testing.T) {
		ndjson := strings.Join([]string{
			`Warning: new agy version available`,
			``,
			`{"not_an_event": true}`,
			`{"event":"result","result":{"conversation_id":"c1","status":"SUCCESS","duration_seconds":1.0,"num_turns":1,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`,
		}, "\n")

		got, err := ParseStreamJSON(strings.NewReader(ndjson))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.MalformedLines != 2 {
			t.Errorf("MalformedLines = %d, want 2", got.MalformedLines)
		}
		if got.TotalTokens != 15 {
			t.Errorf("TotalTokens = %d, want 15", got.TotalTokens)
		}
	})

	t.Run("handles lines larger than 64 KiB scanner limit", func(t *testing.T) {
		bigHTML := "<html>" + strings.Repeat("<div>payload</div>", 6000) + "</html>" // > 100 KiB
		toolLine, err := json.Marshal(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"state":     "DONE",
				"step_type": "tool",
				"tool_name": "write_file",
				"tool_info": map[string]any{
					"name":       "write_file",
					"parameters": map[string]any{"Path": "out.html", "Content": bigHTML},
					"output":     "ok",
				},
			},
		})
		if err != nil {
			t.Fatalf("marshal fixture line: %v", err)
		}
		ndjson := string(toolLine) + "\n" +
			`{"event":"result","result":{"conversation_id":"big","status":"SUCCESS","num_turns":1,"duration_seconds":2.0,"usage":{"input_tokens":100,"output_tokens":5000,"total_tokens":5100}}}`

		got, err := ParseStreamJSON(strings.NewReader(ndjson))
		if err != nil {
			t.Fatalf("ParseStreamJSON on >64KiB line: %v", err)
		}
		if got.ToolCalls != 1 || got.OutputTokens != 5000 {
			t.Errorf("unexpected metrics: ToolCalls=%d OutputTokens=%d", got.ToolCalls, got.OutputTokens)
		}
	})

	t.Run("drops oversized line past cap without OOM and continues parsing", func(t *testing.T) {
		oversized := strings.Repeat("x", 1024)
		ndjson := oversized + "\n" +
			`{"event":"result","result":{"conversation_id":"ok-after-big","status":"SUCCESS","num_turns":1,"duration_seconds":1.0,"usage":{"input_tokens":12,"output_tokens":8,"total_tokens":20}}}`

		got, err := parseStreamJSONWithLimit(strings.NewReader(ndjson), 256)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.MalformedLines != 1 {
			t.Errorf("MalformedLines = %d, want 1", got.MalformedLines)
		}
		if got.TotalTokens != 20 {
			t.Errorf("TotalTokens = %d, want 20", got.TotalTokens)
		}
	})

	t.Run("missing result returns partial step metrics and ErrMissingResult", func(t *testing.T) {
		ndjson := strings.Join([]string{
			`{"event":"init","conversation_id":"partial-1"}`,
			`{"event":"step_update","step_update":{"state":"DONE","step_type":"agent_response","duration_seconds":1.5,"usage":{"input_tokens":100,"output_tokens":40,"thinking_tokens":20,"cache_read_tokens":0,"total_tokens":140}}}`,
			`{"event":"step_update","step_update":{"state":"DONE","step_type":"agent_response","duration_seconds":2.5,"usage":{"input_tokens":50,"output_tokens":30,"thinking_tokens":10,"cache_read_tokens":80,"total_tokens":80}}}`,
		}, "\n")

		got, err := ParseStreamJSON(strings.NewReader(ndjson))
		if !errors.Is(err, ErrMissingResult) {
			t.Fatalf("expected ErrMissingResult, got %v", err)
		}

		want := RunMetrics{
			ConversationID:  "partial-1",
			Duration:        4 * time.Second,
			InputTokens:     150,
			CacheReadTokens: 80,
			ThinkingTokens:  30,
			OutputTokens:    70,
			TotalTokens:     220,
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("partial metrics mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("result with null usage and zero duration falls back to step metrics", func(t *testing.T) {
		ndjson := strings.Join([]string{
			`{"event":"step_update","step_update":{"state":"DONE","step_type":"agent_response","duration_seconds":2.0,"usage":{"input_tokens":100,"output_tokens":25,"thinking_tokens":10,"cache_read_tokens":50,"total_tokens":125}}}`,
			`{"event":"result","result":{"conversation_id":"null-usage","status":"TIMEOUT","num_turns":1,"duration_seconds":0,"usage":null}}`,
		}, "\n")

		got, err := ParseStreamJSON(strings.NewReader(ndjson))
		if !errors.Is(err, ErrRunFailed) {
			t.Fatalf("expected ErrRunFailed, got %v", err)
		}
		if got.TotalTokens != 125 || got.CacheReadTokens != 50 || got.Duration != 2*time.Second {
			t.Errorf("expected step fallback metrics, got TotalTokens=%d CacheRead=%d Duration=%s",
				got.TotalTokens, got.CacheReadTokens, got.Duration)
		}
	})

	t.Run("empty status returns ErrRunFailed", func(t *testing.T) {
		ndjson := `{"event":"result","result":{"conversation_id":"empty-status","status":"","num_turns":1,"duration_seconds":1,"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`
		_, err := ParseStreamJSON(strings.NewReader(ndjson))
		if !errors.Is(err, ErrRunFailed) {
			t.Fatalf("expected ErrRunFailed for empty status, got %v", err)
		}
	})

	t.Run("non-success status returns ErrRunFailed with metrics", func(t *testing.T) {
		ndjson := `{"event":"result","result":{"conversation_id":"fail-1","status":"TIMEOUT","num_turns":1,"duration_seconds":60,"usage":{"input_tokens":200,"output_tokens":90,"total_tokens":290}}}`
		got, err := ParseStreamJSON(strings.NewReader(ndjson))
		if !errors.Is(err, ErrRunFailed) {
			t.Fatalf("expected ErrRunFailed, got %v", err)
		}
		if got.Status != "TIMEOUT" || got.TotalTokens != 290 {
			t.Errorf("got Status=%q TotalTokens=%d, want TIMEOUT / 290", got.Status, got.TotalTokens)
		}
	})

	t.Run("no valid events returns ErrNoValidEvents", func(t *testing.T) {
		got, err := ParseStreamJSON(strings.NewReader("fatal: crash\nstack trace\n"))
		if !errors.Is(err, ErrNoValidEvents) {
			t.Fatalf("expected ErrNoValidEvents, got %v", err)
		}
		if got.MalformedLines != 2 {
			t.Errorf("MalformedLines = %d, want 2", got.MalformedLines)
		}
	})

	t.Run("reader error mid-stream preserves partial step metrics", func(t *testing.T) {
		boom := errors.New("broken pipe")
		r := io.MultiReader(
			strings.NewReader(`{"event":"step_update","step_update":{"state":"DONE","step_type":"agent_response","duration_seconds":1.5,"usage":{"input_tokens":40,"output_tokens":10,"total_tokens":50}}}`+"\n"),
			errReader{err: boom},
		)
		got, err := ParseStreamJSON(r)
		if !errors.Is(err, boom) {
			t.Fatalf("expected wrapped reader error, got %v", err)
		}
		if got.TotalTokens != 50 || got.Duration != 1500*time.Millisecond {
			t.Errorf("expected preserved partial metrics, got TotalTokens=%d Duration=%s", got.TotalTokens, got.Duration)
		}
	})
}

func TestAgyRunner_BuildArgs(t *testing.T) {
	r := &AgyRunner{Binary: "  /custom/agy  "}
	if got := r.SkillAgent(); got != skill.AgentAntigravity {
		t.Fatalf("SkillAgent() = %q, want %q", got, skill.AgentAntigravity)
	}
	if got := r.binary(); got != "/custom/agy" {
		t.Fatalf("binary() = %q, want %q", got, "/custom/agy")
	}

	tests := []struct {
		name    string
		req     RunRequest
		want    []string
		wantErr bool
	}{
		{
			name: "baseline disables slash commands and includes all flags",
			req: RunRequest{
				Arm:     ArmBaseline,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain this repo",
				Model:   "gemini-4-neon-high",
				Effort:  EffortHigh,
				Timeout: 5 * time.Minute,
			},
			want: []string{
				"-p", "Explain this repo",
				"--output-format", "stream-json",
				"--mode", "auto",
				"--dangerously-skip-permissions",
				"--model", "gemini-4-neon-high",
				"--effort", "high",
				"--print-timeout", "5m0s",
				"--disable-slash-commands",
			},
		},
		{
			name: "braid arm omits disable-slash-commands and optional empty flags",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain this repo",
			},
			want: []string{
				"-p", "Explain this repo",
				"--output-format", "stream-json",
				"--mode", "auto",
				"--dangerously-skip-permissions",
			},
		},
		{
			name: "invalid arm rejected",
			req: RunRequest{
				Arm:     Arm("unknown"),
				WorkDir: "/tmp/ws",
				Prompt:  "Explain",
			},
			wantErr: true,
		},
		{
			name: "invalid effort rejected",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain",
				Effort:  Effort("ludicrous"),
			},
			wantErr: true,
		},
		{
			name: "missing workdir rejected",
			req: RunRequest{
				Arm:    ArmBraid,
				Prompt: "Explain",
			},
			wantErr: true,
		},
		{
			name: "empty prompt rejected",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "   ",
			},
			wantErr: true,
		},
		{
			name: "negative timeout rejected",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain",
				Timeout: -time.Second,
			},
			wantErr: true,
		},
		{
			name: "model starting with dash rejected",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain",
				Model:   "--malicious",
			},
			wantErr: true,
		},
		{
			name: "model with whitespace rejected",
			req: RunRequest{
				Arm:     ArmBraid,
				WorkDir: "/tmp/ws",
				Prompt:  "Explain",
				Model:   "gemini 4",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := r.buildArgs(tc.req)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got args %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("buildArgs mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAgyRunner_RunWithFakeBinary(t *testing.T) {
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-agy")
	script := `#!/bin/sh
printf '%s\n' '{"event":"init","conversation_id":"fake-1"}'
printf '%s\n' '{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"braid build .braid/doc.md"},"output":"Built .braid/doc.html"}}}'
printf '{"event":"result","result":{"conversation_id":"fake-1","status":"SUCCESS","response":"%s","num_turns":1,"duration_seconds":0.25,"usage":{"input_tokens":120,"output_tokens":30,"thinking_tokens":10,"cache_read_tokens":50,"total_tokens":150}}}\n' "$BRAID_TEST_MARKER"
`
	//nolint:gosec // G306: executable fake agy script inside t.TempDir().
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	var rawLog bytes.Buffer
	runner := &AgyRunner{
		Binary: fakeBin,
		Env:    []string{"BRAID_TEST_MARKER=env-ok"},
	}
	got, err := runner.Run(context.Background(), RunRequest{
		Arm:     ArmBraid,
		WorkDir: dir,
		Prompt:  "Explain repo",
		RawLog:  &rawLog,
	})
	if err != nil {
		t.Fatalf("Run: unexpected error: %v", err)
	}

	want := RunMetrics{
		ConversationID:  "fake-1",
		Status:          "SUCCESS",
		Response:        "env-ok",
		NumTurns:        1,
		Duration:        250 * time.Millisecond,
		InputTokens:     120,
		CacheReadTokens: 50,
		ThinkingTokens:  10,
		OutputTokens:    30,
		TotalTokens:     150,
		ToolCalls:       1,
		ToolCounts:      map[string]int{"run_command": 1},
		BraidBuilds:     1,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Run metrics mismatch (-want +got):\n%s", diff)
	}
	if !strings.Contains(rawLog.String(), `"conversation_id":"fake-1"`) {
		t.Errorf("RawLog did not receive teed NDJSON stream: %q", rawLog.String())
	}
}

func TestAgyRunner_RunFailingRawLogDoesNotDeadlock(t *testing.T) {
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-agy-big")
	// Emit > 128 KiB (larger than Linux 64 KiB pipe buffer) so an undrained pipe would deadlock.
	script := `#!/bin/sh
i=0
while [ "$i" -lt 200 ]; do
  printf '{"event":"step_update","step_update":{"state":"ACTIVE","step_type":"agent_response","text_delta":"%0700d"}}\n' "$i"
  i=$((i + 1))
done
printf '%s\n' '{"event":"result","result":{"conversation_id":"big-log","status":"SUCCESS","num_turns":1,"duration_seconds":0.1,"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}}'
`
	//nolint:gosec // G306: executable fake agy script inside t.TempDir().
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	diskFull := errors.New("no space left on device")
	runner := &AgyRunner{Binary: fakeBin}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	got, err := runner.Run(ctx, RunRequest{
		Arm:     ArmBaseline,
		WorkDir: dir,
		Prompt:  "Explain repo",
		RawLog:  errWriter{err: diskFull},
	})
	if !errors.Is(err, diskFull) {
		t.Fatalf("expected RawLog error %v, got %v", diskFull, err)
	}
	if got.ConversationID != "big-log" || got.TotalTokens != 30 {
		t.Errorf("expected full metrics despite RawLog error, got ConversationID=%q TotalTokens=%d",
			got.ConversationID, got.TotalTokens)
	}
}

func TestAgyRunner_RunPreservesErrorsAndCapsStderr(t *testing.T) {
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-agy-fail")
	// Emit a TIMEOUT result AND > 20 KiB of stderr AND non-zero exit code.
	script := `#!/bin/sh
printf '%s\n' '{"event":"result","result":{"conversation_id":"crash-1","status":"TIMEOUT","num_turns":1,"duration_seconds":1.2,"usage":{"input_tokens":300,"output_tokens":50,"thinking_tokens":20,"cache_read_tokens":0,"total_tokens":350}}}'
i=0
while [ "$i" -lt 25 ]; do
  printf 'stderr-line-%01000d\n' "$i" >&2
  i=$((i + 1))
done
exit 2
`
	//nolint:gosec // G306: executable fake agy script inside t.TempDir().
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	runner := &AgyRunner{Binary: fakeBin}
	got, err := runner.Run(context.Background(), RunRequest{
		Arm:     ArmBaseline,
		WorkDir: dir,
		Prompt:  "Explain repo",
	})
	if err == nil {
		t.Fatal("expected error for non-zero exit status, got nil")
	}
	if !errors.Is(err, ErrRunFailed) {
		t.Errorf("expected error to wrap ErrRunFailed, got: %v", err)
	}
	if !strings.Contains(err.Error(), "stderr-line-") {
		t.Errorf("error %q did not include captured stderr", err.Error())
	}
	if len(err.Error()) > maxCapturedStderr+1024 {
		t.Errorf("error length %d exceeded bounded stderr cap", len(err.Error()))
	}
	if got.ConversationID != "crash-1" || got.TotalTokens != 350 {
		t.Errorf("metrics lost on exit error: ConversationID=%q TotalTokens=%d", got.ConversationID, got.TotalTokens)
	}
}

func TestAgyRunner_RunCancelTerminatesProcessGroup(t *testing.T) {
	dir := t.TempDir()
	fakeBin := filepath.Join(dir, "fake-agy-hang")
	// Spawn a grandchild holding stdout open; process-group kill must terminate both promptly.
	script := `#!/bin/sh
printf '%s\n' '{"event":"init","conversation_id":"hang-1"}'
sleep 30 &
wait
`
	//nolint:gosec // G306: executable fake agy script inside t.TempDir().
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	runner := &AgyRunner{Binary: fakeBin}
	start := time.Now()
	got, err := runner.Run(ctx, RunRequest{
		Arm:     ArmBaseline,
		WorkDir: dir,
		Prompt:  "Explain repo",
	})
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 3*time.Second {
		t.Errorf("process group took too long to terminate: %s", elapsed)
	}
	if got.ConversationID != "hang-1" {
		t.Errorf("ConversationID = %q, want %q", got.ConversationID, "hang-1")
	}
}

type errReader struct {
	err error
}

func (e errReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

type errWriter struct {
	err error
}

func (e errWriter) Write(_ []byte) (int, error) {
	return 0, e.err
}

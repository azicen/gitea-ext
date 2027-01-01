package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverCapabilities(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".codex")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a := AgentConfig{Adapter: "codex", DefaultModel: "a", AvailableModels: []string{"b", "a"}, DefaultEffort: "high", AvailableEfforts: []string{"custom", "high"}}
	for _, data := range []string{"", "{", `{"models":[{"slug":"b"},{"slug":"c"}]}`} {
		if data != "" {
			if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		m, e := DiscoverCapabilities(a)
		want := "a,b"
		if len(data) > 1 {
			want += ",c"
		}
		if strings.Join(m, ",") != want || strings.Join(e, ",") != "high,custom,low,medium,xhigh" {
			t.Fatal(m, e)
		}
	}
}

func TestOpenCodeAdapter(t *testing.T) {
	a := OpenCodeAdapter{ExtraArgs: []string{"--auto"}}
	cmd, err := a.BuildCommand(TaskRequest{Role: "executor", Model: "anthropic/claude-sonnet-5-5", Effort: "high", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Name != "opencode" || strings.Join(cmd.Args, " ") != "run --agent build --model anthropic/claude-sonnet-5-5 --variant high --auto" || cmd.Stdin != "hello" {
		t.Fatalf("unexpected build command: %+v", cmd)
	}
	ro, err := a.BuildCommand(TaskRequest{Role: "arbiter", Prompt: "review"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(ro.Args, " ") != "run --agent plan --auto" {
		t.Fatalf("expected plan agent for read-only role, got %+v", ro)
	}
	if res := a.ClassifyResult(1, "", "HTTP 429 rate limit exceeded"); res.Outcome != OutcomeQuotaExceeded {
		t.Fatalf("expected quota exceeded, got %+v", res)
	}
	m, e := DiscoverCapabilities(AgentConfig{Adapter: "opencode", DefaultModel: "openai/gpt-5", DefaultEffort: "medium"})
	if len(m) == 0 || m[0] != "openai/gpt-5" || strings.Join(e, ",") != "medium,low,high,max" {
		t.Fatalf("unexpected opencode capabilities: models=%v efforts=%v", m, e)
	}
}

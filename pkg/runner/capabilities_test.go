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

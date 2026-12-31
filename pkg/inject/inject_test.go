package inject

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gitea-ext/deploy"
)

func TestRunFreshAndIdempotent(t *testing.T) {
	dir := t.TempDir()

	res, err := Run(dir, "")
	if err != nil {
		t.Fatalf("first Run failed: %v", err)
	}
	if !res.ScriptUpdated || !res.FooterUpdated {
		t.Fatalf("expected both files updated on first run, got %+v", res)
	}

	gotJS, err := os.ReadFile(filepath.Join(dir, "public", "assets", "gitea-ext-embed.js"))
	if err != nil {
		t.Fatalf("read script: %v", err)
	}
	if string(gotJS) != string(deploy.EmbedJS) {
		t.Fatal("injected script content mismatch")
	}

	gotFooter, err := os.ReadFile(filepath.Join(dir, "templates", "custom", "footer.tmpl"))
	if err != nil {
		t.Fatalf("read footer: %v", err)
	}
	wantURL := DefaultScriptURL + "?v=" + scriptVersion()
	if !strings.Contains(string(gotFooter), wantURL) {
		t.Fatalf("footer missing versioned script url %q: %s", wantURL, gotFooter)
	}

	// Second run should be a no-op.
	res2, err := Run(dir, "")
	if err != nil {
		t.Fatalf("second Run failed: %v", err)
	}
	if res2.ScriptUpdated || res2.FooterUpdated {
		t.Fatalf("expected no updates on idempotent rerun, got %+v", res2)
	}
}

func TestRunPreservesExistingFooterAndUpdatesBlock(t *testing.T) {
	dir := t.TempDir()
	footerDir := filepath.Join(dir, "templates", "custom")
	if err := os.MkdirAll(footerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	footerPath := filepath.Join(footerDir, "footer.tmpl")
	initial := "<!-- custom user footer -->\n<div id=\"mine\">hello</div>"
	if err := os.WriteFile(footerPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Run(dir, "/custom/a.js"); err != nil {
		t.Fatalf("append Run failed: %v", err)
	}
	content1, err := os.ReadFile(footerPath)
	if err != nil {
		t.Fatal(err)
	}
	s1 := string(content1)
	if !strings.Contains(s1, `<div id="mine">hello</div>`) {
		t.Fatalf("user footer content was lost: %s", s1)
	}
	if !strings.Contains(s1, `/custom/a.js`) {
		t.Fatalf("expected /custom/a.js in footer: %s", s1)
	}

	// Updating script URL replaces only the managed block.
	res, err := Run(dir, "/custom/b.js")
	if err != nil {
		t.Fatalf("replace Run failed: %v", err)
	}
	if !res.FooterUpdated || res.ScriptUpdated {
		t.Fatalf("expected only footer updated, got %+v", res)
	}
	content2, err := os.ReadFile(footerPath)
	if err != nil {
		t.Fatal(err)
	}
	s2 := string(content2)
	if !strings.Contains(s2, `<div id="mine">hello</div>`) {
		t.Fatalf("user footer content lost on replace: %s", s2)
	}
	if strings.Contains(s2, `/custom/a.js`) || !strings.Contains(s2, `/custom/b.js`) {
		t.Fatalf("managed block not replaced cleanly: %s", s2)
	}
	if count := strings.Count(s2, markerStart); count != 1 {
		t.Fatalf("expected exactly 1 markerStart, got %d: %s", count, s2)
	}
}

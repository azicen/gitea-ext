package inject

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gitea-ext/deploy"
)

const (
	// DefaultScriptURL is the Gitea template script URL pointing to the injected asset.
	DefaultScriptURL = "{{AppSubUrl}}/assets/gitea-ext-embed.js"
	markerStart      = "<!-- gitea-ext:start -->"
	markerEnd        = "<!-- gitea-ext:end -->"
)

// Result summarizes what Run changed on disk.
type Result struct {
	ScriptPath    string
	ScriptUpdated bool
	FooterPath    string
	FooterUpdated bool
}

// Run idempotently writes the embedded gitea-ext-embed.js asset and updates
// custom/templates/custom/footer.tmpl under customDir using managed markers.
func Run(customDir, scriptURL string) (Result, error) {
	customDir = strings.TrimSpace(customDir)
	if customDir == "" {
		return Result{}, errors.New("custom dir must not be empty")
	}
	scriptURL = strings.TrimSpace(scriptURL)
	if scriptURL == "" || scriptURL == DefaultScriptURL {
		scriptURL = DefaultScriptURL + "?v=" + scriptVersion()
	}

	assetsDir := filepath.Join(customDir, "public", "assets")
	templatesDir := filepath.Join(customDir, "templates", "custom")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create assets dir: %w", err)
	}
	if err := os.MkdirAll(templatesDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create templates dir: %w", err)
	}

	scriptPath := filepath.Join(assetsDir, "gitea-ext-embed.js")
	scriptUpdated, err := writeFileIfChanged(scriptPath, deploy.EmbedJS, 0o644)
	if err != nil {
		return Result{}, fmt.Errorf("write embed script: %w", err)
	}

	footerPath := filepath.Join(templatesDir, "footer.tmpl")
	existing, err := os.ReadFile(footerPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("read footer template: %w", err)
	}

	block := fmt.Sprintf("%s\n<script src=%q defer></script>\n%s\n", markerStart, scriptURL, markerEnd)
	nextFooter := mergeFooter(string(existing), block)

	footerUpdated, err := writeFileIfChanged(footerPath, []byte(nextFooter), 0o644)
	if err != nil {
		return Result{}, fmt.Errorf("write footer template: %w", err)
	}

	return Result{
		ScriptPath:    scriptPath,
		ScriptUpdated: scriptUpdated,
		FooterPath:    footerPath,
		FooterUpdated: footerUpdated,
	}, nil
}

func scriptVersion() string {
	sum := sha256.Sum256(deploy.EmbedJS)
	return hex.EncodeToString(sum[:4])
}

func mergeFooter(existing, block string) string {
	startIdx := strings.Index(existing, markerStart)
	endIdx := strings.Index(existing, markerEnd)
	if startIdx >= 0 && endIdx >= startIdx {
		afterEnd := endIdx + len(markerEnd)
		if afterEnd < len(existing) && existing[afterEnd] == '\r' {
			afterEnd++
		}
		if afterEnd < len(existing) && existing[afterEnd] == '\n' {
			afterEnd++
		}
		return existing[:startIdx] + block + existing[afterEnd:]
	}

	if existing == "" {
		return block
	}
	if !strings.HasSuffix(existing, "\n") {
		existing += "\n"
	}
	return existing + block
}

func writeFileIfChanged(path string, data []byte, perm os.FileMode) (bool, error) {
	if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, data) {
		return false, nil
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".gitea-ext-*")
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return false, err
	}
	cleanup = false
	return true, nil
}

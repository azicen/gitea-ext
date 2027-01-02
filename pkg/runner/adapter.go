package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type CodexAdapter struct{ ExtraArgs []string }
type ClaudeAdapter struct{ ExtraArgs []string }
type CommandAdapter struct{ Command, ExtraArgs []string }

func (a CodexAdapter) BuildCommand(r TaskRequest) (CommandSpec, error) {
	mode := "workspace-write"
	if IsReadOnlyRole(r.Role) {
		mode = "read-only"
	}
	args := []string{"exec", "-s", mode}
	if r.Model != "" {
		args = append(args, "-m", r.Model)
	}
	if r.Effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+r.Effort)
	}
	if r.WorkDir != "" {
		args = append(args, "-C", r.WorkDir)
	}
	return CommandSpec{"codex", append(append(args, a.ExtraArgs...), "-"), r.Prompt}, nil
}
func (a ClaudeAdapter) BuildCommand(r TaskRequest) (CommandSpec, error) {
	args := []string{"-p"}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	return CommandSpec{"claude", append(args, a.ExtraArgs...), r.Prompt}, nil
}
func (a CommandAdapter) BuildCommand(r TaskRequest) (CommandSpec, error) {
	if len(a.Command) == 0 {
		return CommandSpec{}, errors.New("missing command")
	}
	rep := strings.NewReplacer("{{work_dir}}", r.WorkDir, "{{role}}", r.Role, "{{model}}", r.Model, "{{effort}}", r.Effort)
	args := append(append([]string{}, a.Command...), a.ExtraArgs...)
	for i, s := range args {
		args[i] = rep.Replace(s)
	}
	return CommandSpec{args[0], args[1:], r.Prompt}, nil
}
func classify(code int, out, errText string) TaskResult {
	status := OutcomeSucceeded
	if code != 0 {
		status = OutcomeFailed
		msg := strings.ToLower(out + " " + errText)
		for _, key := range []string{"quota", "rate limit", "429", "usage limit"} {
			if strings.Contains(msg, key) {
				status = OutcomeQuotaExceeded
				break
			}
		}
	} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(out)), "blocked:") {
		status = OutcomeBlocked
	}
	return TaskResult{Outcome: status, Summary: strings.TrimSpace(out), Output: out, ExitCode: code}
}
func (CodexAdapter) ClassifyResult(code int, out, stderr string) TaskResult {
	return classify(code, out, stderr)
}
func (ClaudeAdapter) ClassifyResult(code int, out, stderr string) TaskResult {
	return classify(code, out, stderr)
}
func (CommandAdapter) ClassifyResult(code int, out, stderr string) TaskResult {
	return classify(code, out, stderr)
}

func DiscoverCapabilities(harness HarnessConfig) (models, efforts []string) {
	models, efforts, _ = discoverCapabilitiesDetailed(harness, []string{harness.GiteaTokenEnv})
	return models, efforts
}

func discoverCapabilitiesDetailed(harness HarnessConfig, tokenEnvs []string) (models, efforts []string, modelEfforts map[string][]string) {
	models = append([]string(nil), harness.AvailableModels...)
	efforts = append([]string(nil), harness.AvailableEfforts...)
	if harness.Adapter == "acp" {
		acpModels, acpEfforts, acpModelEfforts := discoverACPCapabilities(harness.Command, harness.ExtraArgs, tokenEnvs...)
		models = append(models, acpModels...)
		efforts = append(efforts, acpEfforts...)
		for m, levels := range acpModelEfforts {
			if modelEfforts == nil {
				modelEfforts = map[string][]string{}
			}
			modelEfforts[m] = uniqueOptions(append(modelEfforts[m], levels...))
		}
	}
	for m, levels := range harness.ModelEfforts {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if modelEfforts == nil {
			modelEfforts = map[string][]string{}
		}
		modelEfforts[m] = uniqueOptions(append(modelEfforts[m], levels...))
		efforts = append(efforts, levels...)
	}
	if harness.Adapter == "codex" {
		if home, err := os.UserHomeDir(); err == nil {
			var cache struct {
				Models []struct {
					Slug                     string `json:"slug"`
					SupportedReasoningLevels []struct {
						Effort string `json:"effort"`
					} `json:"supported_reasoning_levels"`
				} `json:"models"`
			}
			if data, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json")); err == nil && json.Unmarshal(data, &cache) == nil {
				for _, m := range cache.Models {
					slug := strings.TrimSpace(m.Slug)
					if slug == "" {
						continue
					}
					models = append(models, slug)
					var levels []string
					for _, l := range m.SupportedReasoningLevels {
						if ef := strings.TrimSpace(l.Effort); ef != "" {
							levels = append(levels, ef)
						}
					}
					if len(levels) > 0 {
						if modelEfforts == nil {
							modelEfforts = map[string][]string{}
						}
						modelEfforts[slug] = uniqueOptions(append(modelEfforts[slug], levels...))
						efforts = append(efforts, levels...)
					}
				}
			}
		}
	}
	if harness.Adapter == "codex" || harness.Adapter == "claude" {
		efforts = append(efforts, "low", "medium", "high", "xhigh")
	}
	return uniqueOptions(models), uniqueOptions(efforts), modelEfforts
}

func uniqueOptions(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

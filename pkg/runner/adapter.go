package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type CodexAdapter struct{ ExtraArgs []string }
type ClaudeAdapter struct{ ExtraArgs []string }
type OpenCodeAdapter struct{ ExtraArgs []string }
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
func (a OpenCodeAdapter) BuildCommand(r TaskRequest) (CommandSpec, error) {
	agent := "build"
	if IsReadOnlyRole(r.Role) {
		agent = "plan"
	}
	args := []string{"run", "--agent", agent}
	if r.Model != "" {
		args = append(args, "--model", r.Model)
	}
	if r.Effort != "" {
		args = append(args, "--variant", r.Effort)
	}
	return CommandSpec{"opencode", append(args, a.ExtraArgs...), r.Prompt}, nil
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
func (OpenCodeAdapter) ClassifyResult(code int, out, stderr string) TaskResult {
	return classify(code, out, stderr)
}
func (CommandAdapter) ClassifyResult(code int, out, stderr string) TaskResult {
	return classify(code, out, stderr)
}

func DiscoverCapabilities(agent AgentConfig) (models, efforts []string) {
	return discoverCapabilities(agent, []string{agent.GiteaTokenEnv})
}

func discoverCapabilities(agent AgentConfig, tokenEnvs []string) (models, efforts []string) {
	models = append([]string{agent.DefaultModel}, agent.AvailableModels...)
	if agent.Adapter == "acp" {
		models = append(models, discoverACPModels(agent.Command, agent.ExtraArgs, tokenEnvs...)...)
	}
	efforts = append([]string{agent.DefaultEffort}, agent.AvailableEfforts...)
	if agent.Adapter == "codex" {
		if home, err := os.UserHomeDir(); err == nil {
			var cache struct{ Models []struct{ Slug string } }
			if data, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json")); err == nil && json.Unmarshal(data, &cache) == nil {
				for _, m := range cache.Models {
					models = append(models, m.Slug)
				}
			}
		}
	}
	if agent.Adapter == "opencode" {
		if path, err := exec.LookPath("opencode"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, err := exec.CommandContext(ctx, path, "models").Output()
			cancel()
			if err == nil {
				for _, line := range strings.Split(string(out), "\n") {
					line = strings.TrimSpace(line)
					if strings.Contains(line, "/") && !strings.ContainsAny(line, " \t") {
						models = append(models, line)
					}
				}
			}
		}
		efforts = append(efforts, "low", "medium", "high", "max")
	}
	if agent.Adapter == "codex" || agent.Adapter == "claude" {
		efforts = append(efforts, "low", "medium", "high", "xhigh")
	}
	return uniqueOptions(models), uniqueOptions(efforts)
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

package runner

import (
	"encoding/json"
	"errors"
	"gitea-ext/module/dispatch/domain"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type Config struct {
	RunnerID                 string        `json:"runner_id"`
	ControlPlaneURL          string        `json:"control_plane_url"`
	RunnerTokenEnv           string        `json:"runner_token_env"`
	GiteaBaseURL             string        `json:"gitea_base_url"`
	WorkRoot                 string        `json:"work_root"`
	PollIntervalSeconds      int           `json:"poll_interval_seconds"`
	HeartbeatIntervalSeconds int           `json:"heartbeat_interval_seconds"`
	LeaseSeconds             int           `json:"lease_seconds"`
	Agents                   []AgentConfig `json:"agents"`
}
type AgentConfig struct {
	Tiers            []string `json:"tiers,omitempty"`
	Name             string   `json:"name"`
	Adapter          string   `json:"adapter"`
	Roles            []string `json:"roles"`
	MaxConcurrency   int      `json:"max_concurrency"`
	DefaultModel     string   `json:"default_model"`
	DefaultEffort    string   `json:"default_effort"`
	AvailableModels  []string `json:"available_models,omitempty"`
	AvailableEfforts []string `json:"available_efforts,omitempty"`
	GiteaTokenEnv    string   `json:"gitea_token_env"`
	Command          []string `json:"command"`
	ExtraArgs        []string `json:"extra_args"`
	TimeoutSeconds   int      `json:"timeout_seconds"`
}

var segment = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)

func validURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https")
}
func LoadConfig(path string) (Config, error) {
	var c Config
	b, e := os.ReadFile(path)
	if e != nil {
		return c, e
	}
	if json.Unmarshal(b, &c) != nil {
		return c, errors.New("invalid runner JSON")
	}
	return c, c.defaults()
}
func (c *Config) defaults() error {
	if !segment.MatchString(c.RunnerID) || !validURL(c.ControlPlaneURL) || len(c.Agents) == 0 {
		return errors.New("invalid runner_id, control_plane_url or agents")
	}
	if c.GiteaBaseURL == "" {
		u, _ := url.Parse(c.ControlPlaneURL)
		c.GiteaBaseURL = u.Scheme + "://" + u.Host
	}
	if !validURL(c.GiteaBaseURL) {
		return errors.New("invalid gitea_base_url")
	}
	if c.RunnerTokenEnv == "" {
		c.RunnerTokenEnv = "RUNNER_TOKEN"
	}
	if c.WorkRoot == "" {
		c.WorkRoot = "./runner-work"
	}
	if c.PollIntervalSeconds == 0 {
		c.PollIntervalSeconds = 5
	}
	if c.HeartbeatIntervalSeconds == 0 {
		c.HeartbeatIntervalSeconds = 30
	}
	if c.LeaseSeconds == 0 {
		c.LeaseSeconds = 120
	}
	for _, n := range []int{c.PollIntervalSeconds, c.HeartbeatIntervalSeconds, c.LeaseSeconds} {
		if n < 1 || int64(n) > 9223372036 {
			return errors.New("invalid interval")
		}
	}
	seen := map[string]bool{}
	for i := range c.Agents {
		a := &c.Agents[i]
		if len(a.Roles) == 0 {
			a.Roles = []string{"executor"}
		}
		for _, tier := range a.Tiers {
			if !domain.ValidTier(tier) {
				return errors.New("invalid tier")
			}
		}
		for _, role := range a.Roles {
			if role != "executor" && !IsReadOnlyRole(role) {
				return errors.New("invalid role")
			}
		}
		if a.MaxConcurrency == 0 {
			a.MaxConcurrency = 1
		}
		if a.TimeoutSeconds == 0 {
			a.TimeoutSeconds = 900
		}
		if !segment.MatchString(a.Name) || seen[a.Name] || a.MaxConcurrency < 1 || a.TimeoutSeconds < 1 || int64(a.TimeoutSeconds) > 9223372036 {
			return errors.New("invalid or duplicate agent")
		}
		seen[a.Name] = true
		switch a.Adapter {
		case "codex", "claude":
		case "command", "acp":
			if len(a.Command) == 0 || strings.TrimSpace(a.Command[0]) == "" {
				return errors.New("missing command")
			}
		default:
			return errors.New("invalid adapter")
		}
	}
	return nil
}

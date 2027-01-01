package domain

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

var ErrSlotBusy = errors.New("slot busy")

func ValidTier(t string) bool { return t == "simple" || t == "medium" || t == "hard" }

func normalizeTiers(values []string) ([]string, error) {
	if len(values) == 0 {
		return []string{"simple", "medium", "hard"}, nil
	}
	var tiers []string
	for _, t := range values {
		if !ValidTier(t) {
			return nil, ErrInvalid
		}
		if !slices.Contains(tiers, t) {
			tiers = append(tiers, t)
		}
	}
	return tiers, nil
}

type AgentSlot struct {
	Tiers            []string  `json:"tiers"`
	GiteaUsername    string    `json:"gitea_username"`
	Name             string    `json:"name"`
	Roles            []string  `json:"roles"`
	MaxConcurrency   int       `json:"max_concurrency"`
	Enabled          bool      `json:"enabled"`
	DefaultModel     string    `json:"default_model"`
	DefaultEffort    string    `json:"default_effort"`
	AvailableModels  []string  `json:"available_models,omitempty"`
	AvailableEfforts []string  `json:"available_efforts,omitempty"`
	Priority         int       `json:"priority"`
	Occupied         int       `json:"occupied"`
	Free             int       `json:"free"`
	OnlineRunners    int       `json:"online_runners"`
	UpdatedAt        time.Time `json:"updated_at"`
}
type RunnerCapability struct {
	Tiers            []string `json:"tiers,omitempty"`
	Agent            string   `json:"agent"`
	Roles            []string `json:"roles"`
	MaxConcurrency   int      `json:"max_concurrency"`
	DefaultModel     string   `json:"default_model"`
	DefaultEffort    string   `json:"default_effort"`
	AvailableModels  []string `json:"available_models,omitempty"`
	AvailableEfforts []string `json:"available_efforts,omitempty"`
}
type AgentRunner struct {
	RunnerID        string             `json:"runner_id"`
	Capabilities    []RunnerCapability `json:"capabilities"`
	LastHeartbeatAt time.Time          `json:"last_heartbeat_at"`
	Online          bool               `json:"online"`
}
type ClaimInput struct {
	RunnerID     string   `json:"runner_id"`
	Agents       []string `json:"agents"`
	LeaseSeconds int      `json:"lease_seconds"`
}

func (s *Service) RegisterRunner(ctx context.Context, id string, caps []RunnerCapability) error {
	if strings.TrimSpace(id) == "" {
		return ErrInvalid
	}
	for i, c := range caps {
		if strings.TrimSpace(c.Agent) == "" || c.MaxConcurrency < 0 {
			return ErrInvalid
		}
		tiers, err := normalizeTiers(c.Tiers)
		if err != nil {
			return err
		}
		caps[i].Tiers = tiers
		if c.MaxConcurrency == 0 {
			caps[i].MaxConcurrency = 1
		}
		if len(c.Roles) == 0 {
			caps[i].Roles = []string{"executor"}
		}
	}
	return s.repo.RegisterRunner(ctx, id, caps)
}
func (s *Service) HeartbeatRunner(ctx context.Context, id string) error {
	return s.repo.HeartbeatRunner(ctx, id)
}
func (s *Service) ListRunners(ctx context.Context) ([]AgentRunner, error) {
	return s.repo.ListRunners(ctx)
}
func (s *Service) ListSlots(ctx context.Context) ([]AgentSlot, error) { return s.repo.ListSlots(ctx) }
func (s *Service) UpsertSlot(ctx context.Context, v AgentSlot) error {
	if strings.TrimSpace(v.Name) == "" || v.MaxConcurrency < 1 || len(v.Roles) == 0 {
		return ErrInvalid
	}
	tiers, err := normalizeTiers(v.Tiers)
	if err != nil {
		return err
	}
	v.Tiers = tiers
	v.GiteaUsername = strings.TrimSpace(v.GiteaUsername)
	return s.repo.UpsertSlot(ctx, v)
}
func (s *Service) ClaimDispatch(ctx context.Context, in ClaimInput) (*DispatchRun, error) {
	if strings.TrimSpace(in.RunnerID) == "" || len(in.Agents) == 0 {
		return nil, ErrInvalid
	}
	return s.repo.ClaimDispatch(ctx, in)
}
func (s *Service) HeartbeatDispatch(ctx context.Context, id int64, runner, stage string, seconds int) error {
	if strings.TrimSpace(runner) == "" {
		return ErrInvalid
	}
	return s.repo.HeartbeatDispatch(ctx, id, runner, stage, seconds)
}

func (s *AgentSlot) CollectOptions(runners []AgentRunner) {
	models, efforts := []string{s.DefaultModel}, []string{s.DefaultEffort}
	for _, r := range runners {
		if s.OnlineRunners > 0 && !r.Online {
			continue
		}
		for _, c := range r.Capabilities {
			if c.Agent == s.Name {
				models = append(models, c.AvailableModels...)
				efforts = append(efforts, c.AvailableEfforts...)
			}
		}
	}
	s.AvailableModels = uniqueOptions(models)
	s.AvailableEfforts = uniqueOptions(efforts)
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

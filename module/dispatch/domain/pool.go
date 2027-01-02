package domain

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

var ErrAgentBusy = errors.New("agent busy")

func ValidTier(t string) bool { return t == "simple" || t == "medium" || t == "hard" }

func normalizeTiers(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, ErrInvalid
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

type Agent struct {
	Tiers          []string  `json:"tiers"`
	GiteaUsername  string    `json:"gitea_username"`
	Name           string    `json:"name"`
	Roles          []string  `json:"roles"`
	MaxConcurrency int       `json:"max_concurrency"`
	Enabled        bool      `json:"enabled"`
	Model          string    `json:"model"`
	Effort         string    `json:"effort"`
	Harness        string    `json:"harness"`
	CreatedAt      time.Time `json:"created_at"`
	Priority       int       `json:"priority"`
	Occupied       int       `json:"occupied"`
	Free           int       `json:"free"`
	OnlineRunners  int       `json:"online_runners"`
	UpdatedAt      time.Time `json:"updated_at"`
}
type HarnessInfo struct {
	Name             string              `json:"name"`
	Adapter          string              `json:"adapter"`
	OnlineRunners    int                 `json:"online_runners"`
	TotalCapacity    int                 `json:"total_capacity"`
	Occupied         int                 `json:"occupied"`
	Free             int                 `json:"free"`
	AvailableModels  []string            `json:"available_models"`
	AvailableEfforts []string            `json:"available_efforts"`
	ModelEfforts     map[string][]string `json:"model_efforts,omitempty"`
}
type RunnerHarness struct {
	Name             string              `json:"name"`
	Adapter          string              `json:"adapter"`
	MaxConcurrency   int                 `json:"max_concurrency"`
	AvailableModels  []string            `json:"available_models,omitempty"`
	AvailableEfforts []string            `json:"available_efforts,omitempty"`
	ModelEfforts     map[string][]string `json:"model_efforts,omitempty"`
}
type AgentRunner struct {
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	ID              string          `json:"runner_id"`
	Harnesses       []RunnerHarness `json:"harnesses"`
	LastHeartbeatAt time.Time       `json:"last_heartbeat_at"`
	Online          bool            `json:"online"`
}
type ClaimInput struct {
	RunnerID     string   `json:"runner_id"`
	Harnesses    []string `json:"harnesses"`
	LeaseSeconds int      `json:"lease_seconds"`
}

func (s *Service) RegisterRunner(ctx context.Context, id string, caps []RunnerHarness) error {
	if strings.TrimSpace(id) == "" || len(caps) == 0 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for i, h := range caps {
		if strings.TrimSpace(h.Name) == "" || seen[h.Name] || h.MaxConcurrency < 0 {
			return ErrInvalid
		}
		seen[h.Name] = true
		caps[i].MaxConcurrency = max(1, h.MaxConcurrency)
	}
	return s.repo.RegisterRunner(ctx, id, caps)
}
func (s *Service) HeartbeatRunner(ctx context.Context, id string) error {
	return s.repo.HeartbeatRunner(ctx, id)
}
func (s *Service) ListRunners(ctx context.Context) ([]AgentRunner, error) {
	return s.repo.ListRunners(ctx)
}
func (s *Service) ListAgents(ctx context.Context) ([]Agent, error) { return s.repo.ListAgents(ctx) }
func (s *Service) UpsertAgent(ctx context.Context, v Agent) error {
	if strings.TrimSpace(v.Name) == "" || v.MaxConcurrency < 1 || len(v.Roles) == 0 || strings.TrimSpace(v.Harness) == "" {
		return ErrInvalid
	}
	for _, role := range v.Roles {
		if strings.TrimSpace(role) == "" {
			return ErrInvalid
		}
	}
	tiers, err := normalizeTiers(v.Tiers)
	if err != nil {
		return err
	}
	v.Tiers = tiers
	v.GiteaUsername = strings.TrimSpace(v.GiteaUsername)
	return s.repo.UpsertAgent(ctx, v)
}
func (s *Service) ClaimDispatch(ctx context.Context, in ClaimInput) (*DispatchRun, error) {
	if strings.TrimSpace(in.RunnerID) == "" || len(in.Harnesses) == 0 {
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

func (s *Service) DeleteAgent(ctx context.Context, name string) error {
	return s.repo.DeleteAgent(ctx, name)
}
func (s *Service) ListHarnesses(ctx context.Context) ([]HarnessInfo, error) {
	return s.repo.ListHarnesses(ctx)
}
func AggregateHarnesses(runners []AgentRunner, occupied map[string]int) []HarnessInfo {
	index := map[string]int{}
	out := []HarnessInfo{}
	for _, r := range runners {
		if !r.Online {
			continue
		}
		for _, h := range r.Harnesses {
			if h.Name == "" {
				continue
			}
			i, ok := index[h.Name]
			if !ok {
				i = len(out)
				index[h.Name] = i
				out = append(out, HarnessInfo{Name: h.Name, Adapter: h.Adapter, Occupied: occupied[h.Name]})
			}
			v := &out[i]
			v.OnlineRunners++
			v.TotalCapacity += h.MaxConcurrency
			v.AvailableModels = append(v.AvailableModels, h.AvailableModels...)
			v.AvailableEfforts = append(v.AvailableEfforts, h.AvailableEfforts...)
			for model, levels := range h.ModelEfforts {
				if v.ModelEfforts == nil {
					v.ModelEfforts = map[string][]string{}
				}
				v.ModelEfforts[model] = append(v.ModelEfforts[model], levels...)
			}
		}
	}
	for i := range out {
		v := &out[i]
		v.Free = max(0, v.TotalCapacity-v.Occupied)
		v.AvailableModels = uniqueOptions(v.AvailableModels)
		v.AvailableEfforts = uniqueOptions(v.AvailableEfforts)
		for model, levels := range v.ModelEfforts {
			v.ModelEfforts[model] = uniqueOptions(levels)
		}
	}
	return out
}

func uniqueOptions(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) ListAccountTokens(ctx context.Context) ([]AccountTokenSummary, error) {
	return s.repo.ListAccountTokens(ctx)
}
func (s *Service) UpsertAccountToken(ctx context.Context, user, token string) (AccountTokenSummary, error) {
	return s.repo.UpsertAccountToken(ctx, user, token)
}
func (s *Service) DeleteAccountToken(ctx context.Context, user string) error {
	return s.repo.DeleteAccountToken(ctx, user)
}

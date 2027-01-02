package domain

import (
	"context"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/server"
	"slices"
	"strings"
	"time"
)

type Service struct {
	repo              Repository
	quality           Quality
	ReconcileReleased func(context.Context, string, string, gitea.AuthHeaders, []int64) error
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }
func normalize(v string) string           { return strings.ToLower(strings.TrimSpace(v)) }
func validStatus(v string) bool {
	return v == StatusQueued || v == StatusRunning || v == StatusSucceeded || v == StatusFailed || v == StatusBlocked
}
func normalizeTier(tier string) (string, error) {
	if tier == "" {
		return "medium", nil
	}
	if !ValidTier(tier) {
		return "", ErrInvalid
	}
	return tier, nil
}
func (in *CreateInput) Validate() error {
	in.Owner, in.Repo = normalize(in.Owner), normalize(in.Repo)
	in.Title = strings.TrimSpace(in.Title)
	if in.Role == "" || in.Role == "executor" || in.Tier != "" {
		tier, err := normalizeTier(in.Tier)
		if err != nil {
			return err
		}
		in.Tier = tier
	}
	if in.Status == "" {
		in.Status = StatusRunning
	}
	if in.RepoID < 0 || !server.ValidRepoSegment(in.Owner) || !server.ValidRepoSegment(in.Repo) || in.Title == "" || !validStatus(in.Status) || in.DurationMs < 0 || in.ReworkRound < 0 {
		return ErrInvalid
	}
	return nil
}
func (s *Service) Create(ctx context.Context, in CreateInput) (*DispatchRun, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}
	issues := []int64{}
	for _, n := range in.IssueNumbers {
		if n > 0 {
			issues = append(issues, n)
		}
	}
	slices.Sort(issues)
	now := time.Now().UTC()
	if in.Role == "" {
		in.Role = "executor"
	}
	item := &DispatchRun{ReworkRound: in.ReworkRound, PreferredAgent: in.PreferredAgent, ExcludeAgent: in.ExcludeAgent, ReviewVerdict: in.ReviewVerdict, MergeSHA: in.MergeSHA, Effort: in.Effort, RunnerID: in.RunnerID, Branch: in.Branch, PRNumber: in.PRNumber, PRURL: in.PRURL, Stage: in.Stage, Tier: in.Tier, Role: in.Role, RepoID: in.RepoID, Owner: in.Owner, Repo: in.Repo, Title: in.Title, RunKey: in.RunKey, AgentName: in.AgentName, ModelName: in.ModelName, Status: in.Status, PromptMD: in.PromptMD, OutputMD: in.OutputMD, DurationMs: in.DurationMs, StartedAt: in.StartedAt, FinishedAt: in.FinishedAt, IssueNumbers: slices.Compact(issues), CreatedAt: now}
	item.UpdatedAt = now
	if item.StartedAt.IsZero() {
		item.StartedAt = now
	}
	if item.Status != StatusQueued && item.Status != StatusRunning && item.FinishedAt == nil {
		item.FinishedAt = &now
	}
	if err := s.repo.Create(ctx, item); err != nil {
		return nil, err
	}
	return item, nil
}
func (f *ListFilter) Validate() error {
	f.Owner, f.Repo = normalize(f.Owner), normalize(f.Repo)
	if f.RepoID < 0 || f.RepoID == 0 && (!server.ValidRepoSegment(f.Owner) || !server.ValidRepoSegment(f.Repo)) || f.IssueNumber < 0 || (f.Status != "" && f.Status != StatusCancelled && !validStatus(f.Status)) {
		return ErrInvalid
	}
	return nil
}
func (s *Service) List(ctx context.Context, f ListFilter) ([]DispatchRun, error) {
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, f)
}
func (s *Service) Get(ctx context.Context, id int64) (*DispatchRun, error) {
	return s.repo.Get(ctx, id)
}
func (s *Service) Update(ctx context.Context, id int64, in UpdateInput) (*DispatchRun, error) {
	if (in.ReworkRound != nil && *in.ReworkRound < 0) || (in.Status != nil && !validStatus(*in.Status)) || (in.DurationMs != nil && *in.DurationMs < 0) {
		return nil, ErrInvalid
	}
	if in.Tier != nil {
		tier, err := normalizeTier(*in.Tier)
		if err != nil {
			return nil, err
		}
		in.Tier = &tier
	}
	if err := s.repo.Update(ctx, id, in, time.Now().UTC()); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

func (s *Service) CancelDispatch(ctx context.Context, id int64) (*DispatchRun, error) {
	if err := s.repo.Cancel(ctx, id, time.Now().UTC()); err != nil {
		return nil, err
	}
	run, err := s.Get(ctx, id)
	if err == nil && s.ReconcileReleased != nil && len(run.IssueNumbers) > 0 {
		_ = s.ReconcileReleased(ctx, run.Owner, run.Repo, gitea.AuthHeaders{}, run.IssueNumbers)
	}
	return run, err
}

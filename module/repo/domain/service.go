package domain

import (
	"context"
	"errors"
	"fmt"
	"gitea-ext/pkg/gitea"
	"log"
	"sort"
	"strings"
	"sync"
	"time"
)

type repoReconcile struct {
	gate        chan struct{}
	lastSuccess time.Time
}

type Service struct {
	repo       ConfigRepository
	client     GiteaGateway
	mu         sync.Mutex
	reconciles map[string]*repoReconcile
}

func NewService(repo ConfigRepository, gw GiteaGateway) *Service {
	return &Service{repo: repo, client: gw, reconciles: map[string]*repoReconcile{}}
}

func key(o, n string) string                     { return strings.ToLower(o + "/" + n) }
func (s *Service) InvalidateRepo(string, string) {}

func (s *Service) TriggerReconcileAsync(o, n string) {
	if !s.client.HasStaticToken() {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, e := s.ReconcileRepoLabels(ctx, o, n, false, gitea.AuthHeaders{}); e != nil {
			log.Printf("webhook reconciliation: %v", e)
		}
	}()
}

func status(o, n string, c RepoConfig) RepoStatus {
	return RepoStatus{Owner: o, Repo: n, Enabled: c.Enabled, Config: c}
}

func (s *Service) GetRepoStatus(ctx context.Context, owner, repo string) (RepoStatus, error) {
	cfg, ok, err := s.repo.Get(ctx, owner, repo)
	if err != nil {
		return RepoStatus{}, err
	}
	if !ok {
		cfg = &RepoConfig{Owner: owner, Repo: repo}
	}
	return status(owner, repo, *cfg), nil
}

func (s *Service) IsRepoEnabled(ctx context.Context, owner, repo string) (bool, error) {
	st, err := s.GetRepoStatus(ctx, owner, repo)
	return st.Enabled, err
}

func normalizeColor(color string) string { return strings.ToLower(strings.TrimPrefix(color, "#")) }

func (s *Service) ReconcileRepoLabels(ctx context.Context, owner, repo string, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	st, err := s.GetRepoStatus(ctx, owner, repo)
	if err != nil {
		return ReconcileResult{}, err
	}
	return s.ReconcileStatus(ctx, st, force, auth)
}

func (s *Service) ReconcileStatus(ctx context.Context, st RepoStatus, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	owner, repo := st.Owner, st.Repo
	result := ReconcileResult{Enabled: st.Enabled}
	if !st.Enabled || !st.Config.EnableLabelGuard {
		return result, nil
	}
	key := strings.ToLower(owner + "/" + repo)
	s.mu.Lock()
	state := s.reconciles[key]
	if state == nil {
		state = &repoReconcile{gate: make(chan struct{}, 1)}
		s.reconciles[key] = state
	}
	s.mu.Unlock()
	select {
	case state.gate <- struct{}{}:
		defer func() { <-state.gate }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	if !force && time.Since(state.lastSuccess) < time.Minute {
		result.Skipped = true
		return result, nil
	}
	labels, err := s.client.ListLabels(ctx, owner, repo, auth)
	if err != nil {
		return result, err
	}
	byName := make(map[string]gitea.Label, len(labels))
	for _, label := range labels {
		byName[strings.ToLower(label.Name)] = label
	}
	for _, want := range DefaultManagedLabels() {
		label, ok := byName[want.Name]
		if !ok {
			if _, err := s.client.CreateLabel(ctx, owner, repo, want, auth); err != nil {
				return result, err
			}
			result.Created++
		} else if !label.Exclusive || label.IsArchived || label.Name != want.Name || normalizeColor(label.Color) != normalizeColor(want.Color) || label.Description != want.Description {
			if _, err := s.client.EditLabel(ctx, owner, repo, label.ID, want, auth); err != nil {
				return result, err
			}
			result.Updated++
		}
	}
	state.lastSuccess = time.Now()
	return result, nil
}

func (s *Service) ReconcileAllManagedRepos(ctx context.Context) (created, updated int, err error) {

	if !s.client.HasStaticToken() {
		return 0, 0, nil
	}
	auth := gitea.AuthHeaders{}
	var failures []error
	rows, e := s.repo.ListEnabled(ctx)
	if e != nil {
		return 0, 0, e
	}
	for _, r := range rows {
		if !r.EnableLabelGuard {
			continue
		}
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		result, e := s.ReconcileStatus(ctx, status(r.Owner, r.Repo, r), true, auth)
		created += result.Created
		updated += result.Updated
		if e != nil {
			failures = append(failures, fmt.Errorf("%s/%s: %w", r.Owner, r.Repo, e))
		}
	}
	return created, updated, errors.Join(failures...)
}

func item(st RepoStatus) ManagedRepoItem {
	return ManagedRepoItem{Owner: st.Owner, Repo: st.Repo, FullName: st.Owner + "/" + st.Repo, Enabled: st.Enabled, Config: st.Config}
}

func (s *Service) ListManagedRepos(ctx context.Context, a gitea.AuthHeaders) ([]ManagedRepoItem, error) {
	refs, e := s.client.ListAccessibleRepos(ctx, a)
	if e != nil {
		return nil, e
	}
	rows, e := s.repo.List(ctx)
	if e != nil {
		return nil, e
	}
	items := make([]ManagedRepoItem, 0, len(rows))
	seen := map[string]bool{}
	for _, c := range rows {
		seen[key(c.Owner, c.Repo)] = true
		items = append(items, item(status(c.Owner, c.Repo, c)))
	}
	for _, r := range refs {
		k := key(r.Owner, r.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		items = append(items, item(status(r.Owner, r.Name, RepoConfig{Owner: r.Owner, Repo: r.Name})))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].FullName < items[j].FullName })
	return items, nil
}

func (s *Service) SaveConfig(ctx context.Context, c RepoConfig, a gitea.AuthHeaders) (ManagedRepoItem, ReconcileResult, error) {
	for _, p := range []*string{&c.Owner, &c.Repo} {
		*p = strings.ToLower(strings.TrimSpace(*p))
		if *p == "" || *p == "." || *p == ".." || strings.ContainsAny(*p, `/\`) {
			return ManagedRepoItem{}, ReconcileResult{}, errors.New("invalid repository")
		}
	}
	saved, e := s.repo.Upsert(ctx, c)
	if e != nil {
		return ManagedRepoItem{}, ReconcileResult{}, e
	}

	res := ReconcileResult{Enabled: saved.Enabled}
	if saved.Enabled && saved.EnableLabelGuard && s.client.HasStaticToken() {
		res, e = s.ReconcileRepoLabels(ctx, saved.Owner, saved.Repo, true, a)
	}
	// A populated item indicates a committed save even when reconciliation failed.
	return item(status(saved.Owner, saved.Repo, saved)), res, e
}

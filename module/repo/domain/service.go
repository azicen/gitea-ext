package domain

import (
	"context"
	"errors"
	"fmt"
	dagdomain "gitea-ext/module/dag/domain"
	"gitea-ext/pkg/gitea"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type repoReconcile struct {
	running, pendingForce bool
	gate                  chan struct{}
	lastSuccess           time.Time
}

type Service struct {
	repo       ConfigRepository
	client     GiteaGateway
	mu         sync.Mutex
	onSynced   func(owner, repo string)
	reconciles map[string]*repoReconcile
}

func NewService(repo ConfigRepository, gw GiteaGateway) *Service {
	return &Service{repo: repo, client: gw, reconciles: map[string]*repoReconcile{}}
}

func (s *Service) RefreshRepository(ctx context.Context, id int64, o, n string) error {
	_, err := s.statusByID(ctx, id, o, n)
	return err
}
func (s *Service) eventStatus(ctx context.Context, id int64, o, n string) (RepoStatus, error) {
	if id > 0 {
		return s.statusByID(ctx, id, o, n)
	}
	return s.GetRepoStatus(ctx, o, n)
}

func (s *Service) SetOnSynced(fn func(owner, repo string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onSynced = fn
}

// Caller holds s.mu.
func (s *Service) reconcileStateLocked(id int64, owner, repo string) *repoReconcile {
	k := fmt.Sprintf("%d", id)
	if id == 0 {
		k = strings.ToLower(owner + "/" + repo)
	}
	state := s.reconciles[k]
	if state == nil {
		state = &repoReconcile{gate: make(chan struct{}, 1)}
		s.reconciles[k] = state
	}
	return state
}

func (s *Service) SyncIssueStateFromLabelsAsync(id int64, owner, repo string, issueNumber int64, currentState string, labelNames []string) {
	if !s.client.HasStaticToken() || issueNumber <= 0 {
		return
	}
	var hasDone, hasNonDone bool
	for _, name := range labelNames {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "status/done":
			hasDone = true
		case "status/doing", "status/blocked", "status/ready", "status/todo":
			hasNonDone = true
		}
	}
	var targetState string
	switch {
	case strings.EqualFold(strings.TrimSpace(currentState), "open") && hasDone && !hasNonDone:
		targetState = "closed"
	case strings.EqualFold(strings.TrimSpace(currentState), "closed") && hasNonDone && !hasDone:
		targetState = "open"
	default:
		s.TriggerReconcileAsync(owner, repo, true, id)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		st, err := s.eventStatus(ctx, id, owner, repo)
		if err != nil {
			log.Printf("get repo status %s/%s: %v", owner, repo, err)
			return
		}
		if !st.Enabled || !st.Config.EnableLabelGuard {
			return
		}
		if _, err := s.client.EditIssueState(ctx, owner, repo, issueNumber, targetState, gitea.AuthHeaders{}); err != nil {
			log.Printf("edit issue state %s/%s#%d: %v", owner, repo, issueNumber, err)
		}
		s.TriggerReconcileAsync(owner, repo, true, id)
	}()
}

func (s *Service) TriggerReconcileAsync(o, n string, force bool, id int64) {
	if !s.client.HasStaticToken() {
		return
	}
	s.mu.Lock()
	state := s.reconcileStateLocked(id, o, n)
	if state.running {
		if force {
			state.pendingForce = true
		}
		s.mu.Unlock()
		return
	}
	state.running = true
	s.mu.Unlock()
	go func() {
		curForce := force
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			st, err := s.eventStatus(ctx, id, o, n)
			if err == nil {
				_, err = s.ReconcileStatus(ctx, st, curForce, gitea.AuthHeaders{})
			}
			cancel()
			if err != nil {
				log.Printf("label reconciliation %s/%s: %v", o, n, err)
			}
			s.mu.Lock()
			if !state.pendingForce {
				state.running = false
				s.mu.Unlock()
				return
			}
			state.pendingForce = false
			s.mu.Unlock()
			curForce = true
		}
	}()
}

func status(o, n string, c RepoConfig) RepoStatus {
	return RepoStatus{RepoID: c.RepoID, Owner: o, Repo: n, Enabled: c.Enabled, Config: c}
}

func (s *Service) GetRepoStatus(ctx context.Context, owner, repo string) (RepoStatus, error) {
	return s.Resolve(ctx, 0, owner, repo, gitea.AuthHeaders{})
}

type idGateway interface {
	GetRepoByID(context.Context, int64, gitea.AuthHeaders) (gitea.Repository, error)
}

func (s *Service) Resolve(ctx context.Context, id int64, owner, repo string, a gitea.AuthHeaders) (RepoStatus, error) {
	var v gitea.Repository
	var err error
	if id < 0 {
		return RepoStatus{}, errors.New("invalid repository ID")
	}
	if id > 0 {
		gw, ok := s.client.(idGateway)
		if !ok {
			return RepoStatus{}, errors.New("repository ID lookup unavailable")
		}
		v, err = gw.GetRepoByID(ctx, id, a)
	} else {
		v, err = s.client.GetRepo(ctx, owner, repo, a)
	}
	if err != nil {
		return RepoStatus{}, err
	}
	if v.ID <= 0 || id > 0 && v.ID != id {
		return RepoStatus{}, errors.New("invalid repository ID")
	}
	o, n := v.Owner.Username, v.Name
	if o == "" || n == "" {
		o, n, _ = strings.Cut(v.FullName, "/")
	}
	return s.statusByID(ctx, v.ID, o, n)
}

func (s *Service) refreshNames(ctx context.Context, c *RepoConfig, o, n string) error {
	if c.Owner == o && c.Repo == n {
		return nil
	}
	c.Owner, c.Repo = o, n
	return s.repo.UpdateNames(ctx, c.RepoID, o, n)
}

func (s *Service) statusByID(ctx context.Context, id int64, owner, repo string) (RepoStatus, error) {
	if id <= 0 || owner == "" || repo == "" {
		return RepoStatus{}, errors.New("invalid repository")
	}
	cfg, ok, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return RepoStatus{}, err
	}
	if !ok {
		cfg = &RepoConfig{RepoID: id, AutoMerge: true, MaxReworkRounds: 3, MergeStyle: "squash", Owner: owner, Repo: repo}
	}
	if ok {
		if err := s.refreshNames(ctx, cfg, owner, repo); err != nil {
			return RepoStatus{}, err
		}
	}
	return status(owner, repo, *cfg), nil
}

func (s *Service) IsRepoEnabled(ctx context.Context, owner, repo string) (bool, error) {
	st, err := s.GetRepoStatus(ctx, owner, repo)
	return st.Enabled, err
}

func normalizeColor(color string) string { return strings.ToLower(strings.TrimPrefix(color, "#")) }

func (s *Service) ReconcileRepoLabels(ctx context.Context, owner, repo string, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	st, err := s.Resolve(ctx, 0, owner, repo, auth)
	if err != nil {
		return ReconcileResult{}, err
	}
	return s.ReconcileStatus(ctx, st, force, auth)
}

func (s *Service) ReconcileStatus(ctx context.Context, st RepoStatus, force bool, auth gitea.AuthHeaders) (ReconcileResult, error) {
	return s.reconcileStatus(ctx, st, force, auth, nil)
}
func (s *Service) reconcileStatus(ctx context.Context, st RepoStatus, force bool, auth gitea.AuthHeaders, released []int64) (ReconcileResult, error) {
	owner, repo := st.Owner, st.Repo
	result := ReconcileResult{Enabled: st.Enabled}
	if !st.Enabled || !st.Config.EnableLabelGuard {
		return result, nil
	}
	s.mu.Lock()
	state := s.reconcileStateLocked(st.RepoID, owner, repo)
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
	statusLabelIDs := make(map[string]int64)
	for _, want := range DefaultManagedLabels() {
		label, ok := byName[want.Name]
		if !ok {
			if label, err = s.client.CreateLabel(ctx, owner, repo, want, auth); err != nil {
				return result, err
			}
			result.Created++
		} else if !label.Exclusive || label.IsArchived || label.Name != want.Name || normalizeColor(label.Color) != normalizeColor(want.Color) || label.Description != want.Description {
			if label, err = s.client.EditLabel(ctx, owner, repo, label.ID, want, auth); err != nil {
				return result, err
			}
			result.Updated++
		}
		statusLabelIDs[want.Name] = label.ID
	}
	result.Synced, err = s.syncIssueStatusLabels(ctx, owner, repo, statusLabelIDs, auth, released)
	if result.Synced > 0 {
		s.mu.Lock()
		fn := s.onSynced
		s.mu.Unlock()
		if fn != nil {
			fn(owner, repo)
		}
	}
	if err != nil {
		return result, err
	}
	state.lastSuccess = time.Now()
	return result, nil
}

func (s *Service) syncIssueStatusLabels(ctx context.Context, owner, repo string, statusLabelIDs map[string]int64, auth gitea.AuthHeaders, released []int64) (int, error) {
	issues, err := s.client.ListIssues(ctx, owner, repo, auth)
	if err != nil || len(issues) == 0 {
		return 0, err
	}
	indices := make([]int64, 0, len(issues))
	issueByNum := make(map[int64]gitea.Issue, len(issues))
	for _, it := range issues {
		indices = append(indices, it.Number)
		issueByNum[it.Number] = it
	}
	deps, err := s.client.ListDependenciesBatch(ctx, owner, repo, indices, auth)
	if err != nil {
		return 0, err
	}
	a, err := s.client.AllProjectAssignments(ctx, owner, repo, auth)
	if err != nil {
		return 0, err
	}
	synced := 0
	for _, it := range issues {
		names := make([]string, 0, len(it.Labels))
		var current string
		count := 0
		for _, label := range it.Labels {
			names = append(names, label.Name)
			if strings.HasPrefix(strings.ToLower(label.Name), "status/") {
				current = label.Name
				count++
			}
		}
		var validDeps []int64
		for _, dep := range deps[it.Number] {
			if _, ok := issueByNum[dep.Number]; ok {
				validDeps = append(validDeps, dep.Number)
			}
		}
		var col string
		if project, ok := a.PrimaryProject[it.Number]; ok {
			col = a.ByProject[project.ID][it.Number]
		}
		want := "status/" + string(dagdomain.ComputeStatus(it, names, col, validDeps, issueByNum))
		if strings.EqualFold(current, "status/doing") && strings.EqualFold(it.State, "open") && slices.Contains(released, it.Number) {
			want = "status/ready"
		}
		if count == 1 && strings.EqualFold(current, want) {
			continue
		}
		if id := statusLabelIDs[want]; id > 0 {
			if _, err := s.client.AddIssueLabels(ctx, owner, repo, it.Number, []int64{id}, auth); err != nil {
				return synced, fmt.Errorf("sync issue #%d: %w", it.Number, err)
			}
			synced++
		}
	}
	return synced, nil
}

func (s *Service) ReconcileAllManagedRepos(ctx context.Context) (created, updated, synced int, err error) {

	if !s.client.HasStaticToken() {
		return 0, 0, 0, nil
	}
	auth := gitea.AuthHeaders{}
	var failures []error
	rows, e := s.repo.List(ctx)
	if e != nil {
		return 0, 0, 0, e
	}
	for _, r := range rows {
		if !r.Enabled {
			continue
		}
		if ctx.Err() != nil {
			failures = append(failures, ctx.Err())
			break
		}
		st := status(r.Owner, r.Repo, r)
		if _, ok := s.client.(idGateway); ok {
			current, err := s.Resolve(ctx, r.RepoID, "", "", auth)
			if err != nil {
				failures = append(failures, fmt.Errorf("repository %d: %w", r.RepoID, err))
				continue
			}
			st = current
		}
		if !st.Config.EnableLabelGuard {
			continue
		}
		result, e := s.ReconcileStatus(ctx, st, true, auth)
		created += result.Created
		updated += result.Updated
		synced += result.Synced
		if e != nil {
			failures = append(failures, fmt.Errorf("%s/%s: %w", r.Owner, r.Repo, e))
		}
	}
	return created, updated, synced, errors.Join(failures...)
}

func item(st RepoStatus) ManagedRepoItem {
	return ManagedRepoItem{RepoID: st.RepoID, Owner: st.Owner, Repo: st.Repo, FullName: st.Owner + "/" + st.Repo, Enabled: st.Enabled, Config: st.Config}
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
	current := make(map[int64]gitea.RepoRef)
	for _, r := range refs {
		current[r.ID] = r
	}
	seen := map[int64]bool{}
	for _, c := range rows {
		if r, ok := current[c.RepoID]; ok {
			if err := s.refreshNames(ctx, &c, r.Owner, r.Name); err != nil {
				return nil, err
			}
		}
		seen[c.RepoID] = true
		items = append(items, item(status(c.Owner, c.Repo, c)))
	}
	for _, r := range refs {
		k := r.ID
		if seen[k] {
			continue
		}
		seen[k] = true
		items = append(items, item(status(r.Owner, r.Name, RepoConfig{RepoID: r.ID, AutoMerge: true, MaxReworkRounds: 3, MergeStyle: "squash", Owner: r.Owner, Repo: r.Name})))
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
	if err := c.ValidatePolicy(); err != nil {
		return ManagedRepoItem{}, ReconcileResult{}, err
	}
	st, e := s.Resolve(ctx, c.RepoID, c.Owner, c.Repo, a)
	if e != nil {
		return ManagedRepoItem{}, ReconcileResult{}, e
	}
	c.RepoID, c.Owner, c.Repo = st.RepoID, st.Owner, st.Repo
	saved, e := s.repo.Save(ctx, c)
	if e != nil {
		return ManagedRepoItem{}, ReconcileResult{}, e
	}

	res := ReconcileResult{Enabled: saved.Enabled}
	if saved.Enabled && saved.EnableLabelGuard && s.client.HasStaticToken() {
		res, e = s.ReconcileStatus(ctx, status(saved.Owner, saved.Repo, saved), true, a)
	}
	// A populated item indicates a committed save even when reconciliation failed.
	return item(status(saved.Owner, saved.Repo, saved)), res, e
}

var ErrInvalidPolicy = errors.New("invalid merge policy")

func (c *RepoConfig) ValidatePolicy() error {
	if c.MaxReworkRounds == 0 {
		c.MaxReworkRounds = 3
	}
	if c.MergeStyle == "" {
		c.MergeStyle = "squash"
	}
	if c.MaxReworkRounds < 1 || c.MaxReworkRounds > 10 || (c.MergeStyle != "squash" && c.MergeStyle != "merge" && c.MergeStyle != "rebase") {
		return ErrInvalidPolicy
	}
	return nil
}

// ReconcileRepo runs a one-time status sync for an explicit planning request.
// It leaves the repository's automatic label guard settings unchanged.
func (s *Service) ReconcileRepo(ctx context.Context, owner, name string, a gitea.AuthHeaders) error {
	return s.ReconcileReleased(ctx, owner, name, a, nil)
}
func (s *Service) ReconcileReleased(ctx context.Context, owner, name string, a gitea.AuthHeaders, released []int64) error {
	st, err := s.Resolve(ctx, 0, owner, name, a)
	if err != nil {
		return err
	}
	st.Enabled = true
	st.Config.EnableLabelGuard = true
	_, err = s.reconcileStatus(ctx, st, true, a, released)
	return err
}

func (s *Service) ListConfigs(ctx context.Context) ([]RepoConfig, error) { return s.repo.List(ctx) }

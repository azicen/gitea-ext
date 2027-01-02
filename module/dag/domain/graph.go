package domain

import (
	"context"
	"fmt"

	"sort"
	"strings"
	"sync"
	"time"

	"gitea-ext/pkg/gitea"
)

// NodeStatus represents the derived workflow state of an issue node.
type NodeStatus string

const (
	StatusDone    NodeStatus = "done"
	StatusDoing   NodeStatus = "doing"
	StatusBlocked NodeStatus = "blocked"
	StatusReady   NodeStatus = "ready"
	StatusTodo    NodeStatus = "todo"
)

type ProjectRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

func normalizeScope(scope string, id int64) string {
	if scope == "project" && id > 0 {
		return scope
	}
	return "repo"
}

// Node represents a task issue in the DAG.
type Node struct {
	ProjectID        int64      `json:"project_id,omitempty"`
	ProjectTitle     string     `json:"project_title,omitempty"`
	External         bool       `json:"external,omitempty"`
	HiddenUpstream   int        `json:"hidden_upstream,omitempty"`
	HiddenDownstream int        `json:"hidden_downstream,omitempty"`
	ID               int64      `json:"id"`
	Number           int64      `json:"number"`
	Title            string     `json:"title"`
	State            string     `json:"state"`
	Status           NodeStatus `json:"status"`
	HTMLURL          string     `json:"html_url"`
	Milestone        string     `json:"milestone"`
	MilestoneID      int64      `json:"milestone_id,omitempty"`
	Column           string     `json:"column"`
	Labels           []string   `json:"labels"`
	DependsOn        []int64    `json:"depends_on"`
	Blocks           []int64    `json:"blocks"`
	InCycle          bool       `json:"in_cycle,omitempty"`
	UpdatedAt        string     `json:"updated_at,omitempty"`
}

// Edge represents a directed dependency edge: Source must finish before Target.
type Edge struct {
	ID     string `json:"id"`
	Source int64  `json:"source"`
	Target int64  `json:"target"`
}

// Summary aggregates node counts across statuses.
type Summary struct {
	Total   int `json:"total"`
	Done    int `json:"done"`
	Doing   int `json:"doing"`
	Ready   int `json:"ready"`
	Blocked int `json:"blocked"`
	Todo    int `json:"todo"`
}

// Graph is the serialized payload returned by /api/v1/dag.
type Graph struct {
	Scope         string       `json:"scope"`
	ExternalCount int          `json:"external_count"`
	Projects      []ProjectRef `json:"projects"`
	Owner         string       `json:"owner"`
	Repo          string       `json:"repo"`
	Project       int64        `json:"project"`
	PublicURL     string       `json:"public_url"`
	GeneratedAt   time.Time    `json:"generated_at"`
	HasCycle      bool         `json:"has_cycle"`
	CycleNodes    []int64      `json:"cycle_nodes,omitempty"`
	Summary       Summary      `json:"summary"`
	Milestones    []string     `json:"milestones"`
	Nodes         []Node       `json:"nodes"`
	Edges         []Edge       `json:"edges"`
}

// ReadyResponse is returned by /api/v1/ready for AI schedulers.
type ReadyResponse struct {
	Scope       string    `json:"scope"`
	Owner       string    `json:"owner"`
	Repo        string    `json:"repo"`
	Project     int64     `json:"project"`
	GeneratedAt time.Time `json:"generated_at"`
	Count       int       `json:"count"`
	Items       []Node    `json:"items"`
}

// Service fetches Gitea issue graphs, computes statuses/cycles, and caches results in memory.
type Service struct {
	guard  RepoGuard
	client GraphRepository
	ttl    time.Duration

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	graph     *Graph
	expiresAt time.Time
}

// NewService constructs a DAG service backed by the given Gitea client.
func NewService(client GraphRepository, ttl time.Duration, guards ...RepoGuard) *Service {
	var guard RepoGuard
	if len(guards) > 0 {
		guard = guards[0]
	}
	return &Service{guard: guard,
		client: client,
		ttl:    ttl,
		cache:  make(map[string]cacheEntry),
	}
}

// InvalidateRepo clears all cached entries for owner/repo across any project ID.
func (s *Service) InvalidateRepo(owner, repo string) int {
	prefix := strings.ToLower(owner + "/" + repo + "|")
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for k := range s.cache {
		if strings.HasPrefix(k, prefix) {
			delete(s.cache, k)
			removed++
		}
	}
	return removed
}

func cacheKey(owner, repo string, projectID int64, scope string) string {
	return fmt.Sprintf("%s/%s|%d|%s", strings.ToLower(owner), strings.ToLower(repo), projectID, scope)
}

// GetGraph returns the DAG for owner/repo (optionally enriched with project board column info).
// Caching is only used when the server holds a static GITEA_TOKEN, to avoid leaking private data across browser users.
func (s *Service) GetGraph(ctx context.Context, owner, repo string, projectID int64, scope string, refresh bool, auth gitea.AuthHeaders) (*Graph, error) {
	if s.guard != nil && s.client.HasStaticToken() {
		s.guard.TriggerReconcileAsync(owner, repo, false, 0)
	}
	useCache := auth.Authorization == "" && auth.Cookie == "" && s.ttl > 0 && s.client.HasStaticToken()
	scope = normalizeScope(scope, projectID)
	key := cacheKey(owner, repo, projectID, scope)
	if useCache && !refresh {
		s.mu.RLock()
		entry, ok := s.cache[key]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) {
			return entry.graph, nil
		}
	}

	issues, depsMap, a, err := s.client.LoadGraph(ctx, owner, repo, auth)
	if err != nil {
		return nil, err
	}
	g := BuildGraphWithProjects(owner, repo, projectID, scope, s.client.PublicURL(), issues, depsMap, a, time.Now().UTC())
	if useCache {
		s.mu.Lock()
		s.cache[key] = cacheEntry{
			graph:     g,
			expiresAt: time.Now().Add(s.ttl),
		}
		s.mu.Unlock()
	}
	return g, nil
}

// GetReady returns only issues currently eligible to be started in parallel.
func (s *Service) GetReady(ctx context.Context, owner, repo string, projectID int64, scope string, refresh bool, auth gitea.AuthHeaders) (*ReadyResponse, error) {
	g, err := s.GetGraph(ctx, owner, repo, projectID, scope, refresh, auth)
	if err != nil {
		return nil, err
	}
	items := make([]Node, 0)
	for _, n := range g.Nodes {
		if !n.External && n.Status == StatusReady {
			items = append(items, n)
		}
	}
	return &ReadyResponse{
		Scope: g.Scope, Owner: g.Owner,
		Repo:        g.Repo,
		Project:     g.Project,
		GeneratedAt: g.GeneratedAt,
		Count:       len(items),
		Items:       items,
	}, nil
}

// BuildGraph turns raw Gitea issues, dependency lists, and optional project column titles into a DAG.
func BuildGraph(
	owner, repo string,
	projectID int64,
	publicURL string,
	issues []gitea.Issue,
	depsMap map[int64][]gitea.Issue,
	colMap map[int64]string,
	now time.Time,
) *Graph {
	return BuildGraphWithProjects(owner, repo, projectID, "repo", publicURL, issues, depsMap, gitea.ProjectAssignments{ByProject: map[int64]map[int64]string{projectID: colMap}}, now)
}

func BuildGraphWithProjects(owner, repo string, projectID int64, scope, publicURL string, issues []gitea.Issue, depsMap map[int64][]gitea.Issue, a gitea.ProjectAssignments, now time.Time) *Graph {
	scope = normalizeScope(scope, projectID)
	colMap := a.ByProject[projectID]
	projects := make([]ProjectRef, 0, len(a.Projects))
	titles := map[int64]string{}
	for _, p := range a.Projects {
		titles[p.ID] = p.Title
		projects = append(projects, ProjectRef{p.ID, p.Title})
	}
	primary := a.PrimaryProject
	if primary == nil {
		primary = make(map[int64]gitea.Project)
		for id, cols := range a.ByProject {
			for num := range cols {
				if old := primary[num].ID; old == 0 || id < old {
					primary[num] = gitea.Project{ID: id, Title: titles[id]}
				}
			}
		}
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].Number < issues[j].Number })

	issueByNum := make(map[int64]gitea.Issue, len(issues))
	for _, it := range issues {
		issueByNum[it.Number] = it
	}

	blocksMap := make(map[int64][]int64, len(issues))
	dependsOnMap := make(map[int64][]int64, len(issues))
	edges := make([]Edge, 0)
	seenEdge := make(map[string]struct{})

	for _, it := range issues {
		deps := depsMap[it.Number]
		for _, d := range deps {
			// Only include dependencies within the same repository issue set.
			if _, ok := issueByNum[d.Number]; !ok {
				continue
			}
			edgeID := fmt.Sprintf("%d->%d", d.Number, it.Number)
			if _, dup := seenEdge[edgeID]; dup {
				continue
			}
			seenEdge[edgeID] = struct{}{}
			dependsOnMap[it.Number] = append(dependsOnMap[it.Number], d.Number)
			blocksMap[d.Number] = append(blocksMap[d.Number], it.Number)
			edges = append(edges, Edge{
				ID:     edgeID,
				Source: d.Number,
				Target: it.Number,
			})
		}
	}

	for num := range dependsOnMap {
		sort.Slice(dependsOnMap[num], func(i, j int) bool { return dependsOnMap[num][i] < dependsOnMap[num][j] })
	}
	for num := range blocksMap {
		sort.Slice(blocksMap[num], func(i, j int) bool { return blocksMap[num][i] < blocksMap[num][j] })
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Source != edges[j].Source {
			return edges[i].Source < edges[j].Source
		}
		return edges[i].Target < edges[j].Target
	})

	cycleSet := detectCycleNodes(issues, dependsOnMap)
	cycleNodes := make([]int64, 0, len(cycleSet))
	for num := range cycleSet {
		cycleNodes = append(cycleNodes, num)
	}
	sort.Slice(cycleNodes, func(i, j int) bool { return cycleNodes[i] < cycleNodes[j] })

	milestoneSet := make(map[string]struct{})
	nodes := make([]Node, 0, len(issues))
	var summary Summary

	for _, it := range issues {
		labels := make([]string, 0, len(it.Labels))
		for _, lb := range it.Labels {
			labels = append(labels, lb.Name)
		}
		sort.Strings(labels)

		ms := ""
		var msID int64
		if it.Milestone != nil {
			ms = it.Milestone.Title
			msID = it.Milestone.ID
		}

		col := ""
		if colMap != nil {
			col = colMap[it.Number]
		} else if id := primary[it.Number].ID; id > 0 {
			col = a.ByProject[id][it.Number]
		}

		deps := dependsOnMap[it.Number]
		if deps == nil {
			deps = []int64{}
		}
		blocks := blocksMap[it.Number]
		if blocks == nil {
			blocks = []int64{}
		}

		status := ComputeStatus(it, labels, col, deps, issueByNum)
		id := primary[it.Number].ID
		if _, ok := colMap[it.Number]; ok {
			id = projectID
		}
		htmlURL := it.HTMLURL
		if publicURL != "" {
			htmlURL = fmt.Sprintf("%s/%s/%s/issues/%d", strings.TrimRight(publicURL, "/"), owner, repo, it.Number)
		}

		nodes = append(nodes, Node{
			ProjectID: id, ProjectTitle: titles[id], ID: it.Number,
			Number:      it.Number,
			Title:       it.Title,
			State:       it.State,
			Status:      status,
			HTMLURL:     htmlURL,
			Milestone:   ms,
			MilestoneID: msID,
			Column:      col,
			Labels:      labels,
			DependsOn:   deps,
			Blocks:      blocks,
			InCycle:     cycleSet[it.Number],
			UpdatedAt:   it.UpdatedAt,
		})
	}

	// Project only after computing global status and cycles. Keep full adjacency for portals.
	externalCount := 0
	if scope == "project" {
		keep := map[int64]bool{}
		for num := range colMap {
			keep[num] = true
		}
		visible := edges[:0]
		for _, e := range edges {
			_, src := colMap[e.Source]
			_, dst := colMap[e.Target]
			if src || dst {
				visible = append(visible, e)
				keep[e.Source], keep[e.Target] = true, true
			}
		}
		edges = visible
		hidden := func(nums []int64) int {
			count := 0
			for _, num := range nums {
				if !keep[num] {
					count++
				}
			}
			return count
		}
		retained := nodes[:0]
		for _, n := range nodes {
			if !keep[n.Number] {
				continue
			}
			if _, local := colMap[n.Number]; !local {
				externalCount++
				n.External = true
				n.HiddenUpstream = hidden(n.DependsOn)
				n.HiddenDownstream = hidden(n.Blocks)
			}
			retained = append(retained, n)
		}
		nodes = retained
	}
	for _, n := range nodes {
		if n.Milestone != "" {
			milestoneSet[n.Milestone] = struct{}{}
		}
		if n.External {
			continue
		}
		summary.Total++
		switch n.Status {
		case StatusDone:
			summary.Done++
		case StatusDoing:
			summary.Doing++
		case StatusBlocked:
			summary.Blocked++
		case StatusReady:
			summary.Ready++
		default:
			summary.Todo++
		}

	}
	milestones := make([]string, 0, len(milestoneSet))
	for ms := range milestoneSet {
		milestones = append(milestones, ms)
	}
	sort.Strings(milestones)

	return &Graph{Scope: scope, Projects: projects, ExternalCount: externalCount,
		Owner:       owner,
		Repo:        repo,
		Project:     projectID,
		PublicURL:   publicURL,
		GeneratedAt: now,
		HasCycle:    len(cycleNodes) > 0,
		CycleNodes:  cycleNodes,
		Summary:     summary,
		Milestones:  milestones,
		Nodes:       nodes,
		Edges:       edges,
	}
}

func ComputeStatus(it gitea.Issue, labels []string, col string, deps []int64, issueByNum map[int64]gitea.Issue) NodeStatus {
	if strings.EqualFold(strings.TrimSpace(it.State), "closed") {
		return StatusDone
	}
	has := func(name string) bool {
		for _, label := range labels {
			if strings.EqualFold(strings.TrimSpace(label), name) {
				return true
			}
		}
		return false
	}
	if has("status/blocked") {
		return StatusBlocked
	}
	if has("status/doing") {
		return StatusDoing
	}
	if isBlocked(labels, col) {
		return StatusBlocked
	}
	if has("status:doing") || has("doing") || isDoing(col) {
		return StatusDoing
	}
	for _, depNum := range deps {
		if dep, ok := issueByNum[depNum]; ok && !strings.EqualFold(strings.TrimSpace(dep.State), "closed") {
			return StatusTodo
		}
	}
	return StatusReady
}

func isBlocked(labels []string, col string) bool {
	colNorm := strings.ToLower(strings.TrimSpace(col))
	if colNorm == "blocked" || colNorm == "阻塞" {
		return true
	}
	for _, lb := range labels {
		norm := strings.ToLower(strings.TrimSpace(lb))
		if norm == "status:blocked" || norm == "blocked" {
			return true
		}
	}
	return false
}

func isDoing(col string) bool {
	colNorm := strings.ToLower(strings.TrimSpace(col))
	return colNorm == "in progress" || colNorm == "进行中" || colNorm == "doing"
}

// detectCycleNodes returns all issue numbers participating in a dependency cycle.
func detectCycleNodes(issues []gitea.Issue, dependsOn map[int64][]int64) map[int64]bool {
	// 0 = unvisited, 1 = visiting, 2 = visited
	color := make(map[int64]int, len(issues))
	stack := make([]int64, 0, len(issues))
	inCycle := make(map[int64]bool)

	var dfs func(u int64)
	dfs = func(u int64) {
		color[u] = 1
		stack = append(stack, u)
		for _, v := range dependsOn[u] {
			switch color[v] {
			case 0:
				dfs(v)
			case 1:
				for i := len(stack) - 1; i >= 0; i-- {
					inCycle[stack[i]] = true
					if stack[i] == v {
						break
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[u] = 2
	}

	for _, it := range issues {
		if color[it.Number] == 0 {
			dfs(it.Number)
		}
	}
	return inCycle
}

func (s *Service) AddDependency(ctx context.Context, owner, repo string, issueIndex, dependsOn int64, auth gitea.AuthHeaders) error {
	if err := s.client.AddDependency(ctx, owner, repo, issueIndex, dependsOn, auth); err != nil {
		return err
	}
	s.InvalidateRepo(owner, repo)
	if s.guard != nil {
		s.guard.TriggerReconcileAsync(owner, repo, true, 0)
	}
	return nil
}

type RepoGuard interface {
	RefreshRepository(context.Context, int64, string, string) error
	SyncIssueStateFromLabelsAsync(id int64, owner, repo string, issueNumber int64, currentState string, labelNames []string)
	TriggerReconcileAsync(owner, repo string, force bool, id int64)
}

type GraphRepository interface {
	HasStaticToken() bool
	PublicURL() string
	LoadGraph(context.Context, string, string, gitea.AuthHeaders) ([]gitea.Issue, map[int64][]gitea.Issue, gitea.ProjectAssignments, error)
	AddDependency(context.Context, string, string, int64, int64, gitea.AuthHeaders) error
}

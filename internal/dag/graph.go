package dag

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gitea-ext/internal/gitea"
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

// Node represents a task issue in the DAG.
type Node struct {
	ID         int64      `json:"id"`
	Number     int64      `json:"number"`
	Title      string     `json:"title"`
	State      string     `json:"state"`
	Status     NodeStatus `json:"status"`
	HTMLURL    string     `json:"html_url"`
	Milestone  string     `json:"milestone"`
	Column     string     `json:"column"`
	Labels     []string   `json:"labels"`
	DependsOn  []int64    `json:"depends_on"`
	Blocks     []int64    `json:"blocks"`
	InCycle    bool       `json:"in_cycle,omitempty"`
	UpdatedAt  string     `json:"updated_at,omitempty"`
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
	Owner       string    `json:"owner"`
	Repo        string    `json:"repo"`
	Project     int64     `json:"project"`
	PublicURL   string    `json:"public_url"`
	GeneratedAt time.Time `json:"generated_at"`
	HasCycle    bool      `json:"has_cycle"`
	CycleNodes  []int64   `json:"cycle_nodes,omitempty"`
	Summary     Summary   `json:"summary"`
	Milestones  []string  `json:"milestones"`
	Nodes       []Node    `json:"nodes"`
	Edges       []Edge    `json:"edges"`
}

// ReadyResponse is returned by /api/v1/ready for AI schedulers.
type ReadyResponse struct {
	Owner       string    `json:"owner"`
	Repo        string    `json:"repo"`
	Project     int64     `json:"project"`
	GeneratedAt time.Time `json:"generated_at"`
	Count       int       `json:"count"`
	Items       []Node    `json:"items"`
}

// Service fetches Gitea issue graphs, computes statuses/cycles, and caches results in memory.
type Service struct {
	client *gitea.Client
	ttl    time.Duration

	mu    sync.RWMutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	graph     *Graph
	expiresAt time.Time
}

// NewService constructs a DAG service backed by the given Gitea client.
func NewService(client *gitea.Client, ttl time.Duration) *Service {
	return &Service{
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

func cacheKey(owner, repo string, projectID int64) string {
	return fmt.Sprintf("%s/%s|%d", strings.ToLower(owner), strings.ToLower(repo), projectID)
}

// GetGraph returns the DAG for owner/repo (optionally enriched with project board column info).
// Caching is only used when the server holds a static GITEA_TOKEN, to avoid leaking private data across browser users.
func (s *Service) GetGraph(ctx context.Context, owner, repo string, projectID int64, refresh bool, auth gitea.AuthHeaders) (*Graph, error) {
	useCache := s.ttl > 0 && s.client.HasStaticToken()
	key := cacheKey(owner, repo, projectID)
	if useCache && !refresh {
		s.mu.RLock()
		entry, ok := s.cache[key]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) {
			return entry.graph, nil
		}
	}

	issues, err := s.client.ListIssues(ctx, owner, repo, auth)
	if err != nil {
		return nil, err
	}

	indices := make([]int64, 0, len(issues))
	for _, it := range issues {
		indices = append(indices, it.Number)
	}
	depsMap, err := s.client.ListDependenciesBatch(ctx, owner, repo, indices, auth)
	if err != nil {
		return nil, err
	}

	var colMap map[int64]string
	if projectID > 0 {
		colMap, _, err = s.client.ProjectColumnMap(ctx, owner, repo, projectID, auth)
		if err != nil {
			return nil, err
		}
	}

	g := BuildGraph(owner, repo, projectID, s.client.PublicURL(), issues, depsMap, colMap, time.Now().UTC())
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
func (s *Service) GetReady(ctx context.Context, owner, repo string, projectID int64, refresh bool, auth gitea.AuthHeaders) (*ReadyResponse, error) {
	g, err := s.GetGraph(ctx, owner, repo, projectID, refresh, auth)
	if err != nil {
		return nil, err
	}
	items := make([]Node, 0)
	for _, n := range g.Nodes {
		if n.Status == StatusReady {
			items = append(items, n)
		}
	}
	return &ReadyResponse{
		Owner:       g.Owner,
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
		if it.Milestone != nil {
			ms = it.Milestone.Title
			if ms != "" {
				milestoneSet[ms] = struct{}{}
			}
		}

		col := ""
		if colMap != nil {
			col = colMap[it.Number]
		}

		deps := dependsOnMap[it.Number]
		if deps == nil {
			deps = []int64{}
		}
		blocks := blocksMap[it.Number]
		if blocks == nil {
			blocks = []int64{}
		}

		status := computeStatus(it, labels, col, deps, issueByNum)
		summary.Total++
		switch status {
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

		htmlURL := it.HTMLURL
		if htmlURL == "" && publicURL != "" {
			htmlURL = fmt.Sprintf("%s/%s/%s/issues/%d", strings.TrimRight(publicURL, "/"), owner, repo, it.Number)
		}

		nodes = append(nodes, Node{
			ID:        it.Number,
			Number:    it.Number,
			Title:     it.Title,
			State:     it.State,
			Status:    status,
			HTMLURL:   htmlURL,
			Milestone: ms,
			Column:    col,
			Labels:    labels,
			DependsOn: deps,
			Blocks:    blocks,
			InCycle:   cycleSet[it.Number],
			UpdatedAt: it.UpdatedAt,
		})
	}

	milestones := make([]string, 0, len(milestoneSet))
	for ms := range milestoneSet {
		milestones = append(milestones, ms)
	}
	sort.Strings(milestones)

	return &Graph{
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

func computeStatus(it gitea.Issue, labels []string, col string, deps []int64, issueByNum map[int64]gitea.Issue) NodeStatus {
	if strings.EqualFold(it.State, "closed") {
		return StatusDone
	}
	if isBlocked(labels, col) {
		return StatusBlocked
	}
	if isDoing(col) {
		return StatusDoing
	}
	for _, depNum := range deps {
		if dep, ok := issueByNum[depNum]; ok && !strings.EqualFold(dep.State, "closed") {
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

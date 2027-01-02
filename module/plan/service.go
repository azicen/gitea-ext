package plan

import (
	"context"
	"fmt"
	"gitea-ext/pkg/gitea"
	"strconv"
	"strings"
	"sync"
)

type Milestone struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}
type Task struct {
	Key       string   `json:"key"`
	Title     string   `json:"title"`
	Body      string   `json:"body_md"`
	Milestone string   `json:"milestone"`
	Tier      string   `json:"tier"`
	Labels    []string `json:"labels"`
	Depends   []string `json:"depends_on"`
}
type Request struct {
	Dry        bool        `json:"dry_run"`
	Milestones []Milestone `json:"milestones"`
	Tasks      []Task      `json:"tasks"`
}
type Edge struct {
	Key     string `json:"key"`
	Depends string `json:"depends_on"`
}
type Preview struct {
	Milestones []string `json:"milestones_to_create"`
	Create     []string `json:"tasks_to_create"`
	Update     []string `json:"tasks_to_update"`
	Edges      []Edge   `json:"dependencies_to_add"`
}
type Summary struct {
	Milestones int              `json:"milestones_created"`
	Created    int              `json:"issues_created"`
	Updated    int              `json:"issues_updated"`
	Added      int              `json:"dependencies_added"`
	Numbers    map[string]int64 `json:"key_to_issue"`
}
type Invalid string

func (e Invalid) Error() string           { return string(e) }
func invalid(f string, args ...any) error { return Invalid(fmt.Sprintf(f, args...)) }

type Service struct {
	Client    *gitea.Client
	Reconcile func(context.Context, string, string, gitea.AuthHeaders) error
	mu        sync.Mutex
}

func cycle(graph map[string][]string) error {
	active := map[string]int{}
	done := map[string]bool{}
	var path []string
	var visit func(string) error
	visit = func(k string) error {
		if i, ok := active[k]; ok {
			return invalid("dependency cycle: %s", strings.Join(append(path[i:], k), " -> "))
		}
		if done[k] {
			return nil
		}
		active[k] = len(path)
		path = append(path, k)
		for _, d := range graph[k] {
			if err := visit(d); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		delete(active, k)
		done[k] = true
		return nil
	}
	for k := range graph {
		if err := visit(k); err != nil {
			return err
		}
	}
	return nil
}
func (p Request) validate() error {
	if len(p.Tasks) == 0 && len(p.Milestones) == 0 {
		return invalid("empty plan")
	}
	graph := map[string][]string{}
	titles := map[string]bool{}
	for _, m := range p.Milestones {
		if strings.TrimSpace(m.Title) == "" || titles[m.Title] {
			return invalid("empty or duplicate milestone %q", m.Title)
		}
		titles[m.Title] = true
	}
	for i := range p.Tasks {
		t := &p.Tasks[i]
		t.Key = strings.TrimSpace(t.Key)
		t.Title = strings.TrimSpace(t.Title)
		if _, ok := graph[t.Key]; ok || t.Key == "" || strings.HasPrefix(t.Key, "#") || t.Title == "" {
			return invalid("duplicate or invalid task key/title %q", t.Key)
		}
		switch t.Tier {
		case "":
			t.Tier = "medium"
		case "simple", "medium", "hard":
		default:
			return invalid("invalid tier for %s", t.Key)
		}
		for _, l := range t.Labels {
			if strings.TrimSpace(l) == "" || strings.HasPrefix(strings.ToLower(l), "tier/") {
				return invalid("invalid label %q", l)
			}
		}
		graph[t.Key] = t.Depends
	}
	for k, deps := range graph {
		for _, d := range deps {
			if _, ok := graph[d]; !ok && !strings.HasPrefix(d, "#") {
				return invalid("%s: unknown dependency %q", k, d)
			}
		}
	}
	return cycle(graph)
}
func ref(n int64) string { return "#" + strconv.FormatInt(n, 10) }

type change struct {
	issue  gitea.Issue
	edit   bool
	add    []string
	remove []int64
}

func diff(t Task, it gitea.Issue) change {
	milestone := ""
	if it.Milestone != nil {
		milestone = it.Milestone.Title
	}
	c := change{issue: it, edit: it.Title != t.Title || it.Body != t.Body || milestone != t.Milestone}
	tier := "tier/" + t.Tier
	have := map[string]bool{}
	for _, l := range it.Labels {
		name := strings.ToLower(l.Name)
		have[name] = true
		if strings.HasPrefix(name, "tier/") && name != tier {
			c.remove = append(c.remove, l.ID)
		}
	}
	for _, l := range append([]string{tier}, t.Labels...) {
		name := strings.ToLower(l)
		if !have[name] {
			c.add = append(c.add, l)
			have[name] = true
		}
	}
	return c
}
func (s *Service) Apply(ctx context.Context, o, r string, p Request, a gitea.AuthHeaders) (any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	if !p.Dry {
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	client := s.Client
	ms, err := client.ListMilestones(ctx, o, r, a)
	if err != nil {
		return nil, err
	}
	issues, err := client.ListIssues(ctx, o, r, a)
	if err != nil {
		return nil, err
	}
	preview := Preview{[]string{}, []string{}, []string{}, []Edge{}}
	ids := map[string]int64{}
	for _, m := range ms {
		ids[m.Title] = m.ID
	}
	for _, m := range p.Milestones {
		if ids[m.Title] == 0 {
			preview.Milestones = append(preview.Milestones, m.Title)
			ids[m.Title] = -1
		}
	}
	numbers := map[string]int64{}
	aliases := map[string]string{}
	var indices []int64
	for _, it := range issues {
		numbers[ref(it.Number)] = it.Number
		indices = append(indices, it.Number)
	}
	changes := map[string]change{}
	titles := map[string]bool{}
	for _, t := range p.Tasks {
		if t.Milestone != "" && ids[t.Milestone] == 0 {
			return nil, invalid("unknown milestone %q", t.Milestone)
		}
		if titles[t.Title] {
			return nil, invalid("duplicate title %q", t.Title)
		}
		titles[t.Title] = true
		var found gitea.Issue
		for _, it := range issues {
			if it.Title == t.Title || strings.HasPrefix(it.Title, "["+t.Key+"]") {
				if found.Number != 0 || aliases[ref(it.Number)] != "" {
					return nil, invalid("ambiguous issue match for %s", t.Key)
				}
				found = it
			}
		}
		c := diff(t, found)
		changes[t.Key] = c
		numbers[t.Key] = found.Number
		if found.Number == 0 {
			preview.Create = append(preview.Create, t.Key)
		} else {
			aliases[ref(found.Number)] = t.Key
			if c.edit || len(c.add)+len(c.remove) > 0 {
				preview.Update = append(preview.Update, t.Key)
			}
		}
	}
	if err := s.dependencies(ctx, o, r, a, p.Tasks, indices, numbers, aliases, &preview); err != nil {
		return nil, err
	}
	if p.Dry {
		return preview, nil
	}
	labels, err := client.ListLabels(ctx, o, r, a)
	if err != nil {
		return nil, err
	}
	labelIDs := map[string]int64{}
	for _, l := range labels {
		labelIDs[strings.ToLower(l.Name)] = l.ID
	}
	for _, m := range p.Milestones {
		if ids[m.Title] < 0 {
			created, err := client.CreateMilestone(ctx, o, r, m.Title, m.Description, a)
			if err != nil {
				return nil, err
			}
			ids[m.Title] = created.ID
		}
	}
	for _, t := range p.Tasks {
		c := changes[t.Key]
		var add []int64
		for _, name := range c.add {
			key := strings.ToLower(name)
			if labelIDs[key] == 0 {
				l, err := client.CreateLabel(ctx, o, r, gitea.CreateLabelOption{Name: name, Color: "#64748b", Exclusive: strings.HasPrefix(key, "tier/")}, a)
				if err != nil {
					return nil, err
				}
				labelIDs[key] = l.ID
			}
			add = append(add, labelIDs[key])
		}
		in := gitea.IssueInput{Title: t.Title, Body: t.Body, Milestone: ids[t.Milestone]}
		n := c.issue.Number
		if n == 0 {
			in.Labels = add
			it, err := client.CreateIssue(ctx, o, r, in, a)
			if err != nil {
				return nil, err
			}
			numbers[t.Key] = it.Number
			continue
		}
		if c.edit {
			if err := client.UpdateIssue(ctx, o, r, n, in, a); err != nil {
				return nil, err
			}
		}
		for _, id := range c.remove {
			if err := client.RemoveIssueLabel(ctx, o, r, n, id, a); err != nil {
				return nil, err
			}
		}
		if len(add) > 0 {
			if _, err := client.AddIssueLabels(ctx, o, r, n, add, a); err != nil {
				return nil, err
			}
		}
	}
	for _, e := range preview.Edges {
		if err := client.AddIssueDependency(ctx, o, r, numbers[e.Key], numbers[e.Depends], a); err != nil {
			return nil, err
		}
	}
	if err := s.Reconcile(ctx, o, r, a); err != nil {
		return nil, err
	}
	for k := range numbers {
		if strings.HasPrefix(k, "#") {
			delete(numbers, k)
		}
	}
	return Summary{len(preview.Milestones), len(preview.Create), len(preview.Update), len(preview.Edges), numbers}, nil
}

func (s *Service) dependencies(ctx context.Context, o, r string, a gitea.AuthHeaders, tasks []Task, indices []int64, numbers map[string]int64, aliases map[string]string, preview *Preview) error {
	canonical := func(k string) string {
		if alias := aliases[k]; alias != "" {
			return alias
		}
		return k
	}
	graph := map[string][]string{}
	seen := map[Edge]bool{}
	deps, err := s.Client.ListDependenciesBatch(ctx, o, r, indices, a)
	if err != nil {
		return err
	}
	for n, list := range deps {
		k := canonical(ref(n))
		for _, d := range list {
			target := canonical(ref(d.Number))
			graph[k] = append(graph[k], target)
			seen[Edge{k, target}] = true
		}
	}
	for _, t := range tasks {
		for _, d := range t.Depends {
			if _, ok := numbers[d]; !ok {
				return invalid("unknown dependency %q", d)
			}
			e := Edge{t.Key, canonical(d)}
			if !seen[e] {
				seen[e] = true
				preview.Edges = append(preview.Edges, e)
				graph[t.Key] = append(graph[t.Key], e.Depends)
			}
		}
	}
	if err := cycle(graph); err != nil {
		return err
	}
	return nil
}

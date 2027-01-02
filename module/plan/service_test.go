package plan

import (
	"context"
	"encoding/json"
	"gitea-ext/pkg/gitea"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidation(t *testing.T) {
	for _, tasks := range [][]Task{
		{{Title: "A"}}, {{Key: "A"}}, {{Key: "A", Title: "A", Tier: "unknown"}},
		{{Key: "A", Title: "A"}, {Key: "A", Title: "B"}},
		{{Key: "A", Title: "A", Depends: []string{"B"}}},
	} {
		if (Request{Tasks: tasks}).validate() == nil {
			t.Fatal(tasks)
		}
	}
	p := Request{Tasks: []Task{{Key: "A", Title: "A", Depends: []string{"B"}}, {Key: "B", Title: "B", Depends: []string{"A"}}}}
	if err := p.validate(); err == nil || !strings.Contains(err.Error(), "cycle") || !strings.Contains(err.Error(), "B") {
		t.Fatal(err)
	}
}
func TestPreviewApplyRepeat(t *testing.T) {
	label := gitea.Label{ID: 1, Name: "tier/medium"}
	issues := []gitea.Issue{{Number: 1, Title: "[A] old", Labels: []gitea.Label{label}}}
	var deps []gitea.Issue
	var milestones []gitea.Milestone
	writes, syncs := 0, 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enc := json.NewEncoder(w)
		if r.Method != "GET" {
			writes++
		}
		switch r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/repos/o/r/") {
		case "GET milestones":
			enc.Encode(milestones)
		case "GET issues":
			enc.Encode(issues)
		case "GET labels":
			enc.Encode([]gitea.Label{label})
		case "GET issues/1/dependencies":
			enc.Encode([]gitea.Issue{})
		case "GET issues/2/dependencies":
			enc.Encode(deps)
		case "POST milestones":
			milestones = []gitea.Milestone{{ID: 4, Title: "M"}}
			enc.Encode(milestones[0])
		case "PATCH issues/1":
			var in gitea.IssueInput
			json.NewDecoder(r.Body).Decode(&in)
			issues[0].Title = in.Title
			enc.Encode(issues[0])
		case "POST issues":
			var in gitea.IssueInput
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Milestone != 4 || len(in.Labels) != 1 {
				t.Error(in)
			}
			issues = append(issues, gitea.Issue{Number: 2, Title: in.Title, Labels: []gitea.Label{label}, Milestone: &milestones[0]})
			enc.Encode(issues[1])
		case "POST issues/2/dependencies":
			var edge struct{ Index int }
			if json.NewDecoder(r.Body).Decode(&edge) != nil || edge.Index != 1 {
				t.Error(edge)
			}
			deps = issues[:1]
			w.WriteHeader(204)
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	svc := Service{Client: gitea.NewClient(api.URL, "", ""), Reconcile: func(context.Context, string, string, gitea.AuthHeaders) error { syncs++; return nil }}
	p := Request{Dry: true, Milestones: []Milestone{{Title: "M"}}, Tasks: []Task{{Key: "A", Title: "[A] new"}, {Key: "B", Title: "B", Milestone: "M", Depends: []string{"A", "#1"}}}}
	run := func() any {
		v, err := svc.Apply(t.Context(), "o", "r", p, gitea.AuthHeaders{})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := run().(Preview)
	if writes != 0 || syncs != 0 || len(v.Edges) != 1 || len(v.Update) != 1 || len(v.Create) != 1 {
		t.Fatal(v)
	}
	p.Dry = false
	first := run().(Summary)
	second := run().(Summary)
	if writes != 4 || syncs != 2 || first.Numbers["B"] != 2 || second.Added+second.Created+second.Updated+second.Milestones != 0 {
		t.Fatal(first, second, writes)
	}
}

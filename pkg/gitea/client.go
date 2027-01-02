package gitea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultPageSize    = 50
	defaultConcurrency = 8
)

// AuthHeaders carries caller credentials that take precedence over server credentials.
type AuthHeaders struct {
	Cookie        string
	Authorization string
}

// Label represents a Gitea issue label.
type Label struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Exclusive   bool   `json:"exclusive"`
	IsArchived  bool   `json:"is_archived"`
}

// Milestone represents a Gitea milestone attached to an issue.
type Milestone struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

// Issue represents a Gitea issue item returned by REST API v1.
type Issue struct {
	PullRequest *PullRequest `json:"pull_request"`
	Body        string       `json:"body"`
	ID          int64        `json:"id"`
	Number      int64        `json:"number"`
	Title       string       `json:"title"`
	State       string       `json:"state"`
	HTMLURL     string       `json:"html_url"`
	Labels      []Label      `json:"labels"`
	Milestone   *Milestone   `json:"milestone"`
	UpdatedAt   string       `json:"updated_at"`
}

// ProjectColumn represents a column of a Gitea repository project board.
type ProjectColumn struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Color   string `json:"color"`
	Sorting int    `json:"sorting"`
	Default bool   `json:"default"`
}

// Client is a lightweight Gitea REST v1 client built on net/http.
type Client struct {
	baseURL     string
	publicURL   string
	token       string
	cliPath     string
	httpClient  *http.Client
	concurrency int
}

// NewClient constructs a Gitea API client.
func NewClient(baseURL, publicURL, token string) *Client {
	if publicURL == "" {
		publicURL = baseURL
	}
	return &Client{
		baseURL:   strings.TrimRight(baseURL, "/"),
		publicURL: strings.TrimRight(publicURL, "/"),
		token:     strings.TrimSpace(token),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		concurrency: defaultConcurrency,
	}
}

// PublicURL returns the configured public-facing Gitea base URL.
func (c *Client) PublicURL() string {
	return c.publicURL
}

// WithCLIPath enables local read-only requests via the authenticated Gitea CLI (gt)
// when no static GITEA_TOKEN is configured.
func (c *Client) WithCLIPath(path string) *Client {
	c.cliPath = strings.TrimSpace(path)
	return c
}

// HasStaticToken reports whether the client uses a server-side credential (token or CLI).
func (c *Client) HasStaticToken() bool {
	return c.token != "" || c.cliPath != ""
}

// ListIssues fetches all issues (excluding pull requests) for owner/repo.
func (c *Client) ListIssues(ctx context.Context, owner, repo string, auth AuthHeaders) ([]Issue, error) {
	var all []Issue
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("state", "all")
		q.Set("type", "issues")
		q.Set("limit", strconv.Itoa(defaultPageSize))
		q.Set("page", strconv.Itoa(page))

		path := fmt.Sprintf("/api/v1/repos/%s/%s/issues?%s", url.PathEscape(owner), url.PathEscape(repo), q.Encode())
		var batch []Issue
		if err := c.getJSON(ctx, path, auth, &batch); err != nil {
			return nil, fmt.Errorf("list issues page %d: %w", page, err)
		}
		all = append(all, batch...)
		if len(batch) < defaultPageSize {
			break
		}
	}
	return all, nil
}

// ListDependencies fetches the issues that block the given issue index.
func (c *Client) ListDependencies(ctx context.Context, owner, repo string, index int64, auth AuthHeaders) ([]Issue, error) {
	return listPages[Issue](ctx, c, fmt.Sprintf("%s/issues/%d/dependencies?", repoPath(owner, repo), index), auth)
}

// ListDependenciesBatch fetches dependencies for multiple issue numbers concurrently.
func (c *Client) ListDependenciesBatch(ctx context.Context, owner, repo string, indices []int64, auth AuthHeaders) (map[int64][]Issue, error) {
	result := make(map[int64][]Issue, len(indices))
	if len(indices) == 0 {
		return result, nil
	}

	workers := c.concurrency
	if workers <= 0 {
		workers = defaultConcurrency
	}
	if workers > len(indices) {
		workers = len(indices)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int64, len(indices))
	for _, idx := range indices {
		jobs <- idx
	}
	close(jobs)

	var (
		mu       sync.Mutex
		firstErr error
		wg       sync.WaitGroup
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				deps, err := c.ListDependencies(ctx, owner, repo, idx, auth)
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
						cancel()
					}
					mu.Unlock()
					return
				}
				mu.Lock()
				result[idx] = deps
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return result, nil
}

// ProjectColumnMap fetches project board columns and returns a map of issue number -> column title.
func (c *Client) ProjectColumnMap(ctx context.Context, owner, repo string, projectID int64, auth AuthHeaders) (map[int64]string, []ProjectColumn, error) {
	colPath := fmt.Sprintf("/api/v1/repos/%s/%s/projects/%d/columns",
		url.PathEscape(owner), url.PathEscape(repo), projectID)
	var columns []ProjectColumn
	if err := c.getJSON(ctx, colPath, auth, &columns); err != nil {
		return nil, nil, fmt.Errorf("list project %d columns: %w", projectID, err)
	}

	issueCols := make(map[int64]string)
	for _, col := range columns {
		for page := 1; ; page++ {
			q := url.Values{}
			q.Set("limit", strconv.Itoa(defaultPageSize))
			q.Set("page", strconv.Itoa(page))
			path := fmt.Sprintf("/api/v1/repos/%s/%s/projects/%d/columns/%d/issues?%s",
				url.PathEscape(owner), url.PathEscape(repo), projectID, col.ID, q.Encode())
			var items []Issue
			if err := c.getJSON(ctx, path, auth, &items); err != nil {
				return nil, nil, fmt.Errorf("list project column %d issues: %w", col.ID, err)
			}
			for _, it := range items {
				issueCols[it.Number] = col.Title
			}
			if len(items) < defaultPageSize {
				break
			}
		}
	}
	return issueCols, columns, nil
}

func (c *Client) getJSON(ctx context.Context, path string, auth AuthHeaders, out any) error {
	if auth.Authorization == "" && auth.Cookie == "" && c.token == "" && c.cliPath != "" {
		return c.getJSONViaCLI(ctx, path, out)
	}
	return c.doJSON(ctx, http.MethodGet, path, auth, nil, out)
}

func (c *Client) AddDependency(ctx context.Context, owner, repo string, issueIndex, dependsOn int64, auth AuthHeaders) error {
	path := fmt.Sprintf("/api/v1/repos/%s/%s/issues/%d/dependencies", url.PathEscape(owner), url.PathEscape(repo), issueIndex)
	payload, err := json.Marshal(map[string]any{"owner": owner, "repo": repo, "index": dependsOn})
	if err != nil {
		return err
	}
	return c.doJSON(ctx, http.MethodPost, path, auth, bytes.NewReader(payload), nil)
}

func (c *Client) doJSON(ctx context.Context, method, path string, auth AuthHeaders, payload io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth.Authorization != "" {
		req.Header.Set("Authorization", auth.Authorization)
		if auth.Cookie != "" {
			req.Header.Set("Cookie", auth.Cookie)
		}
	} else if c.token != "" {
		req.Header.Set("Authorization", "token "+c.token)
	} else if auth.Cookie != "" {
		req.Header.Set("Cookie", auth.Cookie)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return &APIError{StatusCode: resp.StatusCode, Path: path, Message: msg}
	}
	if out == nil || len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, out)
}

func (c *Client) getJSONViaCLI(ctx context.Context, path string, out any) error {
	rel := strings.TrimPrefix(path, "/api/v1/")
	cmd := exec.CommandContext(ctx, c.cliPath, "api", rel)
	body, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		msg := err.Error()
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			msg = strings.TrimSpace(string(exitErr.Stderr))
			if len(msg) > 200 {
				msg = msg[:200]
			}
		}
		return fmt.Errorf("gt api %s failed: %s", rel, msg)
	}
	if len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, out)
}

// APIError captures non-2xx responses from Gitea.
type APIError struct {
	StatusCode int
	Path       string
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gitea API %s returned HTTP %d: %s", e.Path, e.StatusCode, e.Message)
}

// IsStatus reports whether err wraps an APIError with the specified HTTP status code.
func IsStatus(err error, status int) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == status
	}
	return false
}

type Project struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	State string `json:"state"`
}

func (c *Client) ListProjects(ctx context.Context, owner, repo string, auth AuthHeaders) ([]Project, error) {
	var all []Project
	for page := 1; ; page++ {
		q := url.Values{}
		q.Set("state", "all")

		q.Set("limit", strconv.Itoa(defaultPageSize))
		q.Set("page", strconv.Itoa(page))

		path := fmt.Sprintf("/api/v1/repos/%s/%s/projects?%s", url.PathEscape(owner), url.PathEscape(repo), q.Encode())
		var batch []Project
		if err := c.getJSON(ctx, path, auth, &batch); err != nil {
			return nil, fmt.Errorf("list projects page %d: %w", page, err)
		}
		all = append(all, batch...)
		if len(batch) < defaultPageSize {
			break
		}
	}
	return all, nil
}

type ProjectAssignments struct {
	Projects       []Project
	ByProject      map[int64]map[int64]string
	PrimaryProject map[int64]Project
}

func (c *Client) AllProjectAssignments(ctx context.Context, owner, repo string, auth AuthHeaders) (ProjectAssignments, error) {
	projects, err := c.ListProjects(ctx, owner, repo, auth)
	if IsStatus(err, 403) || IsStatus(err, 404) {
		return ProjectAssignments{}, nil
	}
	if err != nil {
		return ProjectAssignments{}, err
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].ID < projects[j].ID })
	columns := make([]map[int64]string, len(projects))
	errs := make([]error, len(projects))
	var wg sync.WaitGroup
	workers := min(c.concurrency, len(projects))
	for worker := range workers {
		wg.Go(func() {
			for i := worker; i < len(projects); i += workers {
				columns[i], _, errs[i] = c.ProjectColumnMap(ctx, owner, repo, projects[i].ID, auth)
				if errs[i] != nil {
					return
				}
			}
		})
	}
	wg.Wait()
	a := ProjectAssignments{Projects: projects, ByProject: make(map[int64]map[int64]string), PrimaryProject: make(map[int64]Project)}
	for i, p := range projects {
		if errs[i] != nil {
			return ProjectAssignments{}, errs[i]
		}
		a.ByProject[p.ID] = columns[i]
		for num := range columns[i] {
			if _, ok := a.PrimaryProject[num]; !ok {
				a.PrimaryProject[num] = p
			}
		}
	}
	return a, nil
}

type CreateLabelOption struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
	Exclusive   bool   `json:"exclusive"`
	IsArchived  bool   `json:"is_archived"`
}

type RepoRef struct {
	ID                    int64
	Owner, Name, FullName string
}

func repoPath(owner, repo string) string {
	return "/api/v1/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

func (c *Client) ListAccessibleRepos(ctx context.Context, auth AuthHeaders) ([]RepoRef, error) {
	seen := map[string]bool{}
	var repos []RepoRef
	for page := 1; ; page++ {
		var result struct {
			OK   bool
			Data []struct {
				ID       int64
				Name     string
				FullName string `json:"full_name"`
				Owner    struct{ Login, Username string }
			}
		}
		path := fmt.Sprintf("/api/v1/repos/search?limit=%d&page=%d", defaultPageSize, page)
		if err := c.getJSON(ctx, path, auth, &result); err != nil {
			return nil, err
		}
		if !result.OK {
			return nil, errors.New("repository search failed")
		}
		for _, r := range result.Data {
			owner := r.Owner.Login
			if owner == "" {
				owner = r.Owner.Username
			}
			if owner == "" {
				owner, _, _ = strings.Cut(r.FullName, "/")
			}
			if r.Name == "" {
				_, r.Name, _ = strings.Cut(r.FullName, "/")
			}
			r.FullName = owner + "/" + r.Name
			key := strings.ToLower(r.FullName)
			if owner != "" && r.Name != "" && !seen[key] {
				seen[key] = true
				repos = append(repos, RepoRef{ID: r.ID, Owner: owner, Name: r.Name, FullName: r.FullName})
			}
		}
		if len(result.Data) < defaultPageSize {
			sort.Slice(repos, func(i, j int) bool { return repos[i].FullName < repos[j].FullName })
			return repos, nil
		}
	}
}

func (c *Client) ListLabels(ctx context.Context, owner, repo string, auth AuthHeaders) ([]Label, error) {
	var labels []Label
	for page := 1; ; page++ {
		var batch []Label
		path := fmt.Sprintf("%s/labels?limit=%d&page=%d", repoPath(owner, repo), defaultPageSize, page)
		if err := c.getJSON(ctx, path, auth, &batch); err != nil {
			return nil, err
		}
		labels = append(labels, batch...)
		if len(batch) < defaultPageSize {
			return labels, nil
		}
	}
}

func (c *Client) EditIssueState(ctx context.Context, owner, repo string, index int64, state string, auth AuthHeaders) (Issue, error) {
	payload, err := json.Marshal(map[string]string{"state": state})
	if err != nil {
		return Issue{}, err
	}
	var issue Issue
	path := fmt.Sprintf("%s/issues/%d", repoPath(owner, repo), index)
	err = c.doJSON(ctx, http.MethodPatch, path, auth, bytes.NewReader(payload), &issue)
	return issue, err
}

func (c *Client) AddIssueLabels(ctx context.Context, owner, repo string, index int64, labelIDs []int64, auth AuthHeaders) ([]Label, error) {
	payload, err := json.Marshal(map[string][]int64{"labels": labelIDs})
	if err != nil {
		return nil, err
	}
	var labels []Label
	path := fmt.Sprintf("%s/issues/%d/labels", repoPath(owner, repo), index)
	err = c.doJSON(ctx, http.MethodPost, path, auth, bytes.NewReader(payload), &labels)
	return labels, err
}

func (c *Client) CreateLabel(ctx context.Context, owner, repo string, opt CreateLabelOption, auth AuthHeaders) (Label, error) {
	return c.writeLabel(ctx, http.MethodPost, repoPath(owner, repo)+"/labels", opt, auth)
}

func (c *Client) EditLabel(ctx context.Context, owner, repo string, id int64, opt CreateLabelOption, auth AuthHeaders) (Label, error) {
	return c.writeLabel(ctx, http.MethodPatch, fmt.Sprintf("%s/labels/%d", repoPath(owner, repo), id), opt, auth)
}

func (c *Client) writeLabel(ctx context.Context, method, path string, opt CreateLabelOption, auth AuthHeaders) (Label, error) {
	payload, err := json.Marshal(opt)
	if err != nil {
		return Label{}, err
	}
	var label Label
	err = c.doJSON(ctx, method, path, auth, bytes.NewReader(payload), &label)
	return label, err
}

func (c *Client) RemoveIssueLabel(ctx context.Context, owner, repo string, index, labelID int64, auth AuthHeaders) error {
	err := c.doJSON(ctx, http.MethodDelete, fmt.Sprintf("%s/issues/%d/labels/%d", repoPath(owner, repo), index, labelID), auth, nil, nil)
	if IsStatus(err, 404) {
		return nil
	}
	return err
}

type Repository struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Owner    struct {
		Username string `json:"username"`
	} `json:"owner"`
	DefaultBranch string `json:"default_branch"`
	CloneURL      string `json:"clone_url"`
}
type PullRequest struct {
	ID                        int64
	Number                    int64
	Title                     string
	HTMLURL                   string `json:"html_url"`
	State                     string
	Head                      struct{ Ref, SHA string }
	Base                      struct{ Ref string }
	Merged                    bool  `json:"merged"`
	Draft                     bool  `json:"draft"`
	Mergeable                 *bool `json:"mergeable"`
	HeadRef, HeadSHA, BaseRef string
	MergeCommitSHA            string `json:"merge_commit_sha"`
}
type CreatePullRequestOption struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Head  string `json:"head"`
	Base  string `json:"base"`
}

func (c *Client) GetRepo(ctx context.Context, owner, repo string, auth AuthHeaders) (Repository, error) {
	var v Repository
	err := c.getJSON(ctx, repoPath(owner, repo), auth, &v)
	return v, err
}
func (c *Client) FindOpenPullRequest(ctx context.Context, owner, repo, headBranch string, auth AuthHeaders) (*PullRequest, error) {
	var list []PullRequest
	if err := c.getJSON(ctx, repoPath(owner, repo)+"/pulls?state=open&limit=50", auth, &list); err != nil {
		return nil, err
	}
	for i, p := range list {
		if p.Head.Ref == headBranch {
			return &list[i], nil
		}
	}
	return nil, nil
}
func (c *Client) CreatePullRequest(ctx context.Context, owner, repo string, opt CreatePullRequestOption, auth AuthHeaders) (PullRequest, error) {
	var p PullRequest
	b, err := json.Marshal(opt)
	if err == nil {
		err = c.doJSON(ctx, http.MethodPost, repoPath(owner, repo)+"/pulls", auth, bytes.NewReader(b), &p)
	}
	return p, err
}
func (c *Client) CreateIssueComment(ctx context.Context, owner, repo string, index int64, body string, auth AuthHeaders) error {
	b, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return err
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("%s/issues/%d/comments", repoPath(owner, repo), index), auth, bytes.NewReader(b), nil)
}

type User struct {
	ID       int64  `json:"id"`
	Login    string `json:"login"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Type     string `json:"type,omitempty"`
}

func (c *Client) ListUsers(ctx context.Context, auth AuthHeaders) ([]User, error) {
	doGet := func(path string, out any) error {
		return c.getJSON(ctx, path, auth, out)
	}
	var users []User
	if err := doGet("/api/v1/admin/users?limit=100", &users); err != nil {
		var result struct {
			OK   bool
			Data []User
		}
		if searchErr := doGet("/api/v1/users/search?limit=100", &result); searchErr != nil {
			return nil, searchErr
		}
		if !result.OK {
			return nil, fmt.Errorf("gitea user search failed")
		}
		users = result.Data
	}
	for i, u := range users {
		if u.Username == "" {
			users[i].Username = u.Login
		}
	}
	sort.SliceStable(users, func(i, j int) bool {
		bi := strings.EqualFold(users[i].Type, "bot")
		bj := strings.EqualFold(users[j].Type, "bot")
		if bi != bj {
			return bi
		}
		return users[i].Username < users[j].Username
	})
	return users, nil
}

func (c *Client) ListUsersForRepo(ctx context.Context, owner, repo string, auth AuthHeaders) ([]User, error) {
	byName := map[string]User{}
	merge := func(list []User) {
		for _, u := range list {
			if u.Username == "" {
				u.Username = u.Login
			}
			if u.Username == "" {
				continue
			}
			if prev, ok := byName[u.Username]; ok {
				if prev.Type == "" && u.Type != "" {
					prev.Type = u.Type
				}
				if prev.FullName == "" && u.FullName != "" {
					prev.FullName = u.FullName
				}
				byName[u.Username] = prev
				continue
			}
			byName[u.Username] = u
		}
	}
	var lastErr error
	if users, err := c.ListUsers(ctx, auth); err == nil {
		merge(users)
	} else {
		lastErr = err
	}
	if owner != "" && repo != "" {
		var collabs []User
		if err := c.getJSON(ctx, repoPath(owner, repo)+"/collaborators", auth, &collabs); err == nil {
			merge(collabs)
		} else if len(byName) == 0 {
			lastErr = err
		}
	}
	if len(byName) == 0 && lastErr != nil {
		return nil, lastErr
	}
	users := make([]User, 0, len(byName))
	for _, u := range byName {
		users = append(users, u)
	}
	sort.SliceStable(users, func(i, j int) bool {
		bi := strings.EqualFold(users[i].Type, "bot")
		bj := strings.EqualFold(users[j].Type, "bot")
		if bi != bj {
			return bi
		}
		return users[i].Username < users[j].Username
	})
	return users, nil
}

func (c *Client) GetPullRequest(ctx context.Context, owner, repo string, n int64) (PullRequest, error) {
	var p PullRequest
	err := c.getJSON(ctx, fmt.Sprintf("%s/pulls/%d", repoPath(owner, repo), n), AuthHeaders{}, &p)
	p.HeadRef, p.HeadSHA, p.BaseRef = p.Head.Ref, p.Head.SHA, p.Base.Ref
	return p, err
}

type CombinedCommitStatus struct {
	State      string
	TotalCount int `json:"total_count"`
	Statuses   []struct{ Context, State, Description string }
}

func (c *Client) GetCombinedCommitStatus(ctx context.Context, owner, repo, ref string) (CombinedCommitStatus, error) {
	var v CombinedCommitStatus
	err := c.getJSON(ctx, repoPath(owner, repo)+"/commits/"+url.PathEscape(ref)+"/status", AuthHeaders{}, &v)
	return v, err
}

func (c *Client) CreatePullRequestReview(ctx context.Context, owner, repo string, n int64, event, body string) error {
	b, err := json.Marshal(map[string]string{"event": event, "body": body})
	if err != nil {
		return err
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/reviews", repoPath(owner, repo), n), AuthHeaders{}, bytes.NewReader(b), nil)
}

func (c *Client) MergePullRequest(ctx context.Context, owner, repo string, n int64, style, title string) (merged, conflict bool, sha string, err error) {
	b, err := json.Marshal(map[string]any{"Do": style, "merge_title_field": title, "delete_branch_after_merge": true})
	if err != nil {
		return false, false, "", err
	}
	var result struct {
		SHA            string
		MergeCommitSHA string `json:"merge_commit_sha"`
	}
	err = c.doJSON(ctx, http.MethodPost, fmt.Sprintf("%s/pulls/%d/merge", repoPath(owner, repo), n), AuthHeaders{}, bytes.NewReader(b), &result)
	if IsStatus(err, 405) || IsStatus(err, 409) {
		return false, true, "", nil
	}
	if err != nil {
		return false, false, "", err
	}
	sha = result.MergeCommitSHA
	if sha == "" {
		sha = result.SHA
	}
	// Gitea can return 204. A failed SHA lookup must not retry a completed merge.
	if sha == "" {
		if p, e := c.GetPullRequest(ctx, owner, repo, n); e == nil {
			sha = p.MergeCommitSHA
		}
	}
	return true, false, sha, nil
}

func (c *Client) GetRepoByID(ctx context.Context, id int64, auth AuthHeaders) (Repository, error) {
	var v Repository
	err := c.getJSON(ctx, fmt.Sprintf("/api/v1/repositories/%d", id), auth, &v)
	return v, err
}

func listPages[T any](ctx context.Context, c *Client, path string, a AuthHeaders) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		var batch []T
		if err := c.getJSON(ctx, path+fmt.Sprintf("limit=%d&page=%d", defaultPageSize, page), a, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < defaultPageSize {
			return all, nil
		}
	}
}
func (c *Client) ListMilestones(ctx context.Context, o, r string, a AuthHeaders) ([]Milestone, error) {
	return listPages[Milestone](ctx, c, repoPath(o, r)+"/milestones?state=all&", a)
}
func (c *Client) writeResource(ctx context.Context, method, path string, a AuthHeaders, data, out any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return c.doJSON(ctx, method, path, a, bytes.NewReader(b), out)
}
func (c *Client) CreateMilestone(ctx context.Context, o, r, title, description string, a AuthHeaders) (m Milestone, err error) {
	err = c.writeResource(ctx, "POST", repoPath(o, r)+"/milestones", a, map[string]string{"title": title, "description": description}, &m)
	return
}

type IssueInput struct {
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	Milestone int64   `json:"milestone"`
	Labels    []int64 `json:"labels,omitempty"`
}

func (c *Client) CreateIssue(ctx context.Context, o, r string, in IssueInput, a AuthHeaders) (it Issue, err error) {
	err = c.writeResource(ctx, "POST", repoPath(o, r)+"/issues", a, in, &it)
	return
}
func (c *Client) UpdateIssue(ctx context.Context, o, r string, n int64, in IssueInput, a AuthHeaders) error {
	return c.writeResource(ctx, "PATCH", fmt.Sprintf("%s/issues/%d", repoPath(o, r), n), a, in, nil)
}
func (c *Client) AddIssueDependency(ctx context.Context, o, r string, n, dep int64, a AuthHeaders) error {
	return c.AddDependency(ctx, o, r, n, dep, a)
}

func (c *Client) GetUserByToken(ctx context.Context, token string) (User, error) {
	var u User
	if strings.TrimSpace(token) == "" || c.doJSON(ctx, http.MethodGet, "/api/v1/user", AuthHeaders{Authorization: "token " + token}, nil, &u) != nil {
		return User{}, fmt.Errorf("token verification failed")
	}
	if u.Username == "" {
		u.Username = u.Login
	}
	if u.Username == "" {
		return User{}, fmt.Errorf("missing account name")
	}
	return u, nil
}

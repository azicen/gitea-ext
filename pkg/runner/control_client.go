package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"gitea-ext/module/dispatch/domain"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrAgentBusy = domain.ErrAgentBusy

type ControlClient struct {
	base, token string
	client      *http.Client
}

func NewControlClient(base, token string) *ControlClient {
	return &ControlClient{strings.TrimRight(base, "/") + "/api/v1", token, &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *ControlClient) call(ctx context.Context, method, path string, in, out any) error {
	b, e := json.Marshal(in)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, e := c.client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode == 409 {
		return ErrAgentBusy
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("control HTTP %d", res.StatusCode)
	}
	if out != nil && res.StatusCode != 204 {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

type payload = map[string]any

func (c *ControlClient) RegisterRunner(ctx context.Context, id string, caps []domain.RunnerHarness) error {
	return c.call(ctx, "POST", "/runners/register", payload{"runner_id": id, "harnesses": caps}, nil)
}
func (c *ControlClient) HeartbeatRunner(ctx context.Context, id string) error {
	return c.call(ctx, "POST", "/runners/"+url.PathEscape(id)+"/heartbeat", payload{}, nil)
}
func (c *ControlClient) ClaimDispatch(ctx context.Context, id string, harnesses []string, lease int) (*domain.DispatchRun, error) {
	var v *domain.DispatchRun
	e := c.call(ctx, "POST", "/dispatches/claim", domain.ClaimInput{RunnerID: id, Harnesses: harnesses, LeaseSeconds: lease}, &v)
	return v, e
}
func (c *ControlClient) HeartbeatDispatch(ctx context.Context, id int64, runner, stage string, lease int) error {
	return c.call(ctx, "POST", fmt.Sprintf("/dispatches/%d/heartbeat", id), payload{"runner_id": runner, "stage": stage, "lease_seconds": lease}, nil)
}
func (c *ControlClient) UpdateDispatch(ctx context.Context, id int64, patch payload) error {
	return c.call(ctx, "PATCH", fmt.Sprintf("/dispatches/%d", id), patch, nil)
}

func (c *ControlClient) SubmitReview(ctx context.Context, id int64, verdict, summaryMD string, postGiteaReview bool) error {
	return c.call(ctx, "POST", fmt.Sprintf("/dispatches/%d/review", id), payload{"verdict": verdict, "summary_md": summaryMD, "post_gitea_review": postGiteaReview}, nil)
}

func (c *ControlClient) ReportCI(ctx context.Context, id int64, state, logExcerpt string) error {
	return c.call(ctx, "POST", fmt.Sprintf("/dispatches/%d/ci", id), payload{"state": state, "log_excerpt": logExcerpt}, nil)
}

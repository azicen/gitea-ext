package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type CallerIdentity struct {
	Authenticated bool
	IsAdmin       bool
	Username      string
}

func (c *Client) authClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Keep caller probes separate from service credentials and upstream error bodies.
func (c *Client) probe(ctx context.Context, path string, auth AuthHeaders, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return 0, errors.New("invalid authentication request")
	}
	if strings.TrimSpace(auth.Authorization) != "" {
		req.Header.Set("Authorization", auth.Authorization)
	} else if auth.Cookie != "" {
		req.Header.Set("Cookie", auth.Cookie)
	}
	resp, err := c.authClient().Do(req)
	if err != nil {
		return 0, errors.New("Gitea authentication request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 && out != nil && json.NewDecoder(resp.Body).Decode(out) != nil {
		return 0, errors.New("invalid Gitea identity response")
	}
	return resp.StatusCode, nil
}

func unexpectedStatus(code int) error {
	return fmt.Errorf("unexpected Gitea authentication status %d", code)
}

func (c *Client) VerifyCaller(ctx context.Context, auth AuthHeaders) (CallerIdentity, error) {
	var empty CallerIdentity
	if strings.TrimSpace(auth.Authorization) != "" {
		var u struct {
			Login    string `json:"login"`
			Username string `json:"username"`
			IsAdmin  bool   `json:"is_admin"`
		}
		code, err := c.probe(ctx, "/api/v1/user", auth, &u)
		if err != nil {
			return empty, err
		}
		switch code {
		case 200:
			if u.Login == "" {
				u.Login = u.Username
			}
			return CallerIdentity{Authenticated: true, IsAdmin: u.IsAdmin, Username: u.Login}, nil
		case 401, 403:
			return empty, nil
		default:
			return empty, unexpectedStatus(code)
		}
	}
	if strings.TrimSpace(auth.Cookie) == "" {
		return empty, nil
	}
	code, err := c.probe(ctx, "/user/settings", auth, nil)
	if err != nil {
		return empty, err
	}
	switch code {
	case 302, 303, 401, 403:
		return empty, nil
	case 200:
	default:
		return empty, unexpectedStatus(code)
	}
	cookie := AuthHeaders{Cookie: auth.Cookie}
	code, err = c.probe(ctx, "/-/admin", cookie, nil)
	if err == nil && code == http.StatusNotFound {
		code, err = c.probe(ctx, "/admin", cookie, nil)
	}
	if err != nil {
		return empty, err
	}
	switch code {
	case 200:
		return CallerIdentity{Authenticated: true, IsAdmin: true}, nil
	case 403, 404, 302, 303:
		return CallerIdentity{Authenticated: true}, nil
	default:
		return empty, unexpectedStatus(code)
	}
}

func (c *Client) CanAccessRepo(ctx context.Context, owner, repo string, auth AuthHeaders) (bool, error) {
	api := strings.TrimSpace(auth.Authorization) != ""
	path := "/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
	if api {
		path = repoPath(owner, repo)
	}
	code, err := c.probe(ctx, path, auth, nil)
	if err != nil {
		return false, err
	}
	switch code {
	case 200:
		return true, nil
	case 401, 403, 404:
		return false, nil
	}
	if !api && code >= 300 && code < 400 {
		return false, nil
	}
	return false, unexpectedStatus(code)
}

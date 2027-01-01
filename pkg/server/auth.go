package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"gitea-ext/pkg/gitea"
)

type AuthGateway interface {
	VerifyCaller(context.Context, gitea.AuthHeaders) (gitea.CallerIdentity, error)
	CanAccessRepo(context.Context, string, string, gitea.AuthHeaders) (bool, error)
}
type authEntry struct {
	status  int
	err     error
	expires time.Time
}
type Authenticator struct {
	runnerToken string
	gw          AuthGateway
	disableAuth bool
	mu          sync.Mutex
	cache       map[[32]byte]authEntry
}

func NewAuthenticator(gw AuthGateway, disableAuth bool) *Authenticator {
	return &Authenticator{gw: gw, disableAuth: disableAuth, cache: make(map[[32]byte]authEntry)}
}

func (a *Authenticator) check(r *http.Request, scope string, verify func(gitea.AuthHeaders) (int, error)) (int, error) {
	if a.disableAuth {
		return 0, nil
	}
	auth := gitea.AuthHeaders{Authorization: r.Header.Get("Authorization"), Cookie: r.Header.Get("Cookie")}
	// Skip ambiguous delimiter combinations.
	if strings.Contains(auth.Authorization, "|") || strings.Contains(auth.Cookie, "|") || strings.Contains(scope, "|") {
		return verify(auth)
	}
	key := sha256.Sum256([]byte(auth.Authorization + "|" + auth.Cookie + "|" + scope))
	a.mu.Lock()
	entry, found := a.cache[key]
	a.mu.Unlock()
	if found && time.Now().Before(entry.expires) {
		return entry.status, entry.err
	}
	status, err := verify(auth)
	if status == 502 {
		return status, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if len(a.cache) >= 512 {
		for k, v := range a.cache {
			if !now.Before(v.expires) {
				delete(a.cache, k)
			}
		}
		if len(a.cache) >= 512 {
			clear(a.cache)
		}
	}
	a.cache[key] = authEntry{status, err, now.Add(15 * time.Second)}
	return status, err
}

func (a *Authenticator) requireIdentity(r *http.Request, admin bool) (int, error) {
	scope := "login"
	if admin {
		scope = "admin"
	}
	return a.check(r, scope, func(auth gitea.AuthHeaders) (int, error) {
		id, err := a.gw.VerifyCaller(r.Context(), auth)
		if err != nil {
			return 502, errors.New("Gitea identity check failed")
		}
		if !id.Authenticated {
			return 401, errors.New("authentication required")
		}
		if admin && !id.IsAdmin {
			return 403, errors.New("admin access required")
		}
		return 0, nil
	})
}
func (a *Authenticator) RequireAdmin(r *http.Request) (int, error) { return a.requireIdentity(r, true) }
func (a *Authenticator) RequireRepoRead(r *http.Request, owner, repo string) (int, error) {
	return a.check(r, "repo:"+owner+"/"+repo, func(auth gitea.AuthHeaders) (int, error) {
		ok, err := a.gw.CanAccessRepo(r.Context(), owner, repo, auth)
		if err != nil {
			return 502, errors.New("Gitea repository check failed")
		}
		if ok {
			return 0, nil
		}
		if strings.TrimSpace(auth.Authorization) == "" && strings.TrimSpace(auth.Cookie) == "" {
			return 401, errors.New("authentication required")
		}
		return 403, errors.New("repository access required")
	})
}
func (a *Authenticator) RequireRepoWrite(r *http.Request, owner, repo string) (int, error) {
	if status, err := a.requireIdentity(r, false); err != nil {
		return status, err
	}
	return a.RequireRepoRead(r, owner, repo)
}

func (a *Authenticator) SetRunnerToken(token string) { a.runnerToken = token }
func (a *Authenticator) IsRunner(r *http.Request) bool {
	return a.runnerToken != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+a.runnerToken)) == 1
}
func (a *Authenticator) RequireRunner(r *http.Request) (int, error) {
	if a.IsRunner(r) {
		return 0, nil
	}
	return a.RequireAdmin(r)
}
func (a *Authenticator) RequireLogin(r *http.Request) (int, error) {
	return a.requireIdentity(r, false)
}

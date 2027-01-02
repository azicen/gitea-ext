package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gitea-ext/module/dag"
	"gitea-ext/module/dispatch"
	"gitea-ext/module/repo"
	"gitea-ext/module/ruling"
	rulingdomain "gitea-ext/module/ruling/domain"
	"gitea-ext/pkg/config"
	"gitea-ext/pkg/gitea"
	"gitea-ext/pkg/gorm"
	"gitea-ext/pkg/mcp"
	"gitea-ext/pkg/server"
	"gitea-ext/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		flags := flag.NewFlagSet("mcp", flag.ExitOnError)
		host := flags.String("host", "", "Gitea base URL")
		base := flags.String("base-path", "/_ext/dispatch", "extension base path")
		user := flags.String("user", "", "gt account")
		flags.Parse(os.Args[2:])
		u, err := url.Parse(*host)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || flags.NArg() != 0 {
			flags.Usage()
			os.Exit(2)
		}
		cfg := mcp.BridgeConfig{Endpoint: u.JoinPath(*base, "mcp").String(), Host: *host, User: *user}
		if err := mcp.RunBridge(context.Background(), cfg, os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	db, err := gorm.Open(cfg.SQLitePath)
	if err != nil {
		log.Fatal(err)
	}
	defer gorm.Close(db)
	staticFS, err := web.DistFS()
	if err != nil {
		log.Fatalf("load embedded web assets: %v", err)
	}

	giteaClient := gitea.NewClient(cfg.GiteaBaseURL, cfg.GiteaPublicURL, cfg.GiteaToken).
		WithCLIPath(cfg.GiteaCLIPath)
	authenticator := server.NewAuthenticator(giteaClient, cfg.DisableAuth)
	authenticator.SetRunnerToken(cfg.RunnerToken)
	repoMod, err := repo.NewModule(db, giteaClient, cfg, authenticator)
	if err != nil {
		log.Fatal(err)
	}
	dagMod := dag.NewModule(giteaClient, repoMod.Service, cfg, authenticator)

	handler := server.NewHandler(cfg, staticFS)
	repoMod.Controller.Register(handler)
	dagMod.Controller.Register(handler)
	rulingMod := ruling.NewModule(db, authenticator, repoMod.Service)
	if giteaClient.HasStaticToken() {
		rulingMod.Service.SetOnDecided(func(_ context.Context, r rulingdomain.Ruling) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if r.RepoID > 0 {
					st, err := repoMod.Service.Resolve(ctx, r.RepoID, "", "", gitea.AuthHeaders{})
					if err != nil {
						log.Printf("resolve ruling %d: %v", r.ID, err)
						return
					}
					r.Owner, r.Repo = st.Owner, st.Repo
				}
				labels, err := giteaClient.ListLabels(ctx, r.Owner, r.Repo, gitea.AuthHeaders{})
				if err != nil {
					log.Printf("list labels for ruling %d: %v", r.ID, err)
					return
				}
				for _, label := range labels {
					if label.Name != "status/blocked" {
						continue
					}
					for _, n := range r.IssueNumbers {
						if err := giteaClient.RemoveIssueLabel(ctx, r.Owner, r.Repo, n, label.ID, gitea.AuthHeaders{}); err != nil {
							log.Printf("unlock ruling %d issue %d: %v", r.ID, n, err)
						}
					}
					break
				}
				repoMod.Service.TriggerReconcileAsync(r.Owner, r.Repo, true, r.RepoID)
			}()
		})
	}
	dispatchMod := dispatch.NewModule(db, authenticator, repoMod.Service)
	rulingMod.Controller.Register(handler)
	dispatchMod.Service.ConfigureQuality(repoMod.Service, giteaClient)
	dispatchMod.Controller.SetTokenValidator(giteaClient.GetUserByToken)
	dispatchMod.Controller.SetUserLister(giteaClient.ListUsersForRepo)
	dispatchMod.Controller.Register(handler)
	planningAuth := server.NewAuthenticator(giteaClient, false)
	planningAuth.SetRunnerToken(cfg.RunnerToken)
	registerPlanning(handler, planningAuth, giteaClient, repoMod.Service, dagMod.Service, rulingMod.Service, dispatchMod.Service)
	runCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	repoMod.Service.SetOnSynced(func(owner, repo string) {
		dagMod.Service.InvalidateRepo(owner, repo)
		if cfg.GiteaToken != "" {
			go func() {
				if err := dispatchMod.Service.AutoScheduleRepo(runCtx, owner, repo); err != nil {
					log.Printf("schedule: %v", err)
				}
			}()
		}
	})
	if cfg.GiteaToken != "" {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			for {
				if err := dispatchMod.Service.AutoTick(runCtx); err != nil {
					log.Printf("automation: %v", err)
				}
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
		defer func() { <-done }()
	}
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("gitea-ext listening on %s (base_path=%q, gitea=%s, static_token=%v, cli_mode=%v)",
			cfg.ListenAddr, cfg.BasePath, cfg.GiteaBaseURL, cfg.GiteaToken != "", cfg.GiteaCLIPath != "" && cfg.GiteaToken == "")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	if cfg.ReconcileInterval > 0 && cfg.GiteaToken != "" {
		done := make(chan struct{})
		go func() { defer close(done); repoMod.Reconciler.Run(runCtx) }()
		defer func() { <-done }()
	}
	<-runCtx.Done()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}

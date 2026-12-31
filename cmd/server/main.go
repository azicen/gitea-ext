package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gitea-ext/internal/config"
	"gitea-ext/internal/dag"
	"gitea-ext/internal/gitea"
	"gitea-ext/internal/inject"
	"gitea-ext/internal/server"
	"gitea-ext/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "inject" {
		runInjectCLI(os.Args[2:])
		return
	}

	if dir := strings.TrimSpace(os.Getenv("INJECT_CUSTOM_DIR")); dir != "" {
		res, err := inject.Run(dir, strings.TrimSpace(os.Getenv("INJECT_SCRIPT_URL")))
		if err != nil {
			log.Fatalf("inject custom assets: %v", err)
		}
		log.Printf("injected Gitea assets into %s (script_updated=%v, footer_updated=%v)",
			dir, res.ScriptUpdated, res.FooterUpdated)
	}

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	staticFS, err := web.DistFS()
	if err != nil {
		log.Fatalf("load embedded web assets: %v", err)
	}

	giteaClient := gitea.NewClient(cfg.GiteaBaseURL, cfg.GiteaPublicURL, cfg.GiteaToken).
		WithCLIPath(cfg.GiteaCLIPath)
	dagSvc := dag.NewService(giteaClient, cfg.CacheTTL).WithManagedTopic(cfg.ManagedTopic)
	handler := server.NewHandler(cfg, dagSvc, staticFS)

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

	runCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if cfg.ReconcileInterval > 0 && cfg.GiteaToken != "" && cfg.ManagedTopic != "" {
		go func() {
			ticker := time.NewTicker(cfg.ReconcileInterval)
			defer ticker.Stop()
			for {
				ctx, cancel := context.WithTimeout(runCtx, 30*time.Second)
				created, updated, err := dagSvc.ReconcileAllManagedRepos(ctx)
				cancel()
				if created+updated > 0 || err != nil {
					log.Printf("label reconciliation created=%d updated=%d error=%v", created, updated, err)
				}
				select {
				case <-runCtx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	<-runCtx.Done()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}

func runInjectCLI(args []string) {
	fs := flag.NewFlagSet("inject", flag.ExitOnError)
	defaultDir := strings.TrimSpace(os.Getenv("INJECT_CUSTOM_DIR"))
	if defaultDir == "" {
		defaultDir = "/var/lib/gitea/custom"
	}
	defaultURL := strings.TrimSpace(os.Getenv("INJECT_SCRIPT_URL"))
	if defaultURL == "" {
		defaultURL = inject.DefaultScriptURL
	}

	customDir := fs.String("custom-dir", defaultDir, "path to Gitea custom directory")
	scriptURL := fs.String("script-url", defaultURL, "script src URL written to footer.tmpl")
	if err := fs.Parse(args); err != nil {
		log.Fatalf("parse flags: %v", err)
	}

	res, err := inject.Run(*customDir, *scriptURL)
	if err != nil {
		log.Fatalf("inject failed: %v", err)
	}
	log.Printf("inject complete: script=%s (updated=%v), footer=%s (updated=%v)",
		res.ScriptPath, res.ScriptUpdated, res.FooterPath, res.FooterUpdated)
}

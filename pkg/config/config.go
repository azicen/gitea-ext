package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration parsed from environment variables.
type Config struct {
	DisableAuth       bool
	SQLitePath        string
	ManagedTopic      string
	ReconcileInterval time.Duration
	ListenAddr        string
	BasePath          string
	GiteaBaseURL      string
	GiteaPublicURL    string
	GiteaToken        string
	GiteaCLIPath      string
	CacheTTL          time.Duration
	WebhookSecret     string
	DefaultOwner      string
	DefaultRepo       string
	DefaultProject    int64
}

// Load parses configuration from environment variables with sensible defaults.
func Load() (Config, error) {
	cfg := Config{
		SQLitePath:    envOr("SQLITE_PATH", "./data/gitea-ext.db"),
		ListenAddr:    envOr("LISTEN_ADDR", ":8080"),
		BasePath:      normalizeBasePath(envOr("BASE_PATH", "/_ext/dag")),
		GiteaBaseURL:  strings.TrimRight(envOr("GITEA_BASE_URL", "http://gitea:3000"), "/"),
		GiteaToken:    strings.TrimSpace(os.Getenv("GITEA_TOKEN")),
		GiteaCLIPath:  strings.TrimSpace(os.Getenv("GITEA_CLI_PATH")),
		WebhookSecret: strings.TrimSpace(os.Getenv("WEBHOOK_SECRET")),
		DefaultOwner:  strings.TrimSpace(os.Getenv("DEFAULT_OWNER")),
		DefaultRepo:   strings.TrimSpace(os.Getenv("DEFAULT_REPO")),
	}

	switch strings.ToLower(os.Getenv("DISABLE_AUTH")) {
	case "1", "true", "yes":
		cfg.DisableAuth = true
	}
	topic, set := os.LookupEnv("MANAGED_TOPIC")
	if !set {
		topic = "activitynetworkdiagram"
	}
	cfg.ManagedTopic = strings.ToLower(strings.TrimSpace(topic))
	seconds, err := strconv.ParseUint(envOr("RECONCILE_INTERVAL_SECONDS", "300"), 10, 64)
	if err != nil || seconds > uint64((1<<63-1)/time.Second) {
		return Config{}, errors.New("RECONCILE_INTERVAL_SECONDS must be a non-negative integer within duration range")
	}
	cfg.ReconcileInterval = time.Duration(seconds) * time.Second

	publicURL := strings.TrimSpace(os.Getenv("GITEA_PUBLIC_URL"))
	if publicURL == "" {
		publicURL = cfg.GiteaBaseURL
	}
	cfg.GiteaPublicURL = strings.TrimRight(publicURL, "/")

	ttlSeconds := 30
	if raw := strings.TrimSpace(os.Getenv("CACHE_TTL_SECONDS")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return Config{}, errors.New("CACHE_TTL_SECONDS must be a non-negative integer")
		}
		ttlSeconds = n
	}
	cfg.CacheTTL = time.Duration(ttlSeconds) * time.Second

	if raw := strings.TrimSpace(os.Getenv("DEFAULT_PROJECT")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return Config{}, errors.New("DEFAULT_PROJECT must be a positive integer")
		}
		cfg.DefaultProject = id
	}

	if cfg.GiteaBaseURL == "" {
		return Config{}, errors.New("GITEA_BASE_URL must not be empty")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func normalizeBasePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return strings.TrimRight(p, "/")
}

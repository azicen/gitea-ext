package config

import (
	"os"
	"testing"
	"time"
)

func TestManagedConfig(t *testing.T) {
	t.Setenv("MANAGED_TOPIC", "")
	os.Unsetenv("MANAGED_TOPIC")
	t.Setenv("DEFAULT_PROJECT", "")
	t.Setenv("CACHE_TTL_SECONDS", "")
	t.Setenv("RECONCILE_INTERVAL_SECONDS", "")
	cfg, err := Load()
	if err != nil || cfg.ManagedTopic != "activitynetworkdiagram" || cfg.ReconcileInterval != 5*time.Minute {
		t.Fatal(err, "defaults")
	}
	t.Setenv("MANAGED_TOPIC", " Team ")
	t.Setenv("RECONCILE_INTERVAL_SECONDS", "0")
	cfg, err = Load()
	if err != nil || cfg.ManagedTopic != "team" || cfg.ReconcileInterval != 0 {
		t.Fatal(err, "override")
	}
	for _, bad := range []string{"-1", "1.5", "999999999999"} {
		t.Setenv("RECONCILE_INTERVAL_SECONDS", bad)
		if _, err := Load(); err == nil {
			t.Error(bad)
		}
	}
}

func TestSQLitePath(t *testing.T) {
	for raw, want := range map[string]string{" ": "./data/gitea-ext.db", " demo.db ": "demo.db"} {
		t.Setenv("SQLITE_PATH", raw)
		cfg, e := Load()
		if e != nil || cfg.SQLitePath != want {
			t.Fatal(cfg.SQLitePath, e)
		}
	}
}

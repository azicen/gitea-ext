package migration

import (
	"bytes"
	"database/sql"
	"log/slog"
	"testing"

	_ "github.com/glebarez/go-sqlite"
)

func TestUpExistingDatabase(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE repo_configs (
owner text, repo text, enabled numeric, enable_dag numeric,
enable_rulings numeric, enable_dispatches numeric, enable_label_guard numeric, updated_at datetime
);
CREATE UNIQUE INDEX idx_repo_configs_owner_repo ON repo_configs(owner, repo);
INSERT INTO repo_configs(owner,repo,enabled) VALUES ('alice','demo',1);`)
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	previous := slog.Default()
	defer slog.SetDefault(previous)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	for _, count := range []string{`"count":1}`, `"count":0}`} {
		logs.Reset()
		if err := Up(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(logs.Bytes(), []byte(count)) {
			t.Fatalf("expected %s in %s", count, logs.String())
		}
	}
	var enabled int
	if err := db.QueryRow("SELECT enabled FROM repo_configs WHERE owner='alice' AND repo='demo'").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("enabled=%d, err=%v", enabled, err)
	}
}

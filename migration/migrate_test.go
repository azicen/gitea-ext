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
	for _, count := range []string{`"count":4}`, `"count":0}`} {
		logs.Reset()
		if err := Up(t.Context(), db); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(logs.Bytes(), []byte(count)) {
			t.Fatalf("expected %s in %s", count, logs.String())
		}
	}
	var enabled int
	_, err = db.Exec(`PRAGMA foreign_keys=ON;
INSERT INTO rulings(owner,repo,seq,code,title,category,status,created_at) VALUES('alice','demo',1,'R1','test','needs_user','pending',CURRENT_TIMESTAMP);
INSERT INTO ruling_issues VALUES(1,1);
INSERT INTO ruling_amendments(ruling_id,body_md,created_at) VALUES(1,'test',CURRENT_TIMESTAMP);
INSERT INTO dispatch_runs(owner,repo,title,started_at,created_at,updated_at) VALUES('alice','demo','test',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
INSERT INTO dispatch_issues VALUES(1,1);
DELETE FROM rulings;
DELETE FROM dispatch_runs;`)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"ruling_issues", "ruling_amendments", "dispatch_issues"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, count, err)
		}
	}
	if err := db.QueryRow("SELECT enabled FROM repo_configs WHERE owner='alice' AND repo='demo'").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("enabled=%d, err=%v", enabled, err)
	}
}

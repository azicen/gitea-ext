package migration

import (
	"bytes"
	"database/sql"
	"log/slog"
	"testing"

	_ "github.com/glebarez/go-sqlite"
)

func TestUpFreshDatabase(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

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

	_, err = db.Exec(`PRAGMA foreign_keys=ON;
INSERT INTO repo_configs(repo_id,owner,repo,enabled) VALUES(42,'alice','demo',1);
INSERT INTO rulings(repo_id,owner,repo,seq,code,title,category,status,created_at) VALUES(42,'alice','demo',1,'R1','test','needs_user','pending',CURRENT_TIMESTAMP);
INSERT INTO ruling_issues VALUES(1,1);
INSERT INTO ruling_amendments(ruling_id,body_md,created_at) VALUES(1,'test',CURRENT_TIMESTAMP);
INSERT INTO dispatch_runs(repo_id,owner,repo,title,started_at,created_at,updated_at) VALUES(42,'alice','demo','test',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
INSERT INTO dispatch_issues VALUES(1,1);
INSERT INTO agent_runners(runner_id,harnesses_json,last_heartbeat_at,created_at,updated_at) VALUES('r1','[]',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
INSERT INTO agents(name,gitea_username,harness) VALUES('gpt','gpt','codex');
INSERT INTO gitea_account_tokens(username,token) VALUES('bot','sample');
DELETE FROM rulings;
DELETE FROM dispatch_runs;`)
	if err != nil {
		t.Fatal(err)
	}
	var value string
	if err := db.QueryRow("SELECT token FROM gitea_account_tokens WHERE username='bot' AND updated_at IS NOT NULL").Scan(&value); err != nil || value != "sample" {
		t.Fatal("account token round trip failed", err)
	}
	for _, table := range []string{"ruling_issues", "ruling_amendments", "dispatch_issues"} {
		var count int
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatal(table, count, err)
		}
	}
}

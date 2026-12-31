package gorm

import (
	"path/filepath"
	"testing"

	"gitea-ext/module/repo/infras"
)

func TestOpenMigrates(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer Close(db)
	for _, table := range []string{"repo_configs", "sys_db_version"} {
		if !db.Migrator().HasTable(table) {
			t.Fatalf("missing table %s", table)
		}
	}
	row := infras.RepoConfigModel{Owner: "alice", Repo: "demo", Enabled: true}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	var got infras.RepoConfigModel
	if err := db.Where("owner = ? AND repo = ?", row.Owner, row.Repo).Take(&got).Error; err != nil || !got.Enabled {
		t.Fatalf("read config: %+v, err=%v", got, err)
	}
}

func TestOpen(t *testing.T) {
	for _, path := range []string{":memory:", filepath.Join(t.TempDir(), "data", "demo.db")} {
		db, e := Open(path)
		if e != nil {
			t.Fatal(e)
		}
		for k, v := range map[string]int{"foreign_keys": 1, "busy_timeout": 5000} {
			var n int
			if e = db.Raw("PRAGMA " + k).Scan(&n).Error; e != nil || n != v {
				t.Fatal(k, n, e)
			}
		}
		if e = Close(db); e != nil {
			t.Fatal(e)
		}
	}
}

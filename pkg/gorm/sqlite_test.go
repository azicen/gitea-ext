package gorm

import (
	"path/filepath"
	"testing"
)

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

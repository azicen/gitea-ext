package gorm

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"gitea-ext/migration"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func Open(path string) (*gorm.DB, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file::memory:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(1)
	for _, stmt := range []string{"PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", "PRAGMA busy_timeout=5000"} {
		if err = db.Exec(stmt).Error; err != nil {
			pool.Close()
			return nil, err
		}
	}
	if err := migration.Up(context.Background(), pool); err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}

func Close(db *gorm.DB) error {
	pool, e := db.DB()
	if e != nil {
		return e
	}
	return pool.Close()
}

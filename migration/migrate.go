package migration

import (
	"context"
	"database/sql"
	"log/slog"

	"gitea-ext/migration/sqlite"

	"github.com/pressly/goose/v3"
)

// Up applies pending migrations. Provider.Close would close the caller's pool.
func Up(ctx context.Context, db *sql.DB) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, sqlite.FS,
		goose.WithSlog(slog.Default()), goose.WithTableName("sys_db_version"))
	if err != nil {
		return err
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "SQLite migrations complete", "count", len(results))
	return nil
}

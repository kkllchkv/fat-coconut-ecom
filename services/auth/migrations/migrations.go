// Package migrations хранит SQL-миграции внутри программы и применяет их.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"

	_ "github.com/jackc/pgx/v5/stdlib" // регистрирует драйвер "pgx" для database/sql
	"github.com/pressly/goose/v3"
)

// Строка ниже это команда компилятору: положить все .sql внутрь собранной программы.
//
//go:embed *.sql
var files embed.FS

// Up применяет только те миграции, которых ещё нет в базе.
func Up(ctx context.Context, databaseURL string) error {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("подключение к базе: %w", err)
	}
	defer db.Close()

	provider, err := goose.NewProvider(goose.DialectPostgres, db, files)
	if err != nil {
		return fmt.Errorf("чтение миграций: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("применение миграций: %w", err)
	}
	for _, r := range results {
		slog.Info("миграция применена", "file", r.Source.Path)
	}
	slog.Info("миграции готовы", "applied", len(results))
	return nil
}

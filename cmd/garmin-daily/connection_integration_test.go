//go:build integration

package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func setCLIEnv(t *testing.T, conn *pgx.Conn, schema string) {
	t.Helper()
	cfg := conn.Config()
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid integration database URL")
	}
	t.Setenv("DB_HOST", cfg.Host)
	t.Setenv("DB_PORT", strconv.Itoa(int(cfg.Port)))
	t.Setenv("DB_NAME", cfg.Database)
	t.Setenv("DB_USER", cfg.User)
	t.Setenv("DB_PASSWORD", cfg.Password)
	t.Setenv("DB_SSLMODE", u.Query().Get("sslmode"))
	t.Setenv("PGOPTIONS", "-c search_path="+schema)
	t.Setenv("GARMIN_API_KEY", "synthetic-key")
}

func TestIntegrationCLIConnection(t *testing.T) {
	conn, _, schema := migrationTestDatabase(t)
	setCLIEnv(t, conn, schema)
	t.Setenv("DATABASE_URL", "postgres://127.0.0.1:1/unused")
	t.Setenv("PGSSLMODE", "require")
	ctx := context.Background()
	t.Run("bad password", func(t *testing.T) {
		t.Setenv("DB_PASSWORD", "intentionally-wrong-password")
		err := run(ctx, []string{"migrate"}, os.Getenv, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "PostgreSQL connect failed") {
			t.Fatalf("expected connection error, got %v", err)
		}
		if strings.Contains(err.Error(), "intentionally-wrong-password") {
			t.Fatal("connection error exposed the password")
		}
		var count int
		if err := conn.QueryRow(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema=$1", schema).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed connection changed schema: count=%d error=%v", count, err)
		}
	})
	if err := run(ctx, []string{"migrate"}, os.Getenv, io.Discard); err != nil {
		t.Fatal(err)
	}
	assertMigrationRows(t, conn, schema, len(migrations))
}

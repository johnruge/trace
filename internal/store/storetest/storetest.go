// Package storetest gives each test its own empty, migrated database.
package storetest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/store"
)

// New returns a pool connected as trace_app, the same role production uses, so
// a missing GRANT fails here. It needs the throwaway server from
// compose.test.yaml; without it the test is skipped, except in `make test`,
// which sets TEST_REQUIRE_DB.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_ADMIN_URL")
	if admin == "" {
		if os.Getenv("TEST_REQUIRE_DB") != "" {
			t.Fatal("TEST_DATABASE_ADMIN_URL is not set")
		}
		t.Skip("no test database; run `make test`")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	name := "test_" + rand.Text()
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+quoted+" OWNER trace_owner"); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, "DROP DATABASE "+quoted+" WITH (FORCE)")
		_ = conn.Close(ctx)
	})
	if err := store.Migrate(ctx, as(t, admin, "trace_owner", name)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pool, err := store.Open(ctx, as(t, admin, "trace_app", name))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func as(t *testing.T, admin, role, db string) string {
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password() // the throwaway server uses one password for all roles
	u.User = url.UserPassword(role, pw)
	u.Path = "/" + db
	return u.String()
}

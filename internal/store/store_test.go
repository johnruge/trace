package store_test

import (
	"os"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/store"
	"github.com/johnruge/trace/internal/store/storetest"
)

func TestMigrateRefusesASuperuser(t *testing.T) {
	storetest.New(t) // skips or fails if there is no test database
	err := store.Migrate(t.Context(), os.Getenv("TEST_DATABASE_ADMIN_URL"))
	if err == nil || !strings.Contains(err.Error(), "superuser") {
		t.Errorf("got %v, want a refusal", err)
	}
}

func TestBadAddressDoesNotLeakThePassword(t *testing.T) {
	const address = "postgres://trace_app:hunter-two@db:notaport/trace"
	if _, err := store.Open(t.Context(), address); err == nil || strings.Contains(err.Error(), "hunter-two") {
		t.Errorf("open: %v", err)
	}
	if err := store.Migrate(t.Context(), address); err == nil || strings.Contains(err.Error(), "hunter-two") {
		t.Errorf("migrate: %v", err)
	}
}

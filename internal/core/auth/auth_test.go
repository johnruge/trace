package auth_test

import (
	"crypto/rand"
	"testing"

	"github.com/johnruge/trace/internal/core/auth"
	"github.com/johnruge/trace/internal/store/storetest"
)

func TestChangingThePasswordEndsSessions(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	start := func(password string) *auth.Auth {
		hash, err := auth.HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		a, err := auth.New(db, hash)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first := rand.Text()
	before := start(first)
	token, err := before.Login(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := before.Valid(t.Context(), token); err != nil || !ok {
		t.Fatalf("before the change: %v %v", ok, err)
	}
	if ok, err := start(rand.Text()).Valid(t.Context(), token); err != nil || ok {
		t.Errorf("after the change: got %v %v, want a dead session", ok, err)
	}
}

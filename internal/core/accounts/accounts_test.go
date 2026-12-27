package accounts

import (
	"errors"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/store/storetest"
)

func TestQuestions(t *testing.T) {
	t.Parallel()
	a := &Accounts{DB: storetest.New(t)}
	ctx := t.Context()
	mine, key, err := a.Create(ctx)
	if err != nil || len(key) < 50 {
		t.Fatalf("key %q, %v", key, err)
	}
	other, _, err := a.Create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check := func(when, want string) {
		t.Helper()
		all, err := a.Questions(ctx, mine.ID)
		var got []string
		for _, q := range all {
			got = append(got, q.Q)
		}
		if err != nil || strings.Join(got, ", ") != want {
			t.Errorf("%s: got %v, %v; want %s", when, got, err, want)
		}
	}
	for _, q := range []string{"first", "second", "third", "first"} { // asked again: moves up
		if err := a.Remember(ctx, mine.ID, q); err != nil {
			t.Fatal(err)
		}
	}
	check("asked", "first, third, second")
	all, _ := a.Questions(ctx, mine.ID)
	second := all[2].ID

	// Another account can't change or delete them.
	if err := errors.Join(a.Pin(ctx, other.ID, second, true), a.Forget(ctx, other.ID, second), a.ForgetAll(ctx, other.ID)); err != nil {
		t.Fatal(err)
	}
	check("after another account tried", "first, third, second")

	if err := a.Pin(ctx, mine.ID, second, true); err != nil {
		t.Fatal(err)
	}
	check("pinned", "second, first, third")
	if _, err := a.DB.Exec(ctx, `UPDATE questions SET asked_at = asked_at - interval '31 days'`); err != nil {
		t.Fatal(err)
	}
	check("a month later", "second")

	if err := a.Delete(ctx, mine.ID); err != nil {
		t.Fatal(err)
	}
	check("deleted account", "")
	if _, err := a.ByKey(ctx, key); !errors.Is(err, ErrWrongKey) {
		t.Errorf("a deleted account's key: %v", err)
	}
}

func TestKeysAreNotStored(t *testing.T) {
	t.Parallel()
	a := &Accounts{DB: storetest.New(t)}
	acc, key, err := a.Create(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.Login(t.Context(), acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	err = a.DB.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM accounts x WHERE x::text LIKE '%' || $1 || '%')
		OR EXISTS (SELECT 1 FROM sessions s WHERE s::text LIKE '%' || $2 || '%')`, key, token).Scan(&found)
	if err != nil || found {
		t.Errorf("found a secret in the database: %v, %v", found, err)
	}
}

package answers

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/store/storetest"
)

func TestAsking(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	api := &API{DB: db, Log: slog.New(slog.DiscardHandler), Model: "m"}
	call := func(method, path, body string, status int, contains string) {
		t.Helper()
		mux := http.NewServeMux()
		api.Routes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Errorf("%s %s %s: got %d %s, want %d with %s", method, path, body, w.Code, w.Body, status, contains)
		}
	}
	question := func(q string) string { return fmt.Sprintf(`{"question":%q}`, q) }

	call("GET", "/api/runs", "", 200, `{"runs":[]}`)
	for _, bad := range []string{question("  "), question(strings.Repeat("é", 501)), `{"question":"a\u0000b"}`} {
		call("POST", "/api/runs", bad, 422, "bad_question")
	}
	call("POST", "/api/runs", `{"question":"Why?","about":"`+strings.Repeat("x", 21)+`"}`, 422, "bad_question")
	call("POST", "/api/runs", "nonsense", 400, "bad_request")
	call("POST", "/api/runs", question(" Why did DEMO fall? "), 201, `{"id":1}`)
	call("GET", "/api/runs/1/answer", "", 404, "not_found")
	call("GET", "/api/runs/x/answer", "", 404, "not_found")
	call("POST", "/api/runs", `{"question":"And then?","follows":1}`, 422, "bad_follow_up")
	call("POST", "/api/runs", `{"question":"And then?","follows":99}`, 422, "bad_follow_up")

	work(t, db, &fake{})
	call("GET", "/api/runs/1/answer", "", 200, `"Demand fell"`)
	call("POST", "/api/runs", `{"question":"And then?","follows":1}`, 201, `{"id":2}`)
	call("GET", "/api/runs", "", 200, `{"runs":[{"id":2,"question":"And then?","status":"queued","follows":1},{"id":1,"question":"Why did DEMO fall?","status":"done","follows":null}]}`)
	for range 4 {
		add(t, db, "Why?", nil)
	}
	call("POST", "/api/runs", question("One too many?"), 429, "busy")

	// Stopped just as its answer was being saved.
	if _, err := db.Exec(t.Context(), `UPDATE runs SET status = 'stopped' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	call("GET", "/api/runs/1/answer", "", 404, "not_found")

	call("GET", "/api/model", "", 200, `{"name":"m","standIn":false}`)
	api.Model = ""
	call("POST", "/api/runs", question("Why did DEMO fall?"), 409, "no_model")
	db.Close()
	api.Model = "m"
	for _, r := range [][2]string{{"GET", "/api/runs"}, {"GET", "/api/runs/1/answer"}, {"POST", "/api/runs"}} {
		call(r[0], r[1], question("Why?"), 500, `"internal"`)
	}
}

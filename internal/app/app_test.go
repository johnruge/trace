package app

import "testing"

func TestParseOrigin(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://trace.example": true, "http://localhost:8080": true, "http://127.0.0.1:8080": true,
		"http://trace.example": false, "trace.example": false, "https://trace.example/path": false, "http://localhost.evil.example": false,
	} {
		if _, err := parseOrigin(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestMissingSettingsAreAllReported(t *testing.T) {
	for _, k := range []string{"DATABASE_URL", "ADMIN_PASSWORD_HASH", "SEC_CONTACT", "PUBLIC_ORIGIN"} {
		t.Setenv(k, "")
	}
	_, err := FromEnv()
	if err == nil {
		t.Fatal("want an error")
	}
	if n := len(err.(interface{ Unwrap() []error }).Unwrap()); n != 4 {
		t.Errorf("reported %d problems, want 4: %v", n, err)
	}
}

package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/johnruge/trace/internal/core/accounts"
)

func (s *server) accountRoutes(routes *Routes) {
	logins := NewLimiter(5, time.Minute)
	// Making accounts is cheap for a person and tempting for a script.
	perVisitor, perSite := NewLimiter(3, 24*time.Hour), NewLimiter(500, 24*time.Hour)

	routes.Public("POST /api/account", func(w http.ResponseWriter, r *http.Request) {
		if !perVisitor.Allow(clientKey(r)) || !perSite.Allow("") {
			SlowDown(w, 24*time.Hour)
			return
		}
		acc, key, err := s.Accounts.Create(r.Context())
		if err == nil {
			err = s.logIn(w, r, acc.ID)
		}
		if err != nil {
			Internal(w, r, s.Log, err)
			return
		}
		JSON(w, http.StatusCreated, map[string]string{"key": key})
	})

	routes.Public("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		if !logins.Allow(clientKey(r)) {
			SlowDown(w, time.Minute)
			return
		}
		var in struct {
			Key string `json:"key"`
		}
		if !Read(w, r, &in) {
			return
		}
		acc, err := s.Accounts.ByKey(r.Context(), in.Key)
		if err == accounts.ErrWrongKey {
			Error(w, http.StatusUnauthorized, "wrong_key", "No account has this key.")
			return
		}
		if err == nil {
			err = s.logIn(w, r, acc.ID)
		}
		s.done(w, r, err)
	})

	routes.Public("GET /api/account", func(w http.ResponseWriter, r *http.Request) {
		acc := VisitorOf(r).Account
		if acc == nil {
			JSON(w, http.StatusOK, map[string]bool{"signedIn": false})
			return
		}
		JSON(w, http.StatusOK, map[string]bool{"signedIn": true, "saveQuestions": acc.SaveQuestions})
	})

	routes.Private("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		var err error
		if c, noCookie := r.Cookie(s.cookie); noCookie == nil {
			err = s.Accounts.Logout(r.Context(), c.Value)
		}
		s.setCookie(w, "", -1)
		s.done(w, r, err)
	})
	routes.Private("PATCH /api/account", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SaveQuestions bool `json:"saveQuestions"`
		}
		if Read(w, r, &in) {
			s.done(w, r, s.Accounts.SetSaving(r.Context(), VisitorOf(r).Account.ID, in.SaveQuestions))
		}
	})
	routes.Private("DELETE /api/account", func(w http.ResponseWriter, r *http.Request) {
		s.setCookie(w, "", -1)
		s.done(w, r, s.Accounts.Delete(r.Context(), VisitorOf(r).Account.ID))
	})

	routes.Private("GET /api/questions", func(w http.ResponseWriter, r *http.Request) {
		all, err := s.Accounts.Questions(r.Context(), VisitorOf(r).Account.ID)
		if err != nil {
			Internal(w, r, s.Log, err)
			return
		}
		JSON(w, http.StatusOK, map[string]any{"questions": all})
	})
	routes.Private("DELETE /api/questions", func(w http.ResponseWriter, r *http.Request) {
		s.done(w, r, s.Accounts.ForgetAll(r.Context(), VisitorOf(r).Account.ID))
	})
	routes.Private("PATCH /api/questions/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Pinned bool `json:"pinned"`
		}
		if id, ok := PathID(w, r); ok && Read(w, r, &in) {
			s.done(w, r, s.Accounts.Pin(r.Context(), VisitorOf(r).Account.ID, id, in.Pinned))
		}
	})
	routes.Private("DELETE /api/questions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := PathID(w, r); ok {
			s.done(w, r, s.Accounts.Forget(r.Context(), VisitorOf(r).Account.ID, id))
		}
	})
}

// done is the reply when there is nothing to say but that it worked.
func (s *server) done(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		Internal(w, r, s.Log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logIn(w http.ResponseWriter, r *http.Request, id int64) error {
	token, err := s.Accounts.Login(r.Context(), id)
	if err == nil {
		s.setCookie(w, token, int(accounts.SessionLife.Seconds()))
	}
	return err
}

func (s *server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode,
	})
}

// PathID reads the number in an address such as /api/questions/12.
func PathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		Error(w, http.StatusNotFound, "not_found", "There is nothing here.")
	}
	return id, err == nil
}

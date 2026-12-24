package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSetupAndLoginTakeOnlyJSONFromThisSite: a page on another site can post
// a form or text/plain without a preflight; those and cross-site requests
// reach neither the first-account setup nor sign-in.
func TestSetupAndLoginTakeOnlyJSONFromThisSite(t *testing.T) {
	e := newEnv(t, usersBind, nil)
	h := e.srv.Handler()
	post := func(path, ctype, site string) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"username":"admin","password":"secret123"}`))
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, path := range []string{"/api/v1/setup", "/api/v1/session"} {
		for _, c := range []struct {
			ctype, site string
			want        int
		}{
			{"text/plain", "", http.StatusUnsupportedMediaType},
			{"application/x-www-form-urlencoded", "", http.StatusUnsupportedMediaType},
			{"", "", http.StatusUnsupportedMediaType},
			{"application/json", "cross-site", http.StatusForbidden},
		} {
			if got := post(path, c.ctype, c.site); got != c.want {
				t.Errorf("%s %q from %q: %d, want %d", path, c.ctype, c.site, got, c.want)
			}
		}
	}
	// The first account was not created by any of them.
	var st struct{ Needed bool }
	e.do("GET", "/api/v1/setup/status", nil, &st)
	if !st.Needed {
		t.Error("an account was created by a refused request")
	}
}

package server

import (
	"testing"

	"github.com/githubflyideas/unagikuma/internal/license"
)

// A restriction an administrator asks for must never come out as no
// restriction: a list that is empty on purpose means "all" (and says so),
// but a list with entries that cannot be kept (blank, or "*" beside
// names) is refused, not cleaned down to empty.
func TestRestrictionsNeverCleanDownToNone(t *testing.T) {
	e := newEnv(t, regionsBind, nil)
	e.setup()
	e.installLicense(license.File{MaxUsers: 100})
	user := func(name string, extra map[string]any) int {
		body := map[string]any{"username": name, "password": "secret-pass-12", "role": "operator"}
		for k, v := range extra {
			body[k] = v
		}
		return e.do("POST", "/api/v1/users", body, nil)
	}
	bad := []map[string]any{
		{"areas": []string{" "}},
		{"areas": []string{""}},
		{"areas": []string{"north", ""}},
		{"areas": []string{"*", "north"}},
		{"areas": []string{"a\nb"}},
		{"groups": []string{" "}},
		{"groups": []string{"web", ""}},
	}
	for i, extra := range bad {
		if c := user("op"+itoa(int64(i)), extra); c != 400 {
			t.Errorf("%v: %d, want 400", extra, c)
		}
	}
	// Left empty or "*" alone, it says "all".
	if c := user("all1", nil); c != 200 {
		t.Errorf("no areas: %d", c)
	}
	if c := user("all2", map[string]any{"areas": []string{"*"}}); c != 200 {
		t.Errorf(`areas ["*"]: %d`, c)
	}
	if c := user("some", map[string]any{"areas": []string{"north"}, "groups": []string{"web"}}); c != 200 {
		t.Errorf("a real restriction: %d", c)
	}
	// The same on an update.
	var users struct {
		Items []struct {
			ID       int64
			Username string
		}
	}
	e.do("GET", "/api/v1/users", nil, &users)
	var id int64
	for _, u := range users.Items {
		if u.Username == "some" {
			id = u.ID
		}
	}
	if c := e.do("PUT", "/api/v1/users/"+itoa(id), map[string]any{"role": "operator", "areas": []string{" "}}, nil); c != 400 {
		t.Errorf("update to a blank area: %d", c)
	}
	if c := e.do("PUT", "/api/v1/users/"+itoa(id), map[string]any{"groups": []string{""}}, nil); c != 400 {
		t.Errorf("update to a blank group: %d", c)
	}
	// A token limited to groups must not become one limited to none.
	for _, g := range [][]string{{" "}, {"web", ""}} {
		if c := e.do("POST", "/api/v1/tokens", map[string]any{"name": "t", "scopes": []string{"read"}, "groups": g}, nil); c != 400 {
			t.Errorf("token groups %q: %d, want 400", g, c)
		}
	}
	if c := e.do("POST", "/api/v1/tokens", map[string]any{"name": "t-all", "scopes": []string{"read"}}, nil); c != 200 {
		t.Errorf("token without groups: %d", c)
	}
	if c := e.do("POST", "/api/v1/tokens", map[string]any{"name": "t-web", "scopes": []string{"read"}, "groups": []string{"web"}}, nil); c != 200 {
		t.Errorf("token with a group: %d", c)
	}
}

package server

import (
	"strings"
	"testing"
	"time"
)

func TestMaintenanceAPI(t *testing.T) {
	e := newEnv(t, testBind, nil)
	e.setup()
	start := time.Now().Add(-time.Minute).Format("2006-01-02 15:04")
	body := map[string]any{"name": "upgrade", "title": "Core switch upgrade", "select": "group:public", "at": start, "duration": "2h", "notify": true}
	if c := e.do("POST", "/api/v1/maintenance", body, nil); c != 200 {
		t.Fatalf("create: %d", c)
	}
	var list struct {
		Items []maintJSON `json:"items"`
	}
	if e.do("GET", "/api/v1/maintenance", nil, &list) != 200 || len(list.Items) != 1 {
		t.Fatalf("list: %+v", list)
	}
	m := list.Items[0]
	if !m.Open || m.Select != "group:public" || !m.Notify || strings.Join(m.Monitors, ",") != "web" || !strings.Contains(m.Schedule, "at=") {
		t.Fatalf("window: %+v", m)
	}
	waitUntil(t, func() bool { r, _ := e.app.Engine().Row("web"); return r.Status == "maintenance" })

	// Invalid windows are refused with the configuration's diagnostics.
	if c := e.do("POST", "/api/v1/maintenance", map[string]any{"name": "bad", "select": "status:critical", "at": start, "duration": "1h"}, nil); c != 400 {
		t.Fatalf("invalid select: %d", c)
	}
	if c := e.do("POST", "/api/v1/maintenance", map[string]any{"name": "web", "select": "name:web", "at": start, "duration": "1h"}, nil); c != 409 {
		t.Fatalf("name clash: %d", c)
	}
	if e.do("DELETE", "/api/v1/maintenance/upgrade", nil, nil) != 204 || len(e.app.Config().Config.Maints) != 0 {
		t.Fatal("delete")
	}
}

// A window an administrator made that selects no monitor yet (its
// selector waits for monitors to come) belongs to nobody's sections: an
// account limited to some sections may neither take it over nor delete it.
func TestRestrictedAccountCannotTakeAnEmptyWindow(t *testing.T) {
	admin := newEnv(t, usersBind, nil)
	admin.setup()
	admin.register()
	start := time.Now().Add(time.Hour).Format("2006-01-02 15:04")
	if c := admin.do("POST", "/api/v1/maintenance", map[string]any{"name": "later", "select": "tag:future", "at": start, "duration": "1h"}, nil); c != 200 {
		t.Fatalf("admin creates an empty window: %d", c)
	}
	if c := admin.do("POST", "/api/v1/users", map[string]any{"username": "bjops", "password": "secret123", "role": "operator", "areas": []string{"region:north"}, "groups": []string{"ops"}}, nil); c != 200 {
		t.Fatalf("create operator: %d", c)
	}
	ops := admin.loginAs("bjops", "secret123")
	before := admin.app.Config().Text
	if c := ops.do("POST", "/api/v1/maintenance", map[string]any{"name": "later", "select": "name:bj-core", "at": start, "duration": "1h"}, nil); c != 403 {
		t.Errorf("restricted operator rewrites an empty window: %d, want 403", c)
	}
	if c := ops.do("DELETE", "/api/v1/maintenance/later", nil, nil); c != 403 {
		t.Errorf("restricted operator deletes an empty window: %d, want 403", c)
	}
	if admin.app.Config().Text != before {
		t.Fatal("the configuration changed")
	}
	// Their own windows still work.
	if c := ops.do("POST", "/api/v1/maintenance", map[string]any{"name": "mine", "select": "name:bj-core", "at": start, "duration": "1h"}, nil); c != 200 {
		t.Errorf("restricted operator creates a window over their monitor: %d", c)
	}
	if c := ops.do("DELETE", "/api/v1/maintenance/mine", nil, nil); c != 200 && c != 204 {
		t.Errorf("restricted operator deletes their window: %d", c)
	}
}

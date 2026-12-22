package store

import (
	"errors"
	"testing"
	"time"
)

func TestTokenExpires(t *testing.T) {
	s, c, _ := open(t)
	uid, err := s.CreateUser("root", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	forever, _ := s.CreateToken(uid, "forever", []string{"read"}, nil)
	short, err := s.CreateTokenTTL(uid, "short", []string{"read"}, nil, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.TokenByPlain(short); err != nil {
		t.Fatalf("a fresh expiring token: %v", err)
	}
	list, _ := s.Tokens()
	var got int
	for _, tk := range list {
		if tk.Name == "short" && tk.ExpiresAt != nil && tk.ExpiresAt.Sub(c.t) == 24*time.Hour {
			got++
		}
		if tk.Name == "forever" && tk.ExpiresAt != nil {
			t.Errorf("a token without a lifetime lists an expiry: %v", tk.ExpiresAt)
		}
	}
	if got != 1 {
		t.Errorf("the expiry is not listed: %+v", list)
	}
	c.t = c.t.Add(24*time.Hour + time.Second)
	if _, err := s.TokenByPlain(short); !errors.Is(err, ErrNotFound) {
		t.Errorf("an expired token still works: %v", err)
	}
	if _, err := s.TokenByPlain(forever); err != nil {
		t.Errorf("a token without a lifetime stopped working: %v", err)
	}
	for _, bad := range []time.Duration{-time.Hour, time.Minute, 800 * 24 * time.Hour} {
		if _, err := s.CreateTokenTTL(uid, "x", []string{"read"}, nil, bad); err == nil {
			t.Errorf("lifetime %v accepted", bad)
		}
	}
}

func TestSessionIdleTimeout(t *testing.T) {
	s, c, _ := open(t)
	uid, _ := s.CreateUser("root", "correct horse battery")
	id, _, err := s.CreateSession(uid, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	idle := 2 * time.Hour
	// Use keeps it alive: every 90 minutes for a day.
	for i := 0; i < 16; i++ {
		c.t = c.t.Add(90 * time.Minute)
		if _, err := s.SessionByIDIdle(id, idle); err != nil {
			t.Fatalf("an active session ended after %d uses: %v", i, err)
		}
	}
	c.t = c.t.Add(3 * time.Hour)
	if _, err := s.SessionByIDIdle(id, idle); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an idle session still works: %v", err)
	}
	// No idle limit: only the lifetime counts.
	id2, _, _ := s.CreateSession(uid, 30*24*time.Hour)
	c.t = c.t.Add(10 * 24 * time.Hour)
	if _, err := s.SessionByIDIdle(id2, 0); err != nil {
		t.Errorf("without an idle limit: %v", err)
	}
	if _, err := s.SessionByID(id2); err != nil {
		t.Errorf("SessionByID: %v", err)
	}
}

// A session made by 3.6 has no last_seen. Upgrading must not sign it out
// because it was made more than the idle time ago (3.7.0 counted from
// created_at, so everyone who signed in before yesterday lost the session
// at the upgrade); its idle time starts when it is first seen afterwards.
func TestSessionFromBeforeIdleUpgrade(t *testing.T) {
	s, c, _ := open(t)
	uid, _ := s.CreateUser("root", "correct horse battery")
	id, _, err := s.CreateSession(uid, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	// What 3.6 left behind: no mark.
	if _, err := s.core.Exec(`UPDATE sessions SET last_seen=NULL`); err != nil {
		t.Fatal(err)
	}
	idle := 12 * time.Hour
	c.t = c.t.Add(3 * 24 * time.Hour)
	if _, err := s.SessionByIDIdle(id, idle); err != nil {
		t.Fatalf("a session from before the upgrade ended at the first use after it: %v", err)
	}
	// From now on it is an ordinary session: idle for longer ends it.
	c.t = c.t.Add(idle + time.Minute)
	if _, err := s.SessionByIDIdle(id, idle); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an idle upgraded session still works: %v", err)
	}
	// A new session carries its mark from the start.
	id2, _, _ := s.CreateSession(uid, 30*24*time.Hour)
	var seen *int64
	if err := s.core.QueryRow(`SELECT last_seen FROM sessions WHERE id_hash=?`, sha(id2)).Scan(&seen); err != nil || seen == nil {
		t.Fatalf("a new session has no last_seen: %v %v", seen, err)
	}
}

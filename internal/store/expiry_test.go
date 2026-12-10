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

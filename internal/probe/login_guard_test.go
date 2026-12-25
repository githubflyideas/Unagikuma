package probe

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// mailLogin is a mail server that counts sign-ins and accepts one password.
func mailLogin(t *testing.T, password *atomic.Value) (addr string, logins *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	logins = &atomic.Int32{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Write([]byte("220 mail ready\r\n"))
				br := bufio.NewReader(c)
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						_, _ = c.Write([]byte("250-mail\r\n250 AUTH PLAIN\r\n"))
					case strings.HasPrefix(line, "AUTH PLAIN "):
						logins.Add(1)
						if strings.TrimSpace(strings.TrimPrefix(line, "AUTH PLAIN ")) == password.Load().(string) {
							_, _ = c.Write([]byte("235 welcome\r\n"))
						} else {
							_, _ = c.Write([]byte("535 5.7.8 wrong password\r\n"))
						}
					default:
						_, _ = c.Write([]byte("221 bye\r\n"))
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String(), logins
}

// newGuard gives the test a guard of its own with a clock it can move.
func newGuard(t *testing.T) *time.Duration {
	old := logins
	ahead := new(time.Duration)
	start := time.Now()
	logins = &loginGuard{now: func() time.Time { return start.Add(*ahead) }}
	SetLoginRetry(time.Hour)
	t.Cleanup(func() { logins = old })
	return ahead
}

const good = "AG1vbgByaWdodA==" // \0mon\0right

func mailSpec(addr, password string) Spec {
	return Spec{Name: "m", Type: "TCP", Target: addr, Timeout: 5 * time.Second, Opts: map[string]string{"proto": "smtp", "user": "mon", "password": password}}
}

// A refused password is not sent round after round: every attempt counts
// towards the lock of the account, on every machine of a cluster.
func TestRefusedLoginIsNotRepeated(t *testing.T) {
	ahead := newGuard(t)
	pw := &atomic.Value{}
	pw.Store(good)
	addr, n := mailLogin(t, pw)
	first := Run(context.Background(), mailSpec(addr, "badpass1"))
	if first.Reason != ReasonAuthError || n.Load() != 1 {
		t.Fatalf("%+v after %d logins", first, n.Load())
	}
	for range 50 {
		*ahead += time.Minute
		r := Run(context.Background(), mailSpec(addr, "badpass1"))
		if r.Vote != VoteFail || r.Reason != ReasonAuthError || !strings.Contains(r.Detail, "wrong password") || !strings.Contains(r.Detail, "not signing in again before") {
			t.Fatalf("%+v", r)
		}
	}
	if n.Load() != 1 {
		t.Fatalf("%d logins in 50 minutes, want 1", n.Load())
	}
	// The wait doubles: 1, 2, 4, 8, 16, then 24 hours at most.
	for range 7 * 24 * 60 {
		*ahead += time.Minute
		Run(context.Background(), mailSpec(addr, "badpass1"))
	}
	if got := n.Load(); got < 9 || got > 12 {
		t.Fatalf("%d logins in a week, want about 11", got)
	}
}

// Another password, a check asked for by hand and a server that accepts the
// login again all end the wait.
func TestHeldLoginEnds(t *testing.T) {
	ahead := newGuard(t)
	pw := &atomic.Value{}
	pw.Store(good)
	addr, n := mailLogin(t, pw)
	Run(context.Background(), mailSpec(addr, "badpass1"))
	if r := Run(context.Background(), mailSpec(addr, "right")); r.Vote != VoteOK || n.Load() != 2 {
		t.Fatalf("a corrected password has to be tried at once: %+v", r)
	}
	pw.Store("AG1vbgBiYWRwYXNzMQ==") // the server's side is corrected instead
	LoginByHand(mailSpec(addr, "badpass1"))
	if r := Run(context.Background(), mailSpec(addr, "badpass1")); r.Vote != VoteOK {
		t.Fatalf("a check by hand has to try: %+v", r)
	}
	pw.Store(good)
	Run(context.Background(), mailSpec(addr, "badpass1"))
	*ahead += 61 * time.Minute
	pw.Store("AG1vbgBiYWRwYXNzMQ==")
	if r := Run(context.Background(), mailSpec(addr, "badpass1")); r.Vote != VoteOK {
		t.Fatalf("tried again after the wait: %+v", r)
	}
	if len(logins.held) != 0 {
		t.Fatal("an accepted login has to forget the refusals")
	}
}

// Pressing "check now" or "test now" again and again signs in once, not each
// time: Oracle locks an account after ten refusals, a domain often after five.
func TestCheckByHandDoesNotLockTheAccount(t *testing.T) {
	ahead := newGuard(t)
	pw := &atomic.Value{}
	pw.Store(good)
	addr, n := mailLogin(t, pw)
	spec := mailSpec(addr, "badpass1")
	Run(context.Background(), spec)
	for range 50 {
		LoginByHand(spec)
		if r := Run(context.Background(), spec); r.Reason != ReasonAuthError {
			t.Fatalf("%+v", r)
		}
	}
	if n.Load() != 2 {
		t.Fatalf("%d logins after 50 checks by hand, want 2", n.Load())
	}
	LoginByHand(spec)
	if r := Run(context.Background(), spec); !strings.Contains(r.Detail, "not signing in again before") {
		t.Fatalf("it has to say why it does not try: %q", r.Detail)
	}
	for range 24 * 60 { // pressed every minute for a day, next to the monitor's own checks
		*ahead += time.Minute
		LoginByHand(spec)
		Run(context.Background(), spec)
		Run(context.Background(), spec)
	}
	if got := n.Load(); got > 6 {
		t.Fatalf("%d logins in a day, want 6 at most", got)
	}
	// Corrected on the server: the next one by hand after a wait finds out.
	pw.Store("AG1vbgBiYWRwYXNzMQ==")
	*ahead += 25 * time.Hour
	LoginByHand(spec)
	if r := Run(context.Background(), spec); r.Vote != VoteOK || len(logins.held) != 0 {
		t.Fatalf("%+v, %d held", r, len(logins.held))
	}
}

func TestLoginGuardOffAndBounded(t *testing.T) {
	newGuard(t)
	pw := &atomic.Value{}
	pw.Store(good)
	addr, n := mailLogin(t, pw)
	SetLoginRetry(0)
	for range 3 {
		Run(context.Background(), mailSpec(addr, "badpass1"))
	}
	if n.Load() != 3 {
		t.Fatalf("0 = off: %d logins", n.Load())
	}
	SetLoginRetry(time.Hour)
	for i := range maxHeldLogins + 500 {
		s := mailSpec("192.0.2.1:25", strings.Repeat("x", i%50)+string(rune('a'+i%26))+time.Duration(i).String())
		logins.note(s, Result{Vote: VoteFail, Reason: ReasonAuthError, refused: true})
	}
	if len(logins.held) > maxHeldLogins {
		t.Fatalf("%d refusals kept", len(logins.held))
	}
	for k := range logins.held {
		if strings.Contains(string(k[:]), "x") && strings.Contains(string(k[:]), "192.0.2") {
			t.Fatal("a password is kept in clear")
		}
	}
}

// Only the services that lock accounts or bar the address are held back: a
// broker that refuses everybody while its user directory restarts must be
// seen to recover in the next round.
func TestBrokersAreAskedEachRound(t *testing.T) {
	for _, p := range []string{"redis", "mqtt", "amqp", "kafka", "mongodb"} {
		if loginLocks[p] {
			t.Error(p)
		}
	}
	for _, p := range []string{"oracle", "mssql", "mysql", "postgres", "smtp", "sftp"} {
		if !loginLocks[p] || !protoLogin[p] {
			t.Error(p)
		}
	}
}

func TestLoginRefusalsAreRecognised(t *testing.T) {
	r := ok("")
	for name, res := range map[string]Result{
		"oracle wrong password": oracleLoginFailed(oraAnswer{code: 1017, message: "ORA-01017"}, r),
		"oracle locked":         oracleLoginFailed(oraAnswer{code: 28000, message: "ORA-28000"}, r),
		"mssql wrong password":  mssqlRefused(tdsAnswer{code: 18456, message: "Login failed"}, r),
	} {
		if !res.refused || res.Reason != ReasonAuthError {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if oracleLoginFailed(oraAnswer{code: 1033, message: "ORA-01033: initialization in progress"}, r).refused {
		t.Error("a database that is starting did not refuse the password")
	}
}

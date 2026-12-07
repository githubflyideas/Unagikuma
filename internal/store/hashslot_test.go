package store

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestHashSlotsBound: no more than the general lane's cap of
// unauthenticated password hashes run at once.
func TestHashSlotsBound(t *testing.T) {
	var releases []func()
	for range tierCap[TierGeneral] {
		releases = append(releases, hashSlot())
	}
	got := make(chan struct{})
	go func() { hashSlot()(); close(got) }()
	select {
	case <-got:
		t.Fatal("a hash started while every slot was taken")
	case <-time.After(100 * time.Millisecond):
	}
	releases[0]()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("a freed slot was not handed on")
	}
	for _, r := range releases[1:] {
		r()
	}
}

// TestHashSlotsBoundUnderBurst: a burst of hashes arriving together —
// failed sign-ins from many addresses at once, the case the backstop
// exists for — never runs more than the general cap at a time, and
// every waiter is served in the end.
func TestHashSlotsBoundUnderBurst(t *testing.T) {
	burst := 4 * tierCap[TierGeneral]
	var inFlight, peak atomic.Int64
	var wg sync.WaitGroup
	for range burst {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release := hashSlot()
			n := inFlight.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond) // stand in for the hash
			inFlight.Add(-1)
			release()
		}()
	}
	wg.Wait()
	if p := peak.Load(); p > int64(tierCap[TierGeneral]) {
		t.Fatalf("peak concurrent hashes %d exceeds the general bound %d", p, tierCap[TierGeneral])
	} else if p < int64(tierCap[TierGeneral]) {
		t.Fatalf("peak concurrent hashes %d: the burst never filled the general bound %d", p, tierCap[TierGeneral])
	}
}

// TestCheckPasswordBurstStaysBounded runs real password checks in
// parallel — more than there are slots, the shape of a flood of failed
// sign-ins from many addresses: they all complete, and they all fail.
func TestCheckPasswordBurstStaysBounded(t *testing.T) {
	hash := HashPassword("correct horse battery staple")
	var wg sync.WaitGroup
	errs := make(chan string, 2*maxHashes)
	for range 2 * maxHashes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if CheckPassword(hash, "wrong password") {
				errs <- "a wrong password verified"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	if !CheckPassword(hash, "correct horse battery staple") {
		t.Fatal("the right password was refused after the burst")
	}
}

// TestHashAcquireTimeout: when the general lane is full, a general
// waiter with a short deadline gets ErrBusy instead of blocking —
// even while the reserved lanes sit idle. An attacker without a
// device cookie gains nothing from the reservation.
func TestHashAcquireTimeout(t *testing.T) {
	var releases []func()
	for range tierCap[TierGeneral] {
		releases = append(releases, hashSlot())
	}
	t.Cleanup(func() {
		for _, r := range releases {
			r()
		}
	})
	if _, err := hashes.acquire(TierGeneral, 50*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy general acquire: %v, want ErrBusy", err)
	}
}

// TestHashReservedLanes: with the general lane full of flood hashes,
// a trusted-device check and a loopback check each take their
// reserved slot at once; a second check in either reserved lane
// waits, and a freed general slot does not leak into a reserved
// lane's queue.
func TestHashReservedLanes(t *testing.T) {
	var general []func()
	for range tierCap[TierGeneral] {
		general = append(general, hashSlot())
	}
	defer func() {
		for _, r := range general {
			r()
		}
	}()

	trusted, err := hashes.acquire(TierTrusted, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("trusted acquire during a full general lane: %v", err)
	}
	trustedReleased := false
	defer func() {
		if !trustedReleased {
			trusted()
		}
	}()
	loopback, err := hashes.acquire(TierLoopback, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("loopback acquire during a full general lane: %v", err)
	}
	defer loopback()

	// Each reserved lane holds one hash; the next waits.
	if _, err := hashes.acquire(TierTrusted, 50*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Fatalf("second trusted acquire: %v, want ErrBusy", err)
	}
	if _, err := hashes.acquire(TierLoopback, 50*time.Millisecond); !errors.Is(err, ErrBusy) {
		t.Fatalf("second loopback acquire: %v, want ErrBusy", err)
	}

	// A trusted waiter is not served by a freed general slot: the
	// lanes do not leak into each other.
	trustedGot := make(chan func(), 1)
	go func() {
		rel, err := hashes.acquire(TierTrusted, 2*time.Second)
		if err != nil {
			t.Errorf("trusted waiter: %v", err)
			trustedGot <- nil
			return
		}
		trustedGot <- rel
	}()
	time.Sleep(20 * time.Millisecond) // let the waiter queue
	general[0]()
	general = general[1:]
	select {
	case rel := <-trustedGot:
		if rel != nil {
			rel()
		}
		t.Fatal("trusted waiter was served by a freed general slot")
	case <-time.After(50 * time.Millisecond):
	}
	// The freed general slot serves the general lane again.
	rel, err := hashes.acquire(TierGeneral, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("general acquire after a release: %v", err)
	}
	general = append(general, rel)

	// Releasing the trusted hash hands its slot to the trusted waiter.
	trusted()
	trustedReleased = true
	select {
	case rel := <-trustedGot:
		if rel == nil {
			t.Fatal("trusted waiter failed")
		}
		rel()
	case <-time.After(2 * time.Second):
		t.Fatal("trusted waiter was not served after the trusted release")
	}
}

package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/githubflyideas/unagikuma/internal/cluster"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// A PUSH monitor is judged by one machine, the master unless nodes= names
// another. A job has the address of some machine of the cluster, and which
// one is the master can change: a push that arrives at another machine is
// handed on to the one that judges it, so no job has to be changed.

// PushRelayHeader marks a push handed on by another machine. It is not
// handed on again, so two machines that disagree cannot pass it back and
// forth.
const PushRelayHeader = "X-Unagikuma-Push-Relay"

const (
	pushRelayTimeout = 5 * time.Second
	pushRelayMaxBody = 4 << 10
)

// ErrNoPushReceiver: no other machine takes the pushes of this monitor.
var ErrNoPushReceiver = errors.New("no other site receives pushes for this monitor")

// RelayPush hands a push with a token this server knows to the site that
// judges the monitor, over the connection that proves who that site is. It
// returns that site's answer.
func (a *App) RelayPush(ctx context.Context, monitor, token, query string) (int, []byte, error) {
	c := a.EffectiveConfig()
	if c == nil {
		return 0, nil, ErrNoPushReceiver
	}
	m := c.FindMonitor(monitor)
	if m == nil || m.Type != "PUSH" || len(m.Nodes) != 1 || m.Nodes[0] == a.nodeName() {
		return 0, nil, ErrNoPushReceiver
	}
	var to *cluster.PeerAddr
	for _, p := range a.peerIdentities() { // the latest word on an address comes last
		if p.Name == m.Nodes[0] && p.Addr != "" && p.Fingerprint != "" {
			to = &p
		}
	}
	if to == nil {
		return 0, nil, errors.New("the site that receives this push is not known here yet")
	}
	ctx, cancel := context.WithTimeout(ctx, pushRelayTimeout)
	defer cancel()
	u := url.URL{Scheme: "https", Host: strings.TrimPrefix(to.Addr, "https://"), Path: "/api/push/" + token, RawQuery: query}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set(PushRelayHeader, a.nodeName())
	client := a.peerClient(*to)
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		// The error of the client quotes the address, and the token in it.
		return 0, nil, errors.New("the site that receives this push did not answer")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, pushRelayMaxBody))
	if err != nil {
		return 0, nil, errors.New("the site that receives this push did not answer in full")
	}
	return res.StatusCode, body, nil
}

// PushAddress is the token of a PUSH monitor's address. It is the same on
// every machine of a cluster: the master makes it and the others copy it.
func (a *App) PushAddress(monitor string) (string, error) {
	c := a.EffectiveConfig()
	if c == nil {
		return "", store.ErrNotFound
	}
	m := c.FindMonitor(monitor)
	own := false
	if m == nil {
		m = a.SiteLocalMonitor(monitor)
		own = m != nil
	}
	if m == nil || m.Type != "PUSH" {
		return "", store.ErrNotFound
	}
	if a.isMember() && !own {
		return a.store.CopiedPushToken(monitor)
	}
	return a.store.PushToken(monitor)
}

// SharePushTokens has the members copy the state now: a push address was
// changed, and until then they would hand on the old one.
func (a *App) SharePushTokens() { go a.syncStandbys() }

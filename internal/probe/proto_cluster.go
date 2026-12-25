package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// cluster= names the other addresses of the cluster a monitor is about.
// A broker or a listener may send its clients on to another node; the
// account of a monitor is only for the addresses its owner wrote down, so
// what a server names is followed only when it is among them.

const maxCluster = 16

// clusterAddrs are the addresses of cluster=, as host:port in lower case.
func clusterAddrs(o opts) ([]string, error) {
	v := strings.TrimSpace(o.str("cluster", ""))
	if v == "" {
		return nil, nil
	}
	list := strings.Split(v, ",")
	if len(list) > maxCluster {
		return nil, fmt.Errorf("cluster takes at most %d addresses", maxCluster)
	}
	for i, a := range list {
		a = strings.ToLower(strings.TrimSpace(a))
		host, port, err := net.SplitHostPort(a)
		if n, perr := strconv.Atoi(port); err != nil || perr != nil || n < 1 || n > 65535 || host == "" || strings.ContainsAny(host, "/@ \t") {
			return nil, errors.New("cluster must list addresses as host:port, separated by commas")
		}
		list[i] = net.JoinHostPort(host, port)
	}
	return list, nil
}

// inCluster reports whether an address a server named may be followed with
// the monitor's account: the host it was set for, or one of cluster=.
func inCluster(o opts, host, addr string) bool {
	h, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	list, _ := clusterAddrs(o)
	return strings.EqualFold(h, strings.Trim(host, "[]")) || slices.Contains(list, strings.ToLower(addr))
}

// dialTCP connects to an address with the guards of every check, and gives
// the connection the check's deadline.
func dialTCP(ctx context.Context, host, port string, o opts) (net.Conn, string, error) {
	ips, err := resolveDial(ctx, host, o)
	if err != nil {
		return nil, "", err
	}
	var d net.Dialer
	conn, addr, err := dialAny(ctx, &d, ips, port)
	if err != nil {
		return nil, addr, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	return conn, addr, nil
}

// tcpTLS is how a check speaks TLS to a host.
func tcpTLS(o opts, host string) *tls.Config {
	return &tls.Config{ServerName: o.str("servername", host), InsecureSkipVerify: o.on("insecure"), NextProtos: tlsALPN(o)} //nolint:gosec // opt-in
}

// kafkaCluster asks the brokers of a cluster one after the other until one
// answers for it. A broker that is gone does not make the cluster down, and
// one that leads no partition leaves the message to the next. Each gets its
// share of the time that is left.
func kafkaCluster(ctx context.Context, s Spec, o opts) Result {
	more, err := clusterAddrs(o)
	if err != nil {
		return abstain(ReasonConfig, "%v", err)
	}
	brokers := []string{s.Target}
	for _, a := range more {
		if !slices.Contains(brokers, a) {
			brokers = append(brokers, a)
		}
	}
	var gone []string
	var first, idle *Result
	for i, a := range brokers {
		one, cancel := ctx, context.CancelFunc(func() {})
		if dl, ok := ctx.Deadline(); ok {
			one, cancel = context.WithDeadline(ctx, time.Now().Add(time.Until(dl)/time.Duration(len(brokers)-i)))
		}
		r := runTCPAt(one, s, a)
		cancel()
		switch {
		case r.idle:
			if idle == nil {
				idle = &r
			}
		case brokerGone(r):
			gone = append(gone, a)
			if first == nil {
				first = &r
			}
		default:
			return withoutBrokers(r, gone, len(brokers))
		}
	}
	if idle != nil {
		return withoutBrokers(*idle, gone, len(brokers))
	}
	first.Detail = oneLine(fmt.Sprintf("none of the %d brokers answers; %s: %s", len(brokers), brokers[0], first.Detail))
	return *first
}

// brokerGone reports whether a result is about one broker and not about
// the cluster: it cannot be reached or does not speak Kafka.
func brokerGone(r Result) bool {
	switch r.Reason {
	case ReasonAuthError, ReasonAssertFailed, ReasonNoData, ReasonValueBreach:
		return false
	}
	return r.Vote != VoteOK
}

// withoutBrokers says which brokers another one answered for, or that the
// cluster has fewer than the monitor names: the one that answered knows,
// and the others need not be asked.
func withoutBrokers(r Result, gone []string, named int) Result {
	if len(gone) == 0 {
		if has, ok := r.Metrics["app.brokers"]; ok && r.Vote == VoteOK && int(has) < named {
			r.Degraded = true
			r.Detail = oneLine(fmt.Sprintf("%s; the cluster has %.0f of the %d brokers named in cluster=", r.Detail, has, named))
		}
		return r
	}
	r.Degraded = r.Vote == VoteOK
	names := strings.Join(gone[:min(len(gone), 3)], ", ")
	if len(gone) > 3 {
		names += ", …"
	}
	r.Detail = oneLine(fmt.Sprintf("%s; no answer from %s", r.Detail, names))
	return r
}

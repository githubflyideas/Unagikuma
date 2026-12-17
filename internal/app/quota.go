package app

import (
	"errors"
	"fmt"
	"os"

	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/license"
)

// Without a licence an installation may have license.FreeUsers accounts
// and a cluster license.FreeNodes nodes, the master included (a single
// installation is a cluster of one, so it counts 1); a licence states its
// own numbers (0 = no limit) and never gives fewer. A licence of an older
// format carries no node limit and therefore allows any number of nodes.
// The node limit has no grandfathering: a configuration past it is
// refused, not applied, however it got there. For accounts only adding
// more is refused.

// ErrQuota means adding one more would exceed the licence.
var ErrQuota = errors.New("licence quota")

// QuotaError says which quota and its limit.
type QuotaError struct {
	Kind     string // nodes | users
	Used     int
	Limit    int
	Licensed bool // the limit is the one of a licence the installation has
}

func (e *QuotaError) Error() string {
	if e.Kind == "nodes" {
		if e.Licensed {
			return fmt.Sprintf("this licence allows up to %d nodes, the master included, and %d are in use; a larger licence is needed for more (Settings › Registration)", e.Limit, e.Used)
		}
		return fmt.Sprintf("a cluster may have %d nodes without a licence, the master included, and %d are in use; a licence is needed for more (Settings › Registration)", e.Limit, e.Used)
	}
	if e.Licensed {
		return fmt.Sprintf("this licence allows up to %d %s and %d are in use; a larger licence is needed for more (Settings › Registration)", e.Limit, e.Kind, e.Used)
	}
	return fmt.Sprintf("an installation may have %d %s and %d are in use; register for more (Settings › Registration)", e.Limit, e.Kind, e.Used)
}

func (e *QuotaError) Unwrap() error { return ErrQuota }

// Usage is what counts against the quotas.
type Usage struct {
	Nodes    int `json:"nodes"` // the master and every probing node
	Users    int `json:"users"`
	Monitors int `json:"monitors"` // the master's running set (see monitorcap.go)
}

// Usage counts nodes, accounts and monitors.
func (a *App) Usage() Usage {
	u := Usage{Nodes: CountNodes(a.Config().Config)}
	u.Monitors = a.MonitorCap().Used // a node: the cluster's, from the master
	if users, err := a.store.Users(); err == nil {
		u.Users = len(users)
	}
	return u
}

// AllowAdd checks that one more node or user stays within the licence.
func (a *App) AllowAdd(kind string) error {
	st := a.License().State()
	return allowAdd(st, a.Usage(), kind)
}

func allowAdd(st license.State, u Usage, kind string) error {
	switch kind {
	case "users":
		if limit := UserLimit(st); limit > 0 && u.Users+1 > limit {
			return &QuotaError{Kind: "accounts", Used: u.Users, Limit: limit, Licensed: st.Registered}
		}
	case "nodes":
		if limit := NodeLimit(st); limit > 0 && u.Nodes+1 > limit {
			return &QuotaError{Kind: "nodes", Used: u.Nodes, Limit: limit, Licensed: st.Registered}
		}
	}
	return nil
}

// CountNodes counts the nodes of cfg: the master and every other NODE
// record. A configuration without nodes is one machine, counting 1.
func CountNodes(cfg *config.Config) int {
	if cfg == nil {
		return 1
	}
	n := 1
	for _, nd := range cfg.Nodes {
		if nd.Name != cfg.MName {
			n++
		}
	}
	return n
}

// NodeLimit is the number of nodes the installation may have, the master
// included (0 = no limit). A licence never gives fewer than the free
// number; one without a node limit (an older format, or none stated)
// gives no limit.
func NodeLimit(st license.State) int {
	if !st.Registered {
		return license.FreeNodes
	}
	if st.MaxNodes > 0 && st.MaxNodes < license.FreeNodes {
		return license.FreeNodes
	}
	return st.MaxNodes
}

// nodeCapDiag is the refusal a configuration past the node limit gets.
// There is no grandfathering for nodes (unlike monitorCapDiag): holding
// or shrinking a count that is still past the limit is refused like
// growing it, so an over-limit configuration is never applied.
func (a *App) nodeCapDiag(new *config.Config) *config.Diagnostic {
	// The limit is judged on the master, whose licence it is; a member
	// site runs the master's configuration. Membership is read from
	// its file, not IsMember: this runs under the configuration lock,
	// and the agent lock is taken the other way round when joining.
	if _, err := os.Stat(a.dataPath(agentFile)); err == nil {
		return nil
	}
	st := a.License().State()
	limit := NodeLimit(st)
	if limit == 0 {
		return nil
	}
	nn := CountNodes(new)
	if nn <= limit {
		return nil
	}
	msg := fmt.Sprintf("this configuration has %d nodes, past this installation's limit of %d without a licence (the master counts); a licence is needed for more, please contact the author (Settings › Registration)", nn, limit)
	if st.Registered {
		msg = fmt.Sprintf("this configuration has %d nodes, past this licence's limit of %d (the master counts); a larger licence is needed for more, please contact the author (Settings › Registration)", nn, limit)
	}
	return &config.Diagnostic{Pos: config.Pos{Line: 1, Col: 1}, Severity: config.SevError, Code: "node_limit", Msg: msg}
}

// capDiag is the licence ceiling a configuration change meets: the
// monitor limit (unless skipMonitors, for a change the monitor limit does
// not govern) and the node limit.
func (a *App) capDiag(old, new *config.Config, skipMonitors bool) *config.Diagnostic {
	if !skipMonitors {
		if d := a.monitorCapDiag(old, new); d != nil {
			return d
		}
	}
	return a.nodeCapDiag(new)
}

// UserLimit is the number of accounts the installation may have (0 = no
// limit).
func UserLimit(st license.State) int {
	if !st.Registered {
		return license.FreeUsers
	}
	if st.MaxUsers > 0 && st.MaxUsers < license.FreeUsers {
		return license.FreeUsers
	}
	return st.MaxUsers
}

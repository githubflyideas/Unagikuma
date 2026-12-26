package store

import (
	"cmp"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/githubflyideas/unagikuma/internal/clip"
	"github.com/githubflyideas/unagikuma/internal/observation"
)

// DBEpoch survives restarts and promotion, but not a newly initialized DB.
// It is read once: the engine loop asks for it with every new incident.
func (s *Store) DBEpoch() (string, error) {
	if e := s.epoch.Load(); e != nil {
		return *e, nil
	}
	epoch, err := s.readEpoch()
	if err == nil && epoch != "" {
		s.epoch.Store(&epoch)
	}
	return epoch, err
}

func (s *Store) readEpoch() (string, error) {
	var epoch string
	if err := s.core.QueryRow("SELECT value FROM settings WHERE key='db_epoch'").Scan(&epoch); err == nil {
		return epoch, nil
	} else if err != sql.ErrNoRows {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	if _, err := s.core.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('db_epoch',?)", hex.EncodeToString(b)); err != nil {
		return "", err
	}
	err := s.core.QueryRow("SELECT value FROM settings WHERE key='db_epoch'").Scan(&epoch)
	return epoch, err
}

// sitePending holds what this machine saw last of each monitor until the
// batch writer has written it. Results come from the engine loop, which must
// not wait for the disk, or for a program that holds the database locked.
type sitePending struct {
	mu   sync.Mutex
	rows map[[2]string]*siteRow // node, monitor
}

type siteRow struct {
	observation.Row
	changed bool // the status changed since the row in the database
}

// RecordSiteObservation notes the latest result of a monitor on this
// machine. It is written with the next batch; an alert sees it at once.
func (s *Store) RecordSiteObservation(o observation.Row) error {
	o.ReceivedAt = s.now()
	o.AgeMS = 0
	o.Stale = false
	o.Error = clip.Bytes(o.Error, 2048)
	o.StatusSince = o.CheckedAt
	n := &siteRow{Row: o}
	p, k := &s.seen, [2]string{o.NodeID, o.MonitorID}
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.rows[k]; old != nil {
		n.changed = true
		if old.Status == o.Status && old.DefHash == o.DefHash {
			n.StatusSince, n.changed = old.StatusSince, old.changed
		}
	}
	if p.rows == nil {
		p.rows = map[[2]string]*siteRow{}
	}
	p.rows[k] = n
	return nil
}

// take returns the rows waiting to be written. They stay until written
// says that they are, so that an alert finds them all the while.
func (p *sitePending) take() []*siteRow {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]*siteRow, 0, len(p.rows))
	for _, r := range p.rows {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *siteRow) int {
		return cmp.Or(cmp.Compare(a.NodeID, b.NodeID), cmp.Compare(a.MonitorID, b.MonitorID))
	})
	return out
}

func (p *sitePending) written(rows []*siteRow) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range rows {
		k := [2]string{r.NodeID, r.MonitorID}
		switch now := p.rows[k]; {
		case now == r:
			delete(p.rows, k)
		case now != nil && now.Status == r.Status && now.DefHash == r.DefHash:
			now.changed = false // against the row that is in the database now
		case now != nil:
			now.changed = true
		}
	}
}

// drop forgets the waiting rows of a node.
func (p *sitePending) drop(node string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range p.rows {
		if k[0] == node {
			delete(p.rows, k)
		}
	}
}

// of returns the waiting rows of a monitor, or of all ("").
func (p *sitePending) of(monitor string) []observation.Row {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []observation.Row
	for k, r := range p.rows {
		if monitor == "" || k[1] == monitor {
			out = append(out, r.Row)
		}
	}
	return out
}

// epochIn is DBEpoch inside a transaction that writes.
func epochIn(tx *sql.Tx) (string, error) {
	var epoch string
	err := tx.QueryRow("SELECT value FROM settings WHERE key='db_epoch'").Scan(&epoch)
	if err != sql.ErrNoRows {
		return epoch, err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	epoch = hex.EncodeToString(b)
	_, err = tx.Exec("INSERT INTO settings(key,value) VALUES('db_epoch',?)", epoch)
	return epoch, err
}

// writeSites writes the rows, each under the next number of the sequence by
// which other machines ask for what is new.
func (s *Store) writeSites(tx *sql.Tx, rows []*siteRow) error {
	if len(rows) == 0 {
		return nil
	}
	epoch, err := epochIn(tx)
	if err != nil {
		return err
	}
	var seq int64
	if err := tx.QueryRow("SELECT CAST(value AS INTEGER) FROM settings WHERE key='observation_seq'").Scan(&seq); err != nil && err != sql.ErrNoRows {
		return err
	}
	for _, r := range rows {
		o := r.Row
		seq++
		o.Epoch, o.Seq = epoch, seq
		if !r.changed {
			var old string
			err := tx.QueryRow("SELECT data FROM site_observations WHERE node=? AND monitor=?", o.NodeID, o.MonitorID).Scan(&old)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			var prev observation.Row
			if json.Unmarshal([]byte(old), &prev) == nil && prev.Epoch == epoch && prev.Status == o.Status && prev.DefHash == o.DefHash {
				o.StatusSince = prev.StatusSince
			}
		}
		if _, err := tx.Exec("INSERT INTO site_observations(node,monitor,epoch,seq,data) VALUES(?,?,?,?,?) ON CONFLICT(node,monitor) DO UPDATE SET epoch=excluded.epoch,seq=excluded.seq,data=excluded.data", o.NodeID, o.MonitorID, o.Epoch, o.Seq, mustJSON(o)); err != nil {
			return err
		}
	}
	_, err = tx.Exec("INSERT INTO settings(key,value) VALUES('observation_seq',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.FormatInt(seq, 10))
	return err
}

func (s *Store) SiteObservationDelta(node, epoch string, after int64) (observation.Delta, error) {
	s.flushToRead()
	own, err := s.DBEpoch()
	d := observation.Delta{NodeID: node, Epoch: own, Rows: []observation.Row{}}
	if err != nil {
		return d, err
	}
	if epoch != own {
		after = 0
	}
	d.Cursor = after
	rows, err := s.core.Query("SELECT data FROM site_observations WHERE node=? AND epoch=? AND seq>? ORDER BY seq LIMIT 257", node, own, after)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	now := s.now()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return d, err
		}
		var o observation.Row
		if err := json.Unmarshal([]byte(raw), &o); err != nil {
			return d, err
		}
		if len(d.Rows) == 256 {
			d.More = true
			break
		}
		o.AgeMS = min(int64(365*24*time.Hour/time.Millisecond), max(int64(0), now.Sub(o.CheckedAt).Milliseconds()))
		if o.CheckedAt.After(now.Add(time.Minute)) {
			o.AgeMS = max(o.IntervalMS*4, int64(time.Hour/time.Millisecond))
		}
		d.Rows = append(d.Rows, o)
		d.Cursor = o.Seq
	}
	return d, rows.Err()
}
func (s *Store) SiteObservationCursor(node string) (string, int64) {
	var epoch string
	var seq int64
	_ = s.core.QueryRow("SELECT epoch,seq FROM site_observation_cursors WHERE node=?", node).Scan(&epoch, &seq)
	return epoch, seq
}

// ApplySiteObservationDelta accepts only a directly authenticated source's rows.
func (s *Store) ApplySiteObservationDelta(node string, d observation.Delta) error {
	if err := validDelta(node, d); err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.core.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var oldEpoch string
	var oldSeq int64
	err = tx.QueryRow("SELECT epoch,seq FROM site_observation_cursors WHERE node=?", node).Scan(&oldEpoch, &oldSeq)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if oldEpoch == d.Epoch && d.Cursor < oldSeq {
		return fmt.Errorf("observation cursor regressed")
	}
	if oldEpoch != d.Epoch {
		if _, err := tx.Exec("DELETE FROM site_observations WHERE node=?", node); err != nil {
			return err
		}
		oldSeq = 0
	}
	for _, o := range d.Rows {
		if o.Seq <= oldSeq {
			continue
		}
		o.ReceivedAt = s.now()
		o.Stale = false
		b, err := json.Marshal(o)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO site_observations(node,monitor,epoch,seq,data) VALUES(?,?,?,?,?) ON CONFLICT(node,monitor) DO UPDATE SET epoch=excluded.epoch,seq=excluded.seq,data=excluded.data", node, o.MonitorID, o.Epoch, o.Seq, string(b)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO site_observation_cursors(node,epoch,seq) VALUES(?,?,?) ON CONFLICT(node) DO UPDATE SET epoch=excluded.epoch,seq=excluded.seq", node, d.Epoch, d.Cursor); err != nil {
		return err
	}
	return tx.Commit()
}

// validDelta checks that a delta comes from node, is in order and is sane.
func validDelta(node string, d observation.Delta) error {
	epoch, err := hex.DecodeString(d.Epoch)
	if err != nil || len(epoch) != 16 || d.NodeID != node || len(d.Rows) > 256 || d.Cursor < 0 {
		return fmt.Errorf("invalid observation source")
	}
	prevSeq := int64(0)
	for _, o := range d.Rows {
		if o.NodeID != node || o.Epoch != d.Epoch || o.Seq <= prevSeq || o.Seq > d.Cursor || o.IntervalMS <= 0 || o.AgeMS < 0 || o.AgeMS > int64(365*24*time.Hour/time.Millisecond) || o.MonitorID == "" || len(o.Error) > 2048 {
			return fmt.Errorf("invalid observation row")
		}
		if o.Status != "up" && o.Status != "down" && o.Status != "unknown" && o.Status != "paused" {
			return fmt.Errorf("invalid observation status")
		}
		prevSeq = o.Seq
	}
	return nil
}

func (s *Store) SiteObservationSnapshot(monitor, defhash string, sites []string, now time.Time) (*observation.Snapshot, error) {
	if len(sites) == 0 {
		return nil, nil
	}
	// Each alert asks for its monitor: with hundreds at once the pages would
	// find no connection left.
	s.alertReads <- struct{}{}
	defer func() { <-s.alertReads }()
	rows, err := s.SiteRows(monitor)
	if err != nil {
		return nil, err
	}
	return SiteSnapshot(rows[monitor], monitor, defhash, sites, now), nil
}

// SiteRows returns what every site saw last of a monitor, by monitor; of all
// of them with "", for a list, which would otherwise ask for one after the
// other.
func (s *Store) SiteRows(monitor string) (map[string][]observation.Row, error) {
	// What waits to be written is taken before the read: a row written in
	// between is in one of the two.
	waiting := s.seen.of(monitor)
	q, args := "SELECT data FROM site_observations", []any(nil)
	if monitor != "" {
		q, args = q+" WHERE monitor=?", []any{monitor}
	}
	rows, err := s.core.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]observation.Row{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var o observation.Row
		if err := json.Unmarshal(raw, &o); err != nil {
			return nil, err
		}
		out[o.MonitorID] = append(out[o.MonitorID], o)
	}
	for _, o := range waiting {
		out[o.MonitorID] = append(out[o.MonitorID], o)
	}
	return out, rows.Err()
}

// SiteSnapshot is what the sites saw last of one monitor, from its rows; of
// two rows of a site the later one counts.
func SiteSnapshot(rows []observation.Row, monitor, defhash string, sites []string, now time.Time) *observation.Snapshot {
	have := map[string]observation.Row{}
	for _, o := range rows {
		if o.DefHash == defhash && !o.CheckedAt.Before(have[o.NodeID].CheckedAt) {
			have[o.NodeID] = o
		}
	}
	out := &observation.Snapshot{TakenAt: now, Rows: []observation.Row{}}
	names := append([]string(nil), sites...)
	sort.Strings(names)
	for _, site := range names {
		o, ok := have[site]
		if !ok {
			o = observation.Row{NodeID: site, MonitorID: monitor, Status: "unknown", Stale: true}
		} else if o.Status == "paused" {
			// A paused monitor does not run periodic probes, so it stays
			// paused rather than aging into stale.
			o.Stale = o.ReceivedAt.After(now.Add(time.Second))
		} else {
			age := o.AgeMS + max(int64(0), now.Sub(o.ReceivedAt).Milliseconds())
			// Stale after three checks it should have made, and never
			// sooner than ObservationStaleFloor: a 10 s check must not
			// flicker to unknown on a short network hiccup.
			limit := max(3*o.IntervalMS, ObservationStaleFloor.Milliseconds())
			o.Stale = o.IntervalMS <= 0 || age > limit || o.ReceivedAt.After(now.Add(time.Second))
		}
		out.Rows = append(out.Rows, o)
	}
	return out
}

// ObservationStaleFloor is the least time without word from a site before
// its observation of a monitor counts as stale.
const ObservationStaleFloor = 3 * time.Minute

func (s *Store) PruneObservationConfig(monitors map[string]string, sites map[string]bool) error {
	s.flushToRead()
	rows, err := s.core.Query("SELECT node,monitor,data FROM site_observations")
	if err != nil {
		return err
	}
	type key struct{ node, monitor string }
	obsolete := []key{}
	for rows.Next() {
		var node, monitor, data string
		if err := rows.Scan(&node, &monitor, &data); err != nil {
			rows.Close()
			return err
		}
		var o observation.Row
		_ = json.Unmarshal([]byte(data), &o)
		if hash, ok := monitors[monitor]; !ok || !sites[node] || hash != o.DefHash {
			obsolete = append(obsolete, key{node, monitor})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, k := range obsolete {
		if _, err := s.core.Exec("DELETE FROM site_observations WHERE node=? AND monitor=?", k.node, k.monitor); err != nil {
			return err
		}
	}
	return nil
}

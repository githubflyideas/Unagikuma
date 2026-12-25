package store

import (
	"time"

	"github.com/githubflyideas/unagikuma/internal/valuerule"
)

// SetValueSpans says how long the values of each monitor are needed; the
// clean-up drops older ones, and those of a monitor not named.
func (s *Store) SetValueSpans(m map[string]time.Duration) { s.valueSpans.Store(&m) }

// pruneValues drops the values no rule needs any more, monitor by monitor:
// one that compares with last month does not keep a month of all others.
func (s *Store) pruneValues(now time.Time) error {
	spans := s.valueSpans.Load()
	if spans == nil {
		return nil // nothing applied yet: what is needed is not known
	}
	rows, err := s.core.Query(`SELECT DISTINCT monitor FROM value_samples`)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range names {
		if err := s.prune(pruneStep{s.core, true, "value_samples", "rowid", "monitor=? AND at<?", []any{n, ms(now.Add(-(*spans)[n]))}}); err != nil {
			return err
		}
	}
	return nil
}

// ValueSamples returns the values monitors' rules judged since a time, by
// monitor and the definition that produced them, oldest first.
func (s *Store) ValueSamples(since time.Time) (map[string]map[string][]valuerule.Sample, error) {
	rows, err := s.core.Query(`SELECT monitor,def_hash,at,v FROM value_samples WHERE at>=? ORDER BY monitor,at`, ms(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string][]valuerule.Sample{}
	for rows.Next() {
		var name, hash string
		var at int64
		var v float64
		if err := rows.Scan(&name, &hash, &at, &v); err != nil {
			return nil, err
		}
		if out[name] == nil {
			out[name] = map[string][]valuerule.Sample{}
		}
		out[name][hash] = append(out[name][hash], valuerule.Sample{At: fromMS(at), V: v})
	}
	return out, rows.Err()
}

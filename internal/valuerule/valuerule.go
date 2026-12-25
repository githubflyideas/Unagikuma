// Package valuerule judges a number a check reads (a temperature, a port's
// traffic, a value in a JSON reply) by the same rules for every kind of
// check: fixed limits, a change against a reference (the previous sample,
// or the same time a day earlier), a floor below which changes do not
// count, and how long a breach must last. Counters (bytes on a port) are
// turned into rates first; a counter that goes backwards (wrapped, or the
// device restarted) costs one sample and never an alert.
package valuerule

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Level is the outcome of one judgement.
type Level int

const (
	OK       Level = iota
	Learning       // no reference yet: nothing is judged
	Skip           // no value this round (first counter sample, wrap)
	Missing        // the check reported no value at all: the rules cannot work
	Warn
	Crit
)

// BoundOp selects how a sample is compared against Bound.X.
type BoundOp uint8

const (
	OpGT BoundOp = iota // > (default for bare limits)
	OpGE                // >=
	OpLT                // <
	OpLE                // <=
	OpEQ                // = / ==
	OpNE                // !=
)

// Bound is a single numeric breach limit (for example >10, <=5, =0, !=200).
type Bound struct {
	X     float64
	Below bool // "<10" / "<=10"
	Incl  bool // "<=10" / ">=10"
	Op    BoundOp
}

func (b Bound) op() BoundOp {
	if b.Op != OpGT {
		return b.Op
	}
	switch {
	case b.Below && b.Incl:
		return OpLE
	case b.Below:
		return OpLT
	case b.Incl:
		return OpGE
	default:
		return OpGT
	}
}

func (b Bound) breached(v float64) bool {
	switch b.op() {
	case OpGE:
		return v >= b.X
	case OpLT:
		return v < b.X
	case OpLE:
		return v <= b.X
	case OpEQ:
		return v == b.X
	case OpNE:
		return v != b.X
	default:
		return v > b.X
	}
}

// A Field is a named number a check reads (a field of an application's
// page), which a condition may name.
type Field struct {
	Unit    string // the unit its limits are written in
	Counter bool   // a total that only grows: judged by its rate
}

// Fields resolves the names a condition may use; nil when the check has
// no named numbers.
type Fields func(name string) (Field, bool)

// A Term is one comparison of a condition: busy>50, free<1GB.
type Term struct {
	Name  string
	Field Field
	Bound Bound
}

// A Cond combines two to MaxTerms comparisons with one joiner, all "and"
// or all "or": busy>50 and queue>100. It is the value of warn= or crit=
// in place of a single limit.
type Cond struct {
	Terms []Term
	Or    bool
	Text  string
}

// MaxTerms is how many comparisons one condition holds.
const MaxTerms = 4

// Rules are the options of one monitor.
type Rules struct {
	WarnCond, CritCond *Cond
	// Value names the number judged: "" (the check's own value), for a
	// network port "in", "out" or "util", for a ping "loss", "jitter" or
	// "rtt" (the check puts that one in its "value" metric).
	Value      string
	Warn, Crit *Bound
	Change     float64       // fraction (0.5 = 50%); 0 = off
	Compare    time.Duration // 0 = the previous sample
	Min        float64       // below this on both sides, changes do not count
	For        time.Duration // a breach must last this long
	Direction  string        // up | down | both
	Unit       string        // shown with the value
}

// Keys are the options a monitor takes for the rules.
var Keys = []string{"value", "warn", "crit", "change", "compare", "min", "for", "direction"}

// Active reports whether any rule is set.
func (r *Rules) Active() bool {
	return r != nil && (r.Warn != nil || r.Crit != nil || r.WarnCond != nil || r.CritCond != nil || r.Change > 0)
}

// ParseWith reads the rules from a monitor's options (get returns "" for
// an option that is not set). unit is the unit of the check's own value.
// For a check whose numbers have names (fields), warn= and crit= may be a
// condition on several of them.
func ParseWith(get func(string) string, unit string, fields Fields) (*Rules, error) {
	r := &Rules{Value: get("value"), Direction: "both", Unit: unit}
	switch r.Value {
	case "":
	case "in", "out":
		r.Unit = "bps"
	case "util", "loss":
		r.Unit = "%"
	case "jitter", "rtt":
		r.Unit = "s"
	default:
		return nil, fmt.Errorf("value must be in, out or util (a port), or loss, jitter or rtt (a ping), got %q", r.Value)
	}
	var err error
	for _, k := range []string{"warn", "crit"} {
		v := get(k)
		if !isCondition(v) {
			if i := strings.IndexAny(v, "<>=!"); i > 0 && strings.Trim(v[:i], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_ ") == "" && strings.TrimSpace(v[:i]) != "" {
				return nil, fmt.Errorf("%s: %q compares one field: name it with field= and write the limit alone, or join two comparisons with and / or", k, v)
			}
			continue
		}
		c, err := parseCond(v, r.Unit, fields)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", k, err)
		}
		if k == "warn" {
			r.WarnCond = c
		} else {
			r.CritCond = c
		}
	}
	if r.WarnCond == nil {
		if r.Warn, err = parseBound(get("warn"), r.Unit); err != nil {
			return nil, fmt.Errorf("warn: %w", err)
		}
	}
	if r.CritCond == nil {
		if r.Crit, err = parseBound(get("crit"), r.Unit); err != nil {
			return nil, fmt.Errorf("crit: %w", err)
		}
	}
	if err := checkWarnCrit(r.Warn, r.WarnCond, r.Crit, r.CritCond, get("warn"), get("crit")); err != nil {
		return nil, err
	}
	if v := get("change"); v != "" {
		f, err := ParseNumber(strings.TrimSuffix(v, "%"))
		if err != nil || f <= 0 {
			return nil, fmt.Errorf("change must be a percentage such as 50%%, got %q", v)
		}
		r.Change = f / 100
	}
	if v := get("compare"); v != "" && v != "previous" {
		d, err := ParseSpan(v)
		if err != nil || d < 0 {
			return nil, fmt.Errorf("compare must be previous, or a time such as 24h, got %q", v)
		}
		if d > MaxSpan {
			return nil, fmt.Errorf("compare=%s is too long: at most 30d", v)
		}
		if d > time.Minute { // a minute or less is the previous sample
			r.Compare = d
		}
	}
	if v := get("min"); v != "" {
		f, err := ParseQuantity(v, r.Unit)
		if err != nil || f < 0 {
			if err == nil {
				err = errors.New("must not be negative")
			}
			return nil, fmt.Errorf("min: %w", err)
		}
		r.Min = f
	}
	if v := get("for"); v != "" {
		d, err := ParseSpan(v)
		if err != nil || d < 0 {
			return nil, fmt.Errorf("for must be a time such as 5m, got %q", v)
		}
		if d > MaxSpan {
			return nil, fmt.Errorf("for=%s is too long: at most 30d", v)
		}
		r.For = d
	}
	if v := get("direction"); v != "" {
		if v != "up" && v != "down" && v != "both" {
			return nil, fmt.Errorf("direction must be up, down or both, got %q", v)
		}
		r.Direction = v
	}
	if (r.Compare > 0 || r.Min > 0) && r.Change == 0 {
		return nil, errors.New("compare and min apply to change, which is not set")
	}
	if get("direction") != "" && r.Change == 0 {
		return nil, errors.New("direction applies to change, which is not set")
	}
	if r.For > 0 && !r.Active() {
		return nil, errors.New("for applies to warn, crit or change, and none is set")
	}
	// A value cannot fall by more than all of itself.
	if r.Change > 1 && r.Direction == "down" {
		return nil, fmt.Errorf("change %s with direction=down can never happen: a value falls by 100%% at most", get("change"))
	}
	return r, nil
}

// checkBounds refuses limits that cannot work together. On the same side
// the severe one must lie further out, or the other can never show. On
// opposite sides there must be a value between them that is fine.
func isOrderingOp(op BoundOp) bool {
	return op == OpGT || op == OpGE || op == OpLT || op == OpLE
}

// samplePoints returns one representative number from every open interval
// and boundary induced by xs, making real-line checks over <, <=, >, >=,
// = and != exact.
func samplePoints(xs []float64) []float64 {
	cp := append([]float64(nil), xs...)
	sort.Float64s(cp)
	uniq := cp[:0]
	for _, x := range cp {
		if len(uniq) == 0 || x != uniq[len(uniq)-1] {
			uniq = append(uniq, x)
		}
	}
	if len(uniq) == 0 {
		return []float64{0}
	}
	step := func(x float64) float64 {
		d := math.Abs(x) * 0.5
		if d < 1 {
			d = 1
		}
		return d
	}
	pts := make([]float64, 0, len(uniq)*2+1)
	pts = append(pts, uniq[0]-step(uniq[0]))
	for i, x := range uniq {
		pts = append(pts, x)
		if i+1 < len(uniq) {
			pts = append(pts, x+(uniq[i+1]-x)/2)
		}
	}
	pts = append(pts, uniq[len(uniq)-1]+step(uniq[len(uniq)-1]))
	return pts
}

func evalBounds(bs []Bound, orJoin bool, v float64) bool {
	if orJoin {
		for _, b := range bs {
			if b.breached(v) {
				return true
			}
		}
		return false
	}
	for _, b := range bs {
		if !b.breached(v) {
			return false
		}
	}
	return len(bs) > 0
}

func checkSameFieldBounds(label string, bs []Bound, orJoin bool) error {
	if len(bs) < 2 {
		return nil
	}
	type key struct {
		op BoundOp
		x  float64
	}
	seen := map[key]bool{}
	uppers, lowers := 0, 0
	xs := make([]float64, 0, len(bs))
	for _, b := range bs {
		op := b.op()
		k := key{op, b.X}
		if seen[k] {
			return fmt.Errorf("%s: duplicate comparison %s%g", label, side(&b), b.X)
		}
		seen[k] = true
		switch op {
		case OpGT, OpGE:
			uppers++
			if uppers > 1 {
				return fmt.Errorf("%s: write at most one upper bound (> or >=)", label)
			}
		case OpLT, OpLE:
			lowers++
			if lowers > 1 {
				return fmt.Errorf("%s: write at most one lower bound (< or <=)", label)
			}
		}
		xs = append(xs, b.X)
	}
	pts := samplePoints(xs)
	matched := 0
	for _, v := range pts {
		if evalBounds(bs, orJoin, v) {
			matched++
		}
	}
	if matched == 0 {
		return fmt.Errorf("%s: comparisons can never match together", label)
	}
	if matched == len(pts) {
		return fmt.Errorf("%s: comparisons always match every value", label)
	}
	return nil
}

func checkWarnCrit(w *Bound, wc *Cond, c *Bound, cc *Cond, ws, cs string) error {
	if (w == nil && wc == nil) || (c == nil && cc == nil) {
		return nil
	}
	if w != nil && c != nil {
		return checkBounds(w, c, ws, cs)
	}
	// When both sides target the monitor's single primary value, make sure
	// warn can still show before crit and some value remains healthy.
	wPrimary := w != nil || (wc != nil && condNeedsPrimary(wc))
	cPrimary := c != nil || (cc != nil && condNeedsPrimary(cc))
	if !wPrimary || !cPrimary {
		return nil
	}
	var xs []float64
	addBound := func(b *Bound) { xs = append(xs, b.X) }
	addCond := func(cd *Cond) {
		for _, tm := range cd.Terms {
			xs = append(xs, tm.Bound.X)
		}
	}
	match := func(b *Bound, cd *Cond, v float64) bool {
		if b != nil {
			return b.breached(v)
		}
		bs := make([]Bound, len(cd.Terms))
		for i, tm := range cd.Terms {
			bs[i] = tm.Bound
		}
		return evalBounds(bs, cd.Or, v)
	}
	if w != nil {
		addBound(w)
	} else {
		addCond(wc)
	}
	if c != nil {
		addBound(c)
	} else {
		addCond(cc)
	}
	anyOK, warnOnly := false, false
	for _, v := range samplePoints(xs) {
		wb, cb := match(w, wc, v), match(c, cc, v)
		if !wb && !cb {
			anyOK = true
		}
		if wb && !cb {
			warnOnly = true
		}
	}
	if !warnOnly {
		return fmt.Errorf("warn can never show: crit already matches every warn value (warn %s, crit %s)", ws, cs)
	}
	if !anyOK {
		return fmt.Errorf("no value would be fine: warn %s and crit %s cover every value", ws, cs)
	}
	return nil
}

func checkBounds(w, c *Bound, ws, cs string) error {
	if w == nil || c == nil {
		return nil
	}
	wo, co := w.op(), c.op()
	if !isOrderingOp(wo) || !isOrderingOp(co) {
		if wo == co && w.X == c.X {
			return fmt.Errorf("warn can never show: crit is reached at the same value (warn %s, crit %s)", ws, cs)
		}
		anyOK, warnOnly := false, false
		for _, v := range samplePoints([]float64{w.X, c.X}) {
			wb, cb := w.breached(v), c.breached(v)
			if !wb && !cb {
				anyOK = true
			}
			if wb && !cb {
				warnOnly = true
			}
		}
		if !warnOnly {
			return fmt.Errorf("warn can never show: crit is reached at the same value (warn %s, crit %s)", ws, cs)
		}
		if !anyOK {
			return fmt.Errorf("no value would be fine: warn %s and crit %s leave nothing between them", ws, cs)
		}
		return nil
	}
	if w.Below == c.Below {
		s := "above"
		if w.Below {
			s = "below"
		}
		if (!w.Below && c.X < w.X) || (w.Below && c.X > w.X) {
			return fmt.Errorf("crit must be further %s than warn (warn %s, crit %s)", s, ws, cs)
		}
		// The same number: warn only shows when it includes the number and
		// crit does not.
		if c.X == w.X && !(w.Incl && !c.Incl) {
			return fmt.Errorf("warn can never show: crit is reached at the same value (warn %s, crit %s)", ws, cs)
		}
		return nil
	}
	low, high := w, c // low: breached below it; high: breached above it
	if c.Below {
		low, high = c, w
	}
	if high.X < low.X || (high.X == low.X && (high.Incl || low.Incl)) {
		return fmt.Errorf("no value would be fine: warn %s and crit %s leave nothing between them", ws, cs)
	}
	return nil
}

// HasNamedCond reports whether v is a multi-term condition whose terms
// explicitly name fields (such as "connected_clients>100 and used_memory>1GB").
func HasNamedCond(v string) bool {
	parts := splitJoiner(v)
	if parts == nil {
		return false
	}
	for i := 0; i < len(parts); i += 2 {
		p := strings.TrimSpace(parts[i])
		if strings.IndexAny(p, "<>=!") <= 0 {
			return false
		}
	}
	return true
}

// isCondition reports whether a limit is written as a condition (it holds
// the word and, or or).
func isCondition(v string) bool {
	return splitJoiner(v) != nil || strings.Contains(strings.ToLower(v), " and ") || strings.Contains(strings.ToLower(v), " or ")
}

// splitJoiner cuts v at every " and " or " or " (any case), giving the
// parts and the joiners found.
func splitJoiner(v string) []string {
	parts := []string{}
	rest := v
	for {
		lo := strings.ToLower(rest)
		ia, io := strings.Index(lo, " and "), strings.Index(lo, " or ")
		i, w := ia, 5
		if ia < 0 || (io >= 0 && io < ia) {
			i, w = io, 4
		}
		if i < 0 {
			parts = append(parts, strings.TrimSpace(rest))
			break
		}
		parts = append(parts, strings.TrimSpace(rest[:i]), strings.ToLower(strings.TrimSpace(rest[i:i+w])))
		rest = rest[i+w:]
	}
	if len(parts) == 1 {
		return nil
	}
	return parts
}

func hasCompPrefix(s string) bool {
	for _, op := range []string{"<=", ">=", "!=", "==", "=", "<", ">"} {
		if strings.HasPrefix(s, op) {
			return true
		}
	}
	return false
}

// parseCond reads either named-field conditions ("busy>50 and queue>=100")
// or single-value conditions ("<18 or >28"): two to MaxTerms comparisons,
// one joiner throughout, using <, <=, >, >=, =/== or !=.
func parseCond(v, defaultUnit string, fields Fields) (*Cond, error) {
	parts := splitJoiner(v)
	if parts == nil {
		return nil, fmt.Errorf("want a condition such as busy>50 and queue>100, got %q", v)
	}
	c := &Cond{Text: strings.Join(strings.Fields(v), " ")}
	hasNamed, hasUnnamed := false, false
	for i, p := range parts {
		if i%2 == 1 {
			or := p == "or"
			if i == 1 {
				c.Or = or
			} else if or != c.Or {
				return nil, errors.New("use only and, or only or, in one condition: mixing them has no single meaning without brackets")
			}
			continue
		}
		t, err := parseTerm(p, defaultUnit, fields)
		if err != nil {
			return nil, err
		}
		if t.Name == "" {
			hasUnnamed = true
		} else {
			hasNamed = true
		}
		c.Terms = append(c.Terms, t)
	}
	if hasNamed && hasUnnamed {
		return nil, errors.New("either name a field on every comparison or omit the field on all of them")
	}
	if len(c.Terms) > MaxTerms {
		return nil, fmt.Errorf("a condition holds at most %d comparisons", MaxTerms)
	}
	byField := map[string][]Bound{}
	var order []string
	for _, t := range c.Terms {
		if _, ok := byField[t.Name]; !ok {
			order = append(order, t.Name)
		}
		byField[t.Name] = append(byField[t.Name], t.Bound)
	}
	for _, name := range order {
		label := name
		if label == "" {
			label = "value"
		}
		if err := checkSameFieldBounds(label, byField[name], c.Or); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func parseTerm(p, defaultUnit string, fields Fields) (Term, error) {
	p = strings.TrimSpace(p)
	i := strings.IndexAny(p, "<>=!")
	if i < 0 {
		return Term{}, fmt.Errorf("want a comparison such as >10 or field>10, got %q", p)
	}
	if i == 0 {
		if !hasCompPrefix(p) {
			return Term{}, fmt.Errorf("%q: compare with <, <=, >, >=, = or !=", p)
		}
		b, err := parseBound(p, defaultUnit)
		if err != nil {
			return Term{}, err
		}
		if b == nil {
			return Term{}, fmt.Errorf("%q has no limit", p)
		}
		return Term{Field: Field{Unit: defaultUnit}, Bound: *b}, nil
	}
	if fields == nil {
		return Term{}, errors.New("a condition names fields of an application page, and this check has none")
	}
	name, rest := strings.TrimSpace(p[:i]), strings.TrimSpace(p[i:])
	f, ok := fields(name)
	if !ok {
		return Term{}, fmt.Errorf("%q is not a field of this check", name)
	}
	if !hasCompPrefix(rest) {
		return Term{}, fmt.Errorf("%q: compare with <, <=, >, >=, = or !=", p)
	}
	b, err := parseBound(rest, f.Unit)
	if err != nil {
		return Term{}, fmt.Errorf("%s: %w", name, err)
	}
	if b == nil {
		return Term{}, fmt.Errorf("%q has no limit", p)
	}
	return Term{Name: name, Field: f, Bound: *b}, nil
}

func parseBound(v, unit string) (*Bound, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	b := &Bound{}
	switch {
	case strings.HasPrefix(v, "<="):
		b.Op, b.Below, b.Incl, v = OpLE, true, true, v[2:]
	case strings.HasPrefix(v, ">="):
		b.Op, b.Incl, v = OpGE, true, v[2:]
	case strings.HasPrefix(v, "!="):
		b.Op, v = OpNE, v[2:]
	case strings.HasPrefix(v, "=="):
		b.Op, v = OpEQ, v[2:]
	case strings.HasPrefix(v, "="):
		b.Op, v = OpEQ, v[1:]
	case strings.HasPrefix(v, "<"):
		b.Op, b.Below, v = OpLT, true, v[1:]
	default:
		b.Op, v = OpGT, strings.TrimPrefix(v, ">")
	}
	v = strings.TrimSpace(v)
	f, err := ParseQuantity(v, unit)
	if err != nil {
		return nil, err
	}
	b.X = f
	if unit == "%" && f > 100 {
		return nil, fmt.Errorf("%q can never be reached: a percentage does not exceed 100", v)
	}
	if b.Op == OpLT && f == 0 && NeverNegative(unit) {
		return nil, fmt.Errorf("%q can never be reached: this value is never below zero", "<"+v)
	}
	return b, nil
}

// ParseQuantity reads a limit for a value measured in unit: "bps", "%",
// "°C", "B" (bytes), "s" (seconds), "1" (a plain count or ratio), or ""
// when what the value measures is not known. A unit written with the
// number must measure the same thing as the value: 500Mbps is not a
// percentage and 80% is not a count, which would otherwise be converted
// quietly into a limit that can never be reached. A limit below zero is
// refused for a value that is never negative.
func ParseQuantity(v, unit string) (float64, error) {
	want := unitKind[unit]
	if want == "time" {
		// m is minutes here, never mega: 5m on a time value is 300 s.
		return parseSeconds(v)
	}
	f, err := ParseNumber(v)
	if err != nil {
		return 0, err
	}
	if want == "" {
		return f, nil
	}
	i := 0
	t := strings.TrimSpace(v)
	for i < len(t) && (t[i] == '-' || t[i] == '+' || t[i] == '.' || (t[i] >= '0' && t[i] <= '9') || t[i] == 'e' && i > 0 && i+1 < len(t) && (t[i+1] >= '0' && t[i+1] <= '9' || t[i+1] == '-')) {
		i++
	}
	suffix := strings.ToLower(strings.TrimSpace(t[i:]))
	got := unitClass[suffix]
	if got != "plain" && got != "scale" && got != want {
		return 0, fmt.Errorf("%q is %s, but this value is %s", v, article(got), article(want))
	}
	if want == "temperature" && f < -273.15 {
		return 0, fmt.Errorf("%q is below absolute zero", v)
	}
	if f < 0 && want != "temperature" {
		return 0, fmt.Errorf("%q is below zero, which this value never is", v)
	}
	return f, nil
}

// unitKind says what a value's unit measures.
var unitKind = map[string]string{"bps": "rate", "%": "percent", "°C": "temperature", "B": "size", "s": "time", "1": "count", "/s": "count"}

// NeverNegative reports whether a value in unit is never below zero.
func NeverNegative(unit string) bool { k := unitKind[unit]; return k != "" && k != "temperature" }

func article(class string) string {
	switch class {
	case "":
		return "another kind of quantity"
	case "count":
		return "a plain number"
	}
	return "a " + class
}

// unitClass says what each unit measures.
var unitClass = map[string]string{
	"": "plain", "%": "percent", "°c": "temperature", "c": "temperature", "℃": "temperature",
	"ms": "time", "s": "time",
	"bps": "rate", "kbps": "rate", "mbps": "rate", "gbps": "rate", "tbps": "rate",
	"b": "size", "kb": "size", "mb": "size", "gb": "size", "tb": "size",
	"k": "scale", "m": "scale", "g": "scale",
}

// ParseSpan reads a length of time: Go's durations plus days, so 1d12h is
// 36 hours (not 13, nor an error).
//
// The number of days is bounded, or the sum would not fit.
func ParseSpan(v string) (time.Duration, error) {
	v = strings.TrimSpace(v)
	var days time.Duration
	if i := strings.IndexByte(v, 'd'); i > 0 {
		n, err := strconv.Atoi(v[:i])
		if err != nil || n > maxSpanDays || n < -maxSpanDays {
			return 0, fmt.Errorf("want a time such as 90s, 5m, 2h or 1d12h, got %q", v)
		}
		days, v = time.Duration(n)*24*time.Hour, v[i+1:]
		if v == "" {
			return days, nil
		}
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("want a time such as 90s, 5m, 2h or 1d12h, got %q", v)
	}
	return days + d, nil
}

// parseSeconds reads a limit for a value in seconds: a plain number is
// seconds; ms, s, m (minutes), h and d are times.
func parseSeconds(v string) (float64, error) {
	t := strings.TrimSpace(v)
	if f, err := strconv.ParseFloat(t, 64); err == nil {
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			return 0, fmt.Errorf("want a time such as 300, 500ms, 5m or 2h, got %q", v)
		}
		return f, nil
	}
	if strings.HasSuffix(t, "ms") && !strings.ContainsAny(t[:len(t)-2], "hdms") {
		f, err := strconv.ParseFloat(t[:len(t)-2], 64)
		if err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, fmt.Errorf("want a time such as 300, 500ms, 5m or 2h, got %q", v)
		}
		return f / 1000, nil
	}
	d, err := ParseSpan(t)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%q is not a time: write 300 (seconds), 500ms, 5m or 2h", v)
	}
	return d.Seconds(), nil
}

// ParseNumber reads a number with an optional unit: 80, 80%, 1.5GB,
// 100Mbps, 35°C. Rates are in bits per second, sizes in bytes.
func ParseNumber(v string) (float64, error) {
	v = strings.TrimSpace(v)
	i := 0
	for i < len(v) && (v[i] == '-' || v[i] == '+' || v[i] == '.' || (v[i] >= '0' && v[i] <= '9') || v[i] == 'e' && i > 0 && i+1 < len(v) && (v[i+1] >= '0' && v[i+1] <= '9' || v[i+1] == '-')) {
		i++
	}
	f, err := strconv.ParseFloat(v[:i], 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("want a number, got %q", v)
	}
	raw := strings.TrimSpace(v[i:])
	// Gb, Mb, kb, b: bits or bytes? Network people mean bits, the old
	// reading was bytes. Refused rather than guessed: 1GB is bytes, 1Gbps a rate.
	if len(raw) > 0 && raw[len(raw)-1] == 'b' && (len(raw) == 1 || raw[len(raw)-2] != 'p') {
		return 0, fmt.Errorf("%q: write B for bytes (1GB) or bps for a rate (1Gbps); a small b is ambiguous", v)
	}
	unit := strings.ToLower(raw)
	mul, ok := units[unit]
	if !ok {
		return 0, fmt.Errorf("unknown unit %q", v[i:])
	}
	return f * mul, nil
}

var units = map[string]float64{
	"": 1, "%": 1, "°c": 1, "c": 1, "℃": 1, "ms": 1, "s": 1000,
	"bps": 1, "kbps": 1e3, "mbps": 1e6, "gbps": 1e9, "tbps": 1e12,
	"b": 1, "kb": 1 << 10, "mb": 1 << 20, "gb": 1 << 30, "tb": 1 << 40,
	"k": 1e3, "m": 1e6, "g": 1e9,
}

// Format writes v with its unit in a readable size: 9.2 Gbps, 41 °C.
func Format(v float64, unit string) string {
	num := func(x float64) string {
		s := strconv.FormatFloat(x, 'f', 2, 64)
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		if s == "-0" {
			s = "0"
		}
		return s
	}
	switch unit {
	case "bps":
		for _, u := range []struct {
			n string
			f float64
		}{{"Tbps", 1e12}, {"Gbps", 1e9}, {"Mbps", 1e6}, {"Kbps", 1e3}} {
			if math.Abs(v) >= u.f {
				return num(v/u.f) + " " + u.n
			}
		}
		return num(v) + " bps"
	case "%":
		return num(v) + "%"
	case "/s":
		return num(v) + "/s"
	case "", "1":
		return num(v)
	case "B":
		for _, u := range []struct {
			n string
			f float64
		}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
			if math.Abs(v) >= u.f {
				return num(v/u.f) + " " + u.n
			}
		}
		return num(v) + " B"
	}
	return num(v) + " " + unit
}

// Sample is one judged value.
type Sample struct {
	At time.Time
	V  float64
}

// Tracker holds what one monitor's rules need between rounds.
type Tracker struct {
	Rules   *Rules
	Window  time.Duration // the reference is the median over this window
	samples []Sample
	// counters: the last raw reading of each counter, for rates; exact:
	// the same for a counter given whole (SetCounter).
	counters      map[string]Sample
	exact         map[string]exactSample
	since         time.Time          // the current breach started
	speed         float64            // the port speed last seen
	termVals      map[string]float64 // this round's number of each field a condition names
	primaryVal    float64
	hasPrimary    bool
	hasNamedTerms bool
	termFound     int
	termPending   int
	termMissing   map[string]bool // named fields with no reading at all this round
}

// Load gives the tracker samples kept from before (a restart).
func (t *Tracker) Load(s []Sample) { t.samples = append(t.samples[:0], s...) }

// Samples returns the kept samples, oldest first.
func (t *Tracker) Samples() []Sample { return append([]Sample(nil), t.samples...) }

// Outcome is one judgement.
type Outcome struct {
	Level  Level
	Value  float64
	Ref    float64 // the reference compared against (0 when none)
	HasRef bool
	// Detail says what was found and why, in English: "in 9.2 Gbps, 124%
	// above 4.1 Gbps 24h ago (limit 50%)".
	Detail string
	// LearningLeft is how long until a reference exists.
	LearningLeft time.Duration
	// Sampled reports whether Value was recorded (a new sample to keep).
	Sampled bool
	// Keep: a rule needs this value later, so it is to survive a restart.
	Keep bool
}

func condNeedsPrimary(c *Cond) bool {
	if c == nil {
		return false
	}
	for _, tm := range c.Terms {
		if tm.Name == "" {
			return true
		}
	}
	return false
}

func (t *Tracker) rulesNeedPrimary() bool {
	r := t.Rules
	return r.Warn != nil || r.Crit != nil || r.Change > 0 || condNeedsPrimary(r.WarnCond) || condNeedsPrimary(r.CritCond)
}

// Observe takes one round's numbers (the check's metrics) and judges them.
// namedIncomplete reports whether a named condition cannot be fully
// judged this round: some field reported nothing (missing), or only
// counter first readings are pending.
func (t *Tracker) namedIncomplete() (missing, pending bool) {
	for _, c := range []*Cond{t.Rules.WarnCond, t.Rules.CritCond} {
		if c == nil {
			continue
		}
		for _, tm := range c.Terms {
			if tm.Name == "" {
				continue
			}
			if _, ok := t.termVals[tm.Name]; ok {
				continue
			}
			if t.termMissing[tm.Name] {
				missing = true
			} else {
				pending = true
			}
		}
	}
	return missing, pending
}

func (t *Tracker) Observe(now time.Time, m map[string]float64) Outcome {
	t.readTerms(now, m) // before anything can return: a counter's rate needs every reading
	v, ok, note := t.value(now, m)
	t.primaryVal, t.hasPrimary = v, ok
	// A named warn/crit that already holds is never masked by a missing
	// primary value or by another field still missing.
	namedBreach := t.condWhy(t.Rules.CritCond) != "" || t.condWhy(t.Rules.WarnCond) != ""
	if !ok && !namedBreach {
		needP := t.rulesNeedPrimary()
		missing, pending := t.namedIncomplete()
		if needP {
			if note == noValue {
				return Outcome{Level: Missing, Detail: "the check reported no value for these rules"}
			}
			if t.critOpen() {
				return Outcome{Level: Skip, Detail: note}
			}
			// Only a warning could fire: the check's own verdict stands.
			return Outcome{Level: OK, Detail: note}
		}
		if missing {
			return Outcome{Level: Missing, Detail: "the check reported no value for these rules"}
		}
		if pending && len(t.termVals) == 0 && t.critOpen() {
			return Outcome{Level: Skip, Detail: rateFirst}
		}
	}
	out := t.judge(now, v, ok)
	// Partial named data must not read as OK: if nothing decisive fired
	// and a named field is absent, the rules are not watching it.
	if out.Level == OK || out.Level == Learning {
		if missing, pending := t.namedIncomplete(); missing && !namedBreach {
			out.Level, out.Detail = Missing, "the check reported no value for these rules"
			out.LearningLeft = 0
		} else if pending && !namedBreach && out.Level == OK && t.critOpen() {
			out.Level, out.Detail = Skip, rateFirst
		}
	}
	if ok {
		out.Value, out.Sampled = v, true
		out.Keep = t.keep(Sample{now, v})
	}
	if ok && note != "" && out.Level < Warn {
		out.Level, out.Detail = Warn, note
	}
	return out
}

// value works out the number judged this round from the metrics.
func (t *Tracker) value(now time.Time, m map[string]float64) (float64, bool, string) {
	if t.counters == nil {
		t.counters = map[string]Sample{}
	}
	if t.exact == nil {
		t.exact = map[string]exactSample{}
	}
	// rate is a counter's growth per second, or why it has none this round.
	rate := func(key string) (float64, string) {
		if cur, ok := exactCounter(m, key); ok {
			prev, had := t.exact[key]
			t.exact[key] = exactSample{now, cur}
			dt := now.Sub(prev.At).Seconds()
			switch {
			case !had || dt <= 0:
				return 0, rateFirst
			case cur < prev.V:
				return 0, rateBack
			}
			return float64(cur-prev.V) / dt, ""
		}
		raw, ok := m[key]
		if !ok {
			return 0, rateFirst
		}
		prev, had := t.counters[key]
		t.counters[key] = Sample{now, raw}
		dt := now.Sub(prev.At).Seconds()
		switch {
		case !had || dt <= 0:
			return 0, rateFirst
		case raw < prev.V:
			return 0, rateBack
		}
		return (raw - prev.V) / dt, ""
	}
	note := ""
	if sp, ok := m["if.speed_bps"]; ok {
		if t.speed > 0 && sp > 0 && sp < t.speed {
			note = fmt.Sprintf("link speed fell from %s to %s", Format(t.speed, "bps"), Format(sp, "bps"))
		}
		t.speed = sp
	} else if _, port := m["if.in_octets"]; port {
		t.speed = 0 // not reported this round: an old speed is no measure
	}
	switch t.Rules.Value {
	case "in", "out", "util":
		if _, ok := m["if.in_octets"]; !ok {
			return 0, false, noValue // not a port check
		}
		in, why1 := rate("if.in_octets")
		out, why2 := rate("if.out_octets")
		if why1 == rateBack || why2 == rateBack {
			return 0, false, rateBack
		}
		if why1 != "" || why2 != "" {
			return 0, false, rateFirst
		}
		in, out = in*8, out*8
		switch t.Rules.Value {
		case "in":
			return in, true, note
		case "out":
			return out, true, note
		}
		if t.speed <= 0 {
			return 0, false, "the port reports no speed, so its use cannot be worked out"
		}
		return math.Max(in, out) / t.speed * 100, true, note
	}
	v, ok := m["value"]
	if !ok {
		return 0, false, noValue
	}
	if m["value.counter"] == 1 {
		// A counter only ever grows: its rate is what means something.
		r, why := rate("value")
		if why != "" {
			return 0, false, why
		}
		if t.Rules.Unit == "" || t.Rules.Unit == "1" {
			t.Rules.Unit = "/s"
		}
		return r, true, note
	}
	return v, ok, note
}

// Why a counter has no rate this round.
const (
	rateFirst = "first reading of the counter: a rate needs two"
	rateBack  = "the counter went back (the device restarted or the counter was reset): the rate starts again next round"
)

type exactSample struct {
	At time.Time
	V  uint64
}

// SetCounter puts a counter's reading into a check's metrics: as a number,
// and as its two 32-bit halves, which a float64 holds exactly. The rate is
// then worked out on the whole number, even above 2^53, where a float64
// no longer holds every value (2^53+3 would read as 2^53+4).
func SetCounter(m map[string]float64, key string, v uint64) {
	m[key] = float64(v)
	m[key+".hi"] = float64(v >> 32)
	m[key+".lo"] = float64(v & math.MaxUint32)
}

// exactCounter reads back a counter that SetCounter put in m.
func exactCounter(m map[string]float64, key string) (uint64, bool) {
	hi, ok1 := m[key+".hi"]
	lo, ok2 := m[key+".lo"]
	whole := func(f float64) bool { return f >= 0 && f <= math.MaxUint32 && f == math.Trunc(f) }
	if !ok1 || !ok2 || !whole(hi) || !whole(lo) {
		return 0, false
	}
	return uint64(hi)<<32 | uint64(lo), true
}

// noValue marks a round whose metrics hold nothing the rules can judge.
const noValue = "\x00no value"

func (t *Tracker) judge(now time.Time, v float64, hasVal bool) Outcome {
	r := t.Rules
	out := Outcome{Level: OK}
	level, why := OK, ""
	if why = t.condWhy(r.CritCond); why != "" {
		level = Crit
	} else if why = t.condWhy(r.WarnCond); why != "" {
		level = Warn
	}
	if level == Crit || !hasVal {
		// a condition already decided the worst, or only named terms are available
	} else if r.Crit != nil && r.Crit.breached(v) {
		level, why = Crit, fmt.Sprintf("%s, limit %s%s", Format(v, r.Unit), side(r.Crit), Format(r.Crit.X, r.Unit))
	} else if r.Warn != nil && r.Warn.breached(v) {
		level, why = Warn, fmt.Sprintf("%s, limit %s%s", Format(v, r.Unit), side(r.Warn), Format(r.Warn.X, r.Unit))
	}
	if hasVal && r.Change > 0 {
		ref, ok, left := t.reference(now)
		out.Ref, out.HasRef = ref, ok
		switch {
		case !ok:
			if level == OK {
				out.Level, out.LearningLeft = Learning, left
				out.Detail = fmt.Sprintf("%s; learning, a reference in %s", Format(v, r.Unit), left.Round(time.Minute))
				return out
			}
		case math.Abs(v) < r.Min && math.Abs(ref) < r.Min:
			// Both small: an idle port going from 1 to 5 is no news.
		case ref != 0:
			ch := (v - ref) / math.Abs(ref)
			up := ch > 0
			if math.Abs(ch) > r.Change && (r.Direction == "both" || (r.Direction == "up") == up) && level < Crit {
				dir := "above"
				if !up {
					dir = "below"
				}
				level, why = Warn, fmt.Sprintf("%s, %.0f%% %s %s %s (limit %.0f%%)", Format(v, r.Unit), math.Abs(ch)*100, dir,
					Format(ref, r.Unit), t.refName(), r.Change*100)
			}
		}
		if ok && v == 0 && ref > r.Min && ref > 0 && level < Warn && r.Direction != "up" {
			level, why = Warn, fmt.Sprintf("fell to 0 from %s %s", Format(ref, r.Unit), t.refName())
		}
		// From nothing to something has no percentage, but it is a change.
		if ok && ref == 0 && v > r.Min && v > 0 && level < Warn && r.Direction != "down" {
			level, why = Warn, fmt.Sprintf("%s, up from 0 %s", Format(v, r.Unit), t.refName())
		}
	}
	if level == OK {
		t.since = time.Time{}
		if hasVal {
			out.Detail = Format(v, r.Unit)
		}
		return out
	}
	if t.since.IsZero() {
		t.since = now
	}
	if now.Sub(t.since) < r.For {
		out.Detail = fmt.Sprintf("%s; for %s of %s", why, now.Sub(t.since).Round(time.Second), r.For)
		return out
	}
	out.Level, out.Detail = level, why
	return out
}

// readTerms takes this round's number of each field a condition names;
// a counter's number is its rate, so a field that is missing, or a counter
// on its first reading, has none.
func (t *Tracker) readTerms(now time.Time, m map[string]float64) {
	t.termVals = map[string]float64{}
	t.termMissing = map[string]bool{}
	t.hasNamedTerms, t.termFound, t.termPending = false, 0, 0
	if t.Rules == nil {
		return
	}
	if t.counters == nil {
		t.counters = map[string]Sample{}
	}
	visited := map[string]bool{}
	for _, c := range []*Cond{t.Rules.WarnCond, t.Rules.CritCond} {
		if c == nil {
			continue
		}
		for _, tm := range c.Terms {
			if tm.Name == "" {
				continue
			}
			t.hasNamedTerms = true
			if visited[tm.Name] {
				continue
			}
			visited[tm.Name] = true
			key := "app." + tm.Name
			raw, ok := m[key]
			if !ok {
				t.termMissing[tm.Name] = true
				continue
			}
			t.termFound++
			if !tm.Field.Counter {
				t.termVals[tm.Name] = raw
				continue
			}
			prev, had := t.counters["cond:"+tm.Name]
			t.counters["cond:"+tm.Name] = Sample{now, raw}
			if dt := now.Sub(prev.At).Seconds(); had && dt > 0 && raw >= prev.V {
				t.termVals[tm.Name] = (raw - prev.V) / dt
			} else {
				t.termPending++
			}
		}
	}
}

// critOpen reports whether crit= could hold this round but cannot be
// judged, because a number it compares is not known (a counter's first
// reading, or one that went back). Then the round is unknown: neither the
// check passing nor it failing would be true.
func (t *Tracker) critOpen() bool {
	r := t.Rules
	if r.Crit != nil && !t.hasPrimary {
		return true
	}
	c := r.CritCond
	if c == nil || t.condWhy(c) != "" {
		return false
	}
	unknown, knownFalse := false, false
	for _, tm := range c.Terms {
		v, ok := t.primaryVal, t.hasPrimary
		if tm.Name != "" {
			v, ok = t.termVals[tm.Name]
		}
		switch {
		case !ok:
			unknown = true
		case !tm.Bound.breached(v):
			knownFalse = true
		}
	}
	if !c.Or && knownFalse {
		return false // an "and" with one side known not to hold
	}
	return unknown
}

// condWhy says why a condition holds ("busy 60 >50 and queue 120 >100"),
// or "" when it does not. A comparison with no number this round does not
// hold, so an "and" cannot be confirmed and an "or" rests on the others.
func (t *Tracker) condWhy(c *Cond) string {
	if c == nil {
		return ""
	}
	var held []string
	for _, tm := range c.Terms {
		var v float64
		var ok bool
		if tm.Name == "" {
			v, ok = t.primaryVal, t.hasPrimary
		} else {
			v, ok = t.termVals[tm.Name]
		}
		if ok && tm.Bound.breached(v) {
			unit := tm.Field.Unit
			if tm.Name == "" {
				unit = t.Rules.Unit
			} else if tm.Field.Counter && (unit == "" || unit == "1") {
				unit = "/s"
			}
			if tm.Name == "" {
				held = append(held, fmt.Sprintf("%s %s%s", Format(v, unit), side(&tm.Bound), Format(tm.Bound.X, unit)))
			} else {
				held = append(held, fmt.Sprintf("%s %s %s%s", tm.Name, Format(v, unit), side(&tm.Bound), Format(tm.Bound.X, unit)))
			}
		}
	}
	if (c.Or && len(held) > 0) || (!c.Or && len(held) == len(c.Terms)) {
		joiner := " and "
		if c.Or {
			joiner = " or "
		}
		return strings.Join(held, joiner)
	}
	return ""
}

func side(b *Bound) string {
	switch b.op() {
	case OpGE:
		return ">="
	case OpLT:
		return "<"
	case OpLE:
		return "<="
	case OpEQ:
		return "="
	case OpNE:
		return "!="
	default:
		return ">"
	}
}

func (t *Tracker) refName() string {
	if t.Rules.Compare == 0 {
		return "the sample before"
	}
	return t.Rules.Compare.String() + " ago"
}

// reference is the value compared against: the previous sample, or the
// median of the samples around the same time Compare earlier.
func (t *Tracker) reference(now time.Time) (float64, bool, time.Duration) {
	if t.Rules.Compare == 0 {
		if len(t.samples) == 0 {
			return 0, false, 0
		}
		return t.samples[len(t.samples)-1].V, true, 0
	}
	at := now.Add(-t.Rules.Compare)
	half := t.Window / 2
	var vals []float64
	from := at.Add(-half)
	first := sort.Search(len(t.samples), func(i int) bool { return !t.samples[i].At.Before(from) })
	for _, s := range t.samples[first:] {
		if s.At.After(at.Add(half)) {
			break
		}
		vals = append(vals, s.V)
	}
	if len(vals) == 0 {
		left := t.Rules.Compare
		if len(t.samples) > 0 {
			left = t.samples[0].At.Add(t.Rules.Compare).Sub(now)
		}
		return 0, false, max(left, 0)
	}
	sort.Float64s(vals)
	mid := len(vals) / 2
	if len(vals)%2 == 0 {
		return (vals[mid-1] + vals[mid]) / 2, true, 0
	}
	return vals[mid], true, 0
}

// MaxSpan is the longest compare= and for=.
const MaxSpan = 30 * 24 * time.Hour

// maxSpanDays bounds the days of any time a rule reads.
const maxSpanDays = 100000

// maxSamples is about how many values a comparison holds: they are spread
// over its time, and never further apart than half of the window the
// reference is taken from.
const maxSamples = 5000

// Span is how long the values have to be kept for these rules, 0 for rules
// that need none from before. window is Tracker.Window.
func (r *Rules) Span(window time.Duration) time.Duration {
	if r.Change <= 0 {
		return 0
	}
	return r.Compare + window
}

// keep holds a value for the rules that compare with earlier ones, and
// reports whether it did.
func (t *Tracker) keep(s Sample) bool {
	span := t.Rules.Span(t.Window)
	if span == 0 {
		return false
	}
	if t.Rules.Compare == 0 {
		t.samples = append(t.samples[:0], s) // the one before is all it takes
		return true
	}
	if n := len(t.samples); n > 0 && s.At.Sub(t.samples[n-1].At) < min(span/maxSamples, t.Window/2) {
		return false
	}
	i := 0
	for i < len(t.samples) && s.At.Sub(t.samples[i].At) > span {
		i++
	}
	t.samples = append(t.samples[i:], s)
	return true
}

package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/appprofile"
)

// An APP monitor is the HTTP check with app=<profile>: the profile says
// where the application's status page is and what each number on it is,
// and the numbers become the metrics the value rules judge. field= names
// the number judged (the profile's primary one when it is not set).
// app=metrics reads any Prometheus /metrics exposition page automatically.

const (
	appMetricsID      = "metrics"
	maxDiscoverMetric = 80
	maxDiscoverLabel  = 24
)

// appOpts are the options of an APP monitor: the application's page and
// how it is fetched, then the value rules.
var appOpts = []string{"app", "field", "select", "expect", "host", "basic", "bearer", "proxy", "insecure", "user-agent",
	"cert-days", "cert-critical-days", "warn", "crit", "change", "compare", "min", "for", "direction"}

func isAutoMetrics(o opts) bool {
	return o.str("app", "") == appMetricsID
}

// appProfile is the profile a spec names, if it names one.
func appProfile(o opts) (*appprofile.Profile, bool) {
	if !o.has("app") {
		return nil, false
	}
	return appprofile.App(o.str("app", ""))
}

// appField is the field the monitor judges.
func appField(p *appprofile.Profile, o opts) (*appprofile.Field, bool) {
	return p.Field(o.str("field", p.Primary))
}

// appUnit is the unit of the number an APP monitor judges.
func appUnit(o opts) string {
	if isAutoMetrics(o) {
		return "1"
	}
	if p, ok := appProfile(o); ok {
		if f, ok := appField(p, o); ok {
			return f.LimitUnit()
		}
	}
	return ""
}

func validateApp(o opts) error {
	if !o.has("app") {
		for _, k := range []string{"field", "select"} {
			if o.has(k) {
				return fmt.Errorf("%s= goes with app=", k)
			}
		}
		return nil
	}
	if isAutoMetrics(o) {
		if o.has("json-path") || o.has("keyword") || o.has("keyword-regex") || o.has("absent") || hasAssertOpts(o) {
			return errors.New("app= reads the page itself: it cannot be combined with json-path=, keyword=, keyword-regex= or absent=")
		}
		if o.has("select") {
			if _, err := appprofile.ParseSelect(o.str("select", "")); err != nil {
				return err
			}
		}
		if field := o.str("field", ""); field != "" && !validMetricName(field) {
			return fmt.Errorf("field=%q is not a metric name (letters, digits, _ and :, not starting with a digit)", field)
		}
		// Without field= there is no judged number, so a value rule
		// would silently never fire. Say so instead of accepting it:
		// discovery first (Test now), then pick the metric to judge.
		if o.str("field", "") == "" {
			for _, k := range []string{"warn", "crit", "change"} {
				if o.has(k) {
					return fmt.Errorf("%s= judges the metric named by field=: with app=metrics, set field=<metric> first (leave both empty and use Test now to discover the page's metrics)", k)
				}
			}
		}
		return nil
	}
	p, ok := appProfile(o)
	if !ok {
		return fmt.Errorf("unknown app %q (metrics, %s)", o.str("app", ""), strings.Join(appprofile.IDs(), ", "))
	}
	if o.has("json-path") || o.has("keyword") || o.has("keyword-regex") || o.has("absent") || hasAssertOpts(o) {
		return errors.New("app= reads the page itself: it cannot be combined with json-path=, keyword=, keyword-regex= or absent=")
	}
	if o.has("field") {
		if _, ok := p.Field(o.str("field", "")); !ok {
			keys := make([]string, 0, len(p.Fields))
			for _, f := range p.Fields {
				keys = append(keys, f.Key)
			}
			sort.Strings(keys)
			return fmt.Errorf("%s has no field %q (%s)", p.Title, o.str("field", ""), strings.Join(keys, ", "))
		}
	}
	if o.has("select") {
		if p.Reader != "metrics" {
			return fmt.Errorf("select= narrows a metrics page; the %s page is not one", p.Title)
		}
		if _, err := appprofile.ParseSelect(o.str("select", "")); err != nil {
			return err
		}
	}
	return nil
}

// appAssertions reads the page with the profile. A page that is not the
// application's fails with what is missing; the numbers go into the
// metrics ("app.<field>"), and the judged one is "value" (flagged as a
// counter when it only grows, so the rules judge its rate).
func appAssertions(r Result, o opts, data []byte) Result {
	var sel appprofile.Select
	if o.has("select") {
		sel, _ = appprofile.ParseSelect(o.str("select", ""))
	}
	if isAutoMetrics(o) {
		return autoMetricsAssertions(r, o, data, sel)
	}
	p, _ := appProfile(o)
	vals, err := p.Read(data, sel)
	if err != nil {
		if appNoData(err) {
			return noData(r, "%s", err.Error())
		}
		return failKeep(r, ReasonAssertFailed, "%s", err.Error())
	}
	f, _ := appField(p, o)
	v, ok := vals[f.Key]
	if !ok && f.Optional && f.Type == "counter" {
		// A total that has not been counted yet is not on the page: an
		// application lists a counter from its first event on. The page
		// is the application's (Read checked that), so the total is 0.
		v, ok = 0, true
	}
	if !ok { // the page is the application's: the number is what is missing
		return noData(r, "%s has no %q on this page (%s)", p.Title, f.Label, o.str("select", "no select"))
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	for k, x := range vals {
		r.Metrics["app."+k] = x
	}
	r.Metrics["value"] = v
	if f.Type == "counter" {
		r.Metrics["value.counter"] = 1
	}
	if p.Reader == "metrics" {
		if list, _, err := appprofile.DiscoverMetrics(data, sel); err == nil {
			if labels := collectMetricLabels(list, nil); len(labels) > 0 {
				appendDecoded(&r, Field{Name: "metrics.labels", Value: encodeMetricLabels(labels)})
			}
		}
	}
	r.Detail = p.Describe(vals)
	return r
}

func autoMetricsAssertions(r Result, o opts, data []byte, sel appprofile.Select) Result {
	list, capped, err := appprofile.DiscoverMetrics(data, sel)
	if err != nil {
		if appNoData(err) {
			return noData(r, "%s", err.Error())
		}
		return failKeep(r, ReasonAssertFailed, "%s", err.Error())
	}
	field := o.str("field", "")
	var target *appprofile.MetricInfo
	for i := range list {
		if list[i].Name == field {
			target = &list[i]
			break
		}
	}
	if field != "" && target == nil {
		if capped {
			return noData(r, "Prometheus /metrics has no metric %q among the first %d discovered (%s); narrow the page with select=", field, appprofile.MaxDiscoverMetrics, o.str("select", "no select"))
		}
		return noData(r, "Prometheus /metrics has no metric %q (%s)", field, o.str("select", "no select"))
	}
	if target != nil && target.Ambiguous != nil {
		return noData(r, "%s: %v", field, target.Ambiguous)
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	var counters, untyped, multi, buckets []string
	for i, m := range list {
		if i < maxDiscoverMetric || m.Name == field {
			r.Metrics["app."+m.Name] = m.Value
			if m.Type == "counter" {
				counters = append(counters, m.Name)
			}
			if !m.HasType {
				untyped = append(untyped, m.Name)
			}
			if m.Type == "histogram" || m.Type == "summary" {
				buckets = append(buckets, m.Name)
			}
			if m.Series > 1 {
				multi = append(multi, fmt.Sprintf("%s=%d", m.Name, m.Series))
			}
		}
	}
	if target != nil {
		r.Metrics["value"] = target.Value
		var tags []string
		if target.Type == "counter" {
			r.Metrics["value.counter"] = 1
			tags = append(tags, "counter")
		}
		if target.Type == "histogram" {
			tags = append(tags, "histogram buckets summed; set select=le=<bound> to judge one bucket, or judge the _sum/_count series")
		}
		if target.Type == "summary" {
			tags = append(tags, "summary quantiles summed; set select=quantile=<q> to judge one quantile, or judge the _sum/_count series")
		}
		if target.Series > 1 {
			tags = append(tags, fmt.Sprintf("sum of %d series", target.Series))
		}
		if len(tags) > 0 {
			r.Detail = fmt.Sprintf("%s = %g (%s)", target.Name, target.Value, strings.Join(tags, ", "))
		} else {
			r.Detail = fmt.Sprintf("%s = %g", target.Name, target.Value)
		}
	} else {
		r.Detail = fmt.Sprintf("Prometheus /metrics: %d metrics", len(list))
	}
	if len(data) >= httpBodyCap {
		appendDecoded(&r, Field{Name: "metrics.truncated", Value: "1"})
	}
	if len(counters) > 0 {
		appendDecoded(&r, Field{Name: "metrics.counters", Value: strings.Join(counters, ",")})
	}
	if len(untyped) > 0 {
		appendDecoded(&r, Field{Name: "metrics.untyped", Value: strings.Join(untyped, ",")})
	}
	if len(multi) > 0 {
		appendDecoded(&r, Field{Name: "metrics.multi", Value: strings.Join(multi, ",")})
	}
	if len(buckets) > 0 {
		appendDecoded(&r, Field{Name: "metrics.histogram", Value: strings.Join(buckets, ",")})
	}
	if capped {
		appendDecoded(&r, Field{Name: "metrics.capped", Value: fmt.Sprintf("%d", appprofile.MaxDiscoverMetrics)})
	}
	if labels := collectMetricLabels(list, target); len(labels) > 0 {
		appendDecoded(&r, Field{Name: "metrics.labels", Value: encodeMetricLabels(labels)})
	}
	return r
}

// validMetricName reports whether s can be a Prometheus metric name.
func validMetricName(s string) bool {
	for i, c := range s {
		letter := c == '_' || c == ':' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
		if !letter && !(i > 0 && '0' <= c && c <= '9') {
			return false
		}
	}
	return s != ""
}

// encodeMetricLabels packs the sample label pairs for the editor. A JSON
// array, not a comma join: label values may themselves contain commas,
// and splitting on commas would break the pair the user clicks.
func encodeMetricLabels(labels []string) string {
	b, err := json.Marshal(labels)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func collectMetricLabels(list []appprofile.MetricInfo, target *appprofile.MetricInfo) []string {
	seen := map[string]bool{}
	var out []string
	add := func(labels []string) {
		for _, pair := range labels {
			if seen[pair] {
				continue
			}
			seen[pair] = true
			out = append(out, pair)
			if len(out) >= maxDiscoverLabel {
				return
			}
		}
	}
	if target != nil {
		add(target.Labels)
	}
	for i := range list {
		if len(out) >= maxDiscoverLabel {
			break
		}
		add(list[i].Labels)
	}
	return out
}

func appendDecoded(r *Result, f Field) {
	if r.Evidence == nil {
		r.Evidence = &Evidence{}
	}
	r.Evidence.Decoded = append(r.Evidence.Decoded, f)
}

// appNoData reports whether a page read failed for want of the number
// rather than for being the wrong page: what select= names is not there,
// or is in more than one place.
func appNoData(err error) bool {
	var amb *appprofile.AmbiguousError
	return errors.Is(err, appprofile.ErrNoSeries) || errors.As(err, &amb)
}

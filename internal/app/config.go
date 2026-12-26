package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/githubflyideas/unagikuma/internal/clip"
	"github.com/githubflyideas/unagikuma/internal/config"
	"github.com/githubflyideas/unagikuma/internal/store"
)

// Banner is a configuration status shown on every page.
type Banner struct {
	Kind    string              `json:"kind"`    // error | warning | info
	Code    string              `json:"code"`    // serial_not_bumped | serial_lower | invalid | applied
	Message string              `json:"message"` // English fallback; the UI translates by code
	Serial  uint32              `json:"serial,omitempty"`
	Diags   []config.Diagnostic `json:"diagnostics,omitempty"`
}

// ConfigState is the active configuration.
type ConfigState struct {
	Text   string
	SHA    string
	Serial uint32
	File   *config.File
	Config *config.Config
}

// ETag identifies a configuration version for optimistic concurrency.
func (c ConfigState) ETag() string { return fmt.Sprintf(`"%d-%s"`, c.Serial, c.SHA[:12]) }

// ErrConflict means the file changed since the caller read it.
var ErrConflict = errors.New("configuration changed in the meantime")

// ErrReadonly means the configuration file cannot be written.
var ErrReadonly = errors.New("configuration file is read-only")

// InvalidError carries diagnostics of a rejected configuration.
type InvalidError struct{ Diags []config.Diagnostic }

func (e *InvalidError) Error() string {
	if d, ok := e.First(); ok {
		return d.Error()
	}
	return "invalid configuration"
}

// First is the diagnostic the configuration was rejected for: the first
// error, since a warning about another record may stand before it.
func (e *InvalidError) First() (config.Diagnostic, bool) {
	for _, d := range e.Diags {
		if d.Severity == config.SevError {
			return d, true
		}
	}
	if len(e.Diags) > 0 {
		return e.Diags[0], true
	}
	return config.Diagnostic{}, false
}

type configManager struct {
	app  *App
	path string
	mu   sync.Mutex
	cur  ConfigState
	// capExempt > 0 while a change the monitor limit does not govern
	// applies: an import (the import ceiling governs it) or the gateway
	// seeding (its monitors never count). The node limit always holds.
	capExempt atomic.Int32
	banner    *Banner
	stat      fileStamp
	// inRepair is true while a first start's broken configuration has
	// never been replaced by a successfully applied one. The banner
	// alone cannot carry this: an intervening banner (say the monitor
	// limit refusing a valid but over-limit fix) must not make a later
	// broken edit look like it has a previous version to fall back on.
	inRepair bool
}

type fileStamp struct {
	size int64
	mod  time.Time
}

func shaOf(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Starter is the monitors.conf written on first run: the header only;
// monitors come from the setup wizard, the editor or an import.
func Starter(now time.Time) []byte { return starter(now) }

func starter(now time.Time) []byte {
	serial, _, _ := config.NextSerial(0, now)
	return []byte(fmt.Sprintf(`; unagikuma monitors.conf
; Edit here or in the Web UI. After editing by hand, increase the revision
; below and unagikuma applies the change by itself. interval, retry,
; timeout and attempts are the defaults for every monitor.
$FILE revision=%d master=unagikuma interval=1m retry=15s timeout=5s attempts=3
`, serial))
}

// load reads the file at startup. A missing file is restored from the last
// snapshot, or created from the starter template; an invalid file keeps the
// last good snapshot running and raises a banner.
func (cm *configManager) load() error {
	text, err := os.ReadFile(cm.path)
	imported := err == nil && cm.app.consumeImportSHA(shaOf(text))
	cm.app.forgetImportSHA()
	if errors.Is(err, os.ErrNotExist) {
		if snaps, _ := cm.app.store.Snapshots(1); len(snaps) > 0 {
			sn, _ := cm.app.store.SnapshotText(snaps[0].Serial)
			text = []byte(sn.Text)
		} else {
			text = starter(cm.app.now())
		}
		if err := writeAtomic(cm.path, text); err != nil {
			return fmt.Errorf("create %s: %w", cm.path, err)
		}
	} else if err != nil {
		return err
	}
	f, cfg, diags := config.Load(cm.path, text, cm.app.validators())
	if config.HasErrors(diags) {
		snaps, _ := cm.app.store.Snapshots(1)
		if len(snaps) == 0 {
			// No earlier good version exists: the configuration has
			// never loaded, so this is a first start with a broken
			// file. Refusing to start would leave a new user with a
			// dead binary and no way to fix the file from the UI, so
			// start in repair mode instead (see repair).
			return cm.repair(text, diags)
		}
		sn, _ := cm.app.store.SnapshotText(snaps[0].Serial)
		f2, cfg2, d2 := config.Load(cm.path, []byte(sn.Text), cm.app.validators())
		if config.HasErrors(d2) {
			return &InvalidError{Diags: diags}
		}
		cm.cur = ConfigState{Text: sn.Text, SHA: shaOf([]byte(sn.Text)), Serial: cfg2.Serial, File: f2, Config: cfg2}
		cm.banner = &Banner{Kind: "error", Code: "invalid", Message: "monitors.conf has errors; running the last good version", Diags: diags}
		cm.logDiags("monitors.conf has errors; running the last good version", diags)
		cm.touchStamp()
		return nil
	}
	cm.logDiags("monitors.conf loaded with warnings", diags)
	// The node limit has no grandfathering: a configuration past it is
	// not applied at startup either, however it got there — a first
	// start, a hand edit while stopped, an import, or a licence that
	// ended meanwhile. The last version within the limit runs on; with
	// none, repair mode waits for a configuration within it.
	if d := cm.app.nodeCapDiag(cfg); d != nil {
		if snaps, _ := cm.app.store.Snapshots(1); len(snaps) > 0 {
			sn, _ := cm.app.store.SnapshotText(snaps[0].Serial)
			f2, cfg2, d2 := config.Load(cm.path, []byte(sn.Text), cm.app.validators())
			if !config.HasErrors(d2) && cm.app.nodeCapDiag(cfg2) == nil {
				cm.cur = ConfigState{Text: sn.Text, SHA: shaOf([]byte(sn.Text)), Serial: cfg2.Serial, File: f2, Config: cfg2}
				cm.banner = &Banner{Kind: "error", Code: d.Code, Message: d.Msg + "; the last version runs on", Diags: []config.Diagnostic{*d}}
				cm.app.log.Error("monitors.conf is past the node limit; running the last version within it", "err", d.Msg)
				cm.touchStamp()
				return nil
			}
		}
		return cm.repairWith(text, []config.Diagnostic{*d}, &Banner{Kind: "error", Code: d.Code, Message: d.Msg + "; nothing is being monitored yet — fix the configuration to start", Diags: []config.Diagnostic{*d}})
	}
	// The monitor limit holds at startup as it does while running: a file
	// changed while the program was stopped is a hand edit like any
	// other. Grown past the limit and past what last ran, it is not
	// applied — the last version runs on. A first start has nothing to
	// compare with: the file runs as it is, and an over-limit notice
	// says so.
	if !imported {
		if snaps, _ := cm.app.store.Snapshots(1); len(snaps) > 0 {
			sn, _ := cm.app.store.SnapshotText(snaps[0].Serial)
			if sn.Text != string(text) {
				f2, cfg2, d2 := config.Load(cm.path, []byte(sn.Text), cm.app.validators())
				if !config.HasErrors(d2) {
					if d := cm.app.capDiag(cfg2, cfg, false); d != nil {
						cm.cur = ConfigState{Text: sn.Text, SHA: shaOf([]byte(sn.Text)), Serial: cfg2.Serial, File: f2, Config: cfg2}
						cm.banner = &Banner{Kind: "error", Code: d.Code, Message: d.Msg + "; the last version runs on", Diags: []config.Diagnostic{*d}}
						cm.app.log.Error("monitors.conf grew past the licence limit while stopped; running the last version", "err", d.Msg)
						cm.touchStamp()
						return nil
					}
				}
			}
		}
	}
	cm.cur = ConfigState{Text: string(text), SHA: shaOf(text), Serial: cfg.Serial, File: f, Config: cfg}
	cm.touchStamp()
	return cm.snapshot("startup", "", "")
}

// repair starts the app in repair mode after a first start whose
// monitors.conf has errors: the running configuration is the starter
// (valid, and with no monitors, so nothing is probed and no alert can
// fire), while the editor keeps showing the user's own text with the
// diagnostics on the banner. Saving a fixed configuration — from the
// editor, or by editing the file with a higher revision — applies it
// like any other change and ends repair mode. Nothing is snapshotted:
// the configuration has still never loaded, so a restart before the
// fix lands here again. The running serial is the broken file's own,
// so the serial rules treat the fix like any other edit.
func (cm *configManager) repair(text []byte, diags []config.Diagnostic) error {
	return cm.repairWith(text, diags, &Banner{Kind: "error", Code: "invalid_first", Message: "monitors.conf has errors and there is no earlier good version, so nothing is being monitored yet — fix the configuration to start", Diags: diags})
}

func (cm *configManager) repairWith(text []byte, diags []config.Diagnostic, banner *Banner) error {
	sf, scfg, d := config.Load(cm.path, starter(cm.app.now()), cm.app.validators())
	if config.HasErrors(d) {
		return &InvalidError{Diags: diags} // cannot happen: the starter is valid
	}
	serial := scfg.Serial
	if bf, _ := config.Parse(cm.path, text); bf != nil {
		if s, err := bf.Serial(); err == nil {
			serial = s
		}
	}
	cm.cur = ConfigState{Text: string(text), SHA: shaOf(text), Serial: serial, File: sf, Config: scfg}
	cm.inRepair = true
	cm.banner = banner
	cm.app.log.Error("REPAIR MODE: monitors.conf has errors and there is no earlier good version; the web UI is running so the configuration can be fixed, and nothing is being monitored until it is")
	for _, dg := range diags {
		cm.app.log.Error("monitors.conf: " + dg.Error())
	}
	cm.touchStamp()
	return nil
}

// retryNodeLimit re-reads the file after a licence change refused it
// for the node limit: with a licence that covers the nodes, the file
// applies without a restart or an edit.
func (cm *configManager) retryNodeLimit() {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if cm.banner == nil || cm.banner.Code != "node_limit" {
		return
	}
	if err := cm.load(); err != nil {
		cm.app.log.Error("re-reading monitors.conf after a licence change", "err", err)
		return
	}
	if cm.banner == nil {
		cm.app.applyConfig(cm.cur.Config)
		cm.app.emit("banner", nil)
	}
}

func (cm *configManager) touchStamp() {
	if fi, err := os.Stat(cm.path); err == nil {
		cm.stat = fileStamp{fi.Size(), fi.ModTime()}
	}
}

func (cm *configManager) snapshot(source, author, message string) error {
	prev, _ := cm.app.store.Snapshots(1)
	summary := map[string]int{}
	if len(prev) > 0 && prev[0].Serial != cm.cur.Serial {
		if old, err := cm.app.store.SnapshotText(prev[0].Serial); err == nil {
			if _, oc, d := config.Load(cm.path, []byte(old.Text), config.Options{}); !config.HasErrors(d) {
				s := config.Summarize(config.Diff(oc, cm.cur.Config))
				summary = map[string]int{"added": s.Added, "removed": s.Removed, "changed": s.Changed}
			}
		}
	}
	return cm.app.store.SaveSnapshot(store.Snapshot{Serial: cm.cur.Serial, At: cm.app.now(), Source: source, Author: author,
		Message: message, Text: cm.cur.Text, SHA256: cm.cur.SHA, Summary: summary, Term: cm.app.Term()}, cm.cur.Config.Tunables.Int("retention.snapshots"))
}

// current returns the active configuration.
func (cm *configManager) current() ConfigState {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	return cm.cur
}

// apply installs a parsed configuration (lock held).
func (cm *configManager) apply(text []byte, f *config.File, cfg *config.Config, source, author, message string, renames map[string]string, client map[string]any) error {
	old := cm.cur
	if old.Config != nil {
		cm.app.renameMonitors(old.Config, cfg, renames)
	}
	cm.cur = ConfigState{Text: string(text), SHA: shaOf(text), Serial: cfg.Serial, File: f, Config: cfg}
	snapErr := cm.snapshot(source, author, message)
	if snapErr != nil {
		cm.app.log.Error("config snapshot", "err", snapErr)
	}
	cm.app.applyConfig(cfg)
	var summary config.Summary
	if old.Config != nil {
		changes := config.Diff(old.Config, cfg)
		summary = config.Summarize(changes)
		cm.audit(old, cm.cur, changes, source, author, message, client)
	}
	cm.banner = nil
	if snapErr != nil {
		// The configuration is applied and running; what failed is the
		// rollback point. Say so where the operator will see it, not
		// only in the log: rolling back to this revision will not work.
		cm.banner = &Banner{Kind: "warning", Code: "snapshot_failed", Serial: cfg.Serial,
			Message: "The configuration was applied, but its rollback snapshot could not be saved (" + snapErr.Error() + "); rolling back to this revision is not possible."}
	}
	cm.inRepair = false
	cm.app.emit("serial", map[string]any{"serial": cfg.Serial, "source": source, "message": message,
		"summary": map[string]int{"added": summary.Added, "removed": summary.Removed, "changed": summary.Changed}})
	cm.app.emit("banner", nil)
	return nil
}

// Save validates and applies new text written from the UI or API. The
// serial is bumped automatically when the caller did not raise it.
func (cm *configManager) save(text []byte, ifMatch, author, message string, client map[string]any) (ConfigState, error) {
	return cm.saveRenamed(text, ifMatch, author, message, nil, client)
}

// saveRenamed is save for an edit that renamed monitors (old → new).
// client is the sign-in and browser a change from the web or the API came
// from (nil otherwise), for the audit log.
func (cm *configManager) saveRenamed(text []byte, ifMatch, author, message string, renames map[string]string, client map[string]any) (ConfigState, error) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	if ifMatch != "" && ifMatch != cm.cur.ETag() {
		return cm.cur, ErrConflict
	}
	f, diags := config.Parse(cm.path, text)
	if config.HasErrors(diags) {
		return cm.cur, &InvalidError{Diags: diags}
	}
	if serial, err := f.Serial(); err == nil && serial <= cm.cur.Serial {
		next, warn, err := config.NextSerial(cm.cur.Serial, cm.app.now())
		if err != nil {
			return cm.cur, err
		}
		if warn != "" {
			cm.app.log.Warn("serial", "warning", warn)
		}
		if err := f.SetSerial(next); err != nil {
			return cm.cur, err
		}
	}
	text = f.Bytes()
	f, cfg, diags := config.Load(cm.path, text, cm.app.validators())
	if config.HasErrors(diags) {
		return cm.cur, &InvalidError{Diags: diags}
	}
	if err := config.CheckSerial(cfg.Serial, cm.cur.Serial); err != nil {
		return cm.cur, &InvalidError{Diags: []config.Diagnostic{{Pos: config.Pos{Line: 1, Col: 1}, Severity: config.SevError, Code: "invalid_serial", Msg: err.Error()}}}
	}
	if d := cm.app.capDiag(cm.cur.Config, cfg, cm.capExempt.Load() != 0); d != nil {
		return cm.cur, &InvalidError{Diags: []config.Diagnostic{*d}}
	}
	if err := writeAtomic(cm.path, text); err != nil {
		if os.IsPermission(err) {
			return cm.cur, ErrReadonly
		}
		return cm.cur, err
	}
	cm.touchStamp()
	return cm.cur, cm.apply(text, f, cfg, "web", author, message, renames, client)
}

// edit applies a structured change to the current file.
// The change runs on the current text; if another save lands in between,
// it runs again on the newer text, so two people editing different
// records both succeed (a change can still refuse, e.g. a stale If-Match).
func (cm *configManager) edit(author, message string, client map[string]any, change func(f *config.File) error) (ConfigState, error) {
	for attempt := 0; ; attempt++ {
		cur := cm.current()
		f, _ := config.Parse(cm.path, []byte(cur.Text))
		if err := change(f); err != nil {
			return cur, err
		}
		st, err := cm.saveRenamed(f.Bytes(), cur.ETag(), author, message, f.Renamed, client)
		if errors.Is(err, ErrConflict) && attempt < 3 {
			continue
		}
		if err == nil {
			st = cm.current()
		}
		return st, err
	}
}

// check polls the file and applies external edits under the serial rules.
func (cm *configManager) check() {
	fi, err := os.Stat(cm.path)
	if err != nil {
		return
	}
	cm.mu.Lock()
	defer cm.mu.Unlock()
	// File times are coarse (a few ms on many file systems): a same-size
	// edit right after our own write can keep the old stamp, so a recent
	// file is compared by content as well.
	if fi.Size() == cm.stat.size && fi.ModTime().Equal(cm.stat.mod) && time.Since(fi.ModTime()) > 3*time.Second {
		return
	}
	cm.stat = fileStamp{fi.Size(), fi.ModTime()}
	text, err := os.ReadFile(cm.path)
	if err != nil || shaOf(text) == cm.cur.SHA {
		return
	}
	f, cfg, diags := config.Load(cm.path, text, cm.app.validators())
	switch {
	case config.HasErrors(diags):
		if cm.inRepair {
			// Still in repair mode: there is no previous version that
			// keeps running, so the banner keeps saying so, with the
			// new file's diagnostics — even when another banner (the
			// monitor limit, say) replaced the repair banner meanwhile.
			msg := "monitors.conf has errors and there is no earlier good version, so nothing is being monitored yet — fix the configuration to start"
			if cm.banner != nil && cm.banner.Code == "invalid_first" {
				msg = cm.banner.Message
			}
			cm.setBanner(&Banner{Kind: "error", Code: "invalid_first", Message: msg, Diags: diags})
		} else {
			cm.setBanner(&Banner{Kind: "error", Code: "invalid", Message: "monitors.conf has errors; the previous version keeps running", Diags: diags})
		}
		cm.logDiags("monitors.conf has errors; the previous version keeps running", diags)
	case cfg.Serial == cm.cur.Serial:
		cm.setBanner(&Banner{Kind: "warning", Code: "serial_not_bumped", Message: "monitors.conf changed but the revision was not increased", Serial: cfg.Serial})
	case config.CheckSerial(cfg.Serial, cm.cur.Serial) != nil:
		cm.setBanner(&Banner{Kind: "warning", Code: "serial_lower", Message: config.CheckSerial(cfg.Serial, cm.cur.Serial).Error(), Serial: cfg.Serial})
	default:
		// The file an import just wrote is exempt from the monitor
		// limit (the import ceiling already held it), never from the
		// node limit. Still on a first start (repair mode), nothing
		// has run yet: the fix runs as it is for monitors, like a
		// first start — but the node limit refuses it all the same.
		skipMonitors := cm.app.consumeImportSHA(shaOf(text))
		d := cm.app.nodeCapDiag(cfg)
		if d == nil && !cm.inRepair {
			d = cm.app.capDiag(cm.cur.Config, cfg, skipMonitors)
		}
		if d != nil {
			cm.setBanner(&Banner{Kind: "error", Code: d.Code, Message: d.Msg, Diags: []config.Diagnostic{*d}})
		} else {
			cm.logDiags("monitors.conf loaded with warnings", diags)
			_ = cm.apply(text, f, cfg, "file", "", "", nil, nil)
		}
	}
}

// logDiagsMax is how many diagnostics one log entry lists; the banner and
// "unagikuma check" show them all.
const logDiagsMax = 10

// logDiags writes why a monitors.conf was refused (errors) or what in one
// that loads should be rewritten (warnings) to the server log: whoever
// runs the server from a service manager reads the log, not the banner.
func (cm *configManager) logDiags(msg string, diags []config.Diagnostic) {
	refused := config.HasErrors(diags)
	var lines []string
	for _, d := range diags {
		if refused && d.Severity != config.SevError {
			continue
		}
		if len(lines) == logDiagsMax {
			lines = append(lines, fmt.Sprintf("… and more (unagikuma check %s lists them all)", cm.path))
			break
		}
		lines = append(lines, d.Error())
	}
	switch {
	case len(lines) == 0:
	case refused:
		cm.app.log.Error(msg, "file", cm.path, "errors", strings.Join(lines, "; "))
	default:
		cm.app.log.Warn(msg, "file", cm.path, "warnings", strings.Join(lines, "; "))
	}
}

func (cm *configManager) setBanner(b *Banner) {
	cm.banner = b
	cm.app.emit("banner", b)
}

// bumpAndApply raises the serial of the file on disk and applies it (the
// "serial not increased" banner's button).
func (cm *configManager) bumpAndApply(author string, client map[string]any) (ConfigState, error) {
	text, err := os.ReadFile(cm.path)
	if err != nil {
		return cm.current(), err
	}
	return cm.save(text, "", author, "serial bumped from the UI", client)
}

// rollback re-applies an older version as a new serial.
func (cm *configManager) rollback(serial uint32, author string, client map[string]any) (ConfigState, error) {
	sn, err := cm.app.store.SnapshotText(serial)
	if err != nil {
		return cm.current(), fmt.Errorf("version %d not found", serial)
	}
	return cm.save([]byte(sn.Text), "", author, "rollback to "+strconv.FormatUint(uint64(serial), 10), client)
}

// writeAtomic replaces the file through a temporary file in the same
// directory, keeping its mode and writing through a symlink to its target.
func writeAtomic(path string, data []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o640)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".monitors-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	if err := renameFile(tmp.Name(), path); err != nil {
		return err
	}
	// The rename itself must survive a crash, not just the file's
	// contents: sync the directory. Windows cannot sync a directory
	// handle; there the rename is as durable as the platform makes it.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// renameFile is os.Rename, replaceable in tests to inject a failed
// commit (a full disk at the rename, say).
var renameFile = os.Rename

// audit records what a configuration change did, by record and section,
// whoever made it: the web, the API, or an edit of the file.
func (cm *configManager) audit(oldState, newState ConfigState, changes []config.Change, source, author, message string, client map[string]any) {
	if len(changes) == 0 {
		return
	}
	old, cfg := oldState.Config, newState.Config
	areaOf := func(name string) string {
		if m := cfg.FindMonitor(name); m != nil {
			return m.Area
		}
		if m := old.FindMonitor(name); m != nil {
			return m.Area
		}
		return ""
	}
	detail := map[string]any{"serial": cfg.Serial, "source": source}
	if message != "" {
		detail["message"] = message
	}
	areas := map[string]bool{}
	byKind := map[string][]string{}
	for _, c := range changes {
		if len(byKind[c.Kind]) < 50 {
			byKind[c.Kind] = append(byKind[c.Kind], strings.ToLower(c.Type)+" "+c.Record)
		}
		if c.Type == "MONITOR" {
			areas[areaOf(c.Record)] = true
		} else {
			areas[""] = true
		}
	}
	for k, v := range byKind {
		detail[k] = v
	}
	// Each record as it was and as it is now, so the log alone answers
	// "who changed what from what to what".
	var diff []map[string]string
	for _, c := range changes {
		if len(diff) == 50 {
			break
		}
		d := map[string]string{"record": c.Record, "type": strings.ToLower(c.Type), "kind": c.Kind}
		if b := recordText(oldState, c.Record); b != "" {
			d["before"] = b
		}
		if a := recordText(newState, c.Record); a != "" {
			d["after"] = a
		}
		diff = append(diff, d)
	}
	detail["diff"] = diff
	area := ""
	if len(areas) == 1 {
		for a := range areas {
			area = a
		}
	}
	if author == "" {
		author = source // an edit of the file on disk
	}
	if client != nil {
		detail["client"] = client
	}
	if err := cm.app.store.Audit(store.AuditEntry{Actor: author, Action: "config.apply", Target: "monitors.conf", Area: area, Detail: detail}); err != nil {
		cm.app.log.Error("audit", "err", err)
	}
}

// recordText is a record as written in a configuration, at most 2000
// characters.
func recordText(st ConfigState, name string) string {
	if st.File == nil {
		return ""
	}
	r, ok := st.File.Record(name)
	if !ok || r.Stmt == nil {
		return ""
	}
	lines := strings.Split(st.Text, "\n")
	from, to := r.Stmt.StartLine-1, r.Stmt.EndLine
	if from < 0 || to > len(lines) || from >= to {
		return ""
	}
	t := strings.TrimSpace(strings.Join(lines[from:to], "\n"))
	if len(t) > 2000 {
		t = clip.Bytes(t, 2000) + "…"
	}
	return t
}

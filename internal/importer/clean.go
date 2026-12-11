package importer

import (
	"strings"
	"unicode"
)

// Display text carried from another tool — a monitor's title and
// description, its group and device names, tag values, a maintenance
// window's or status page's title — is cleaned: quotes, backslashes,
// control characters and "${" are removed until no reference opening is
// left, so nothing in an
// imported name can become a ${secret:} or ${env:} reference here.
// Functional text (targets, commands, bodies, keywords, templates) is
// not cleaned: changing it would change what is checked or sent.
//
// Cleaning is never silent: when it changes a field beyond whitespace,
// the item says so in the report.

// cleanName is the cleaning itself, with no length cut: imported
// titles and descriptions keep their length (the title's own 64
// character limit is applied by the caller, as before).
func cleanName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	s = b.String()
	// "${" opens a reference; remove it until none is left. One pass is
	// not enough: removing one can join a "$" and a "{" that stood apart,
	// and the quotes and backslashes deleted above can do the same.
	for strings.Contains(s, "${") {
		s = strings.ReplaceAll(s, "${", "")
	}
	return strings.Join(strings.Fields(s), " ")
}

// cleanedNote is the report wording for one cleaned field.
func cleanedNote(what string) (why, todo string) {
	return "Its " + what + " was cleaned on import: quotes, backslashes and reference openings are removed from imported names and descriptions.",
		"Check the " + what + " here and reword it if you want it said differently."
}

// noteCleaned records on it that a field was cleaned.
func (it *Item) noteCleaned(what string) {
	it.cleaned = append(it.cleaned, what)
	why, todo := cleanedNote(what)
	it.attention(why, todo)
}

// wasCleaned says whether cleaning changed s beyond whitespace,
// which the import already normalises without remark.
func wasCleaned(s, cleaned string) bool {
	return cleaned != strings.Join(strings.Fields(s), " ")
}

// clean returns s cleaned for a record, noting the change on it when
// there is one. what names the field as the report says it ("title").
func (r *Result) clean(it *Item, what, s string) string {
	cleaned := cleanName(s)
	if wasCleaned(s, cleaned) {
		it.noteCleaned(what)
	}
	return cleaned
}

// cleanShared is clean for a name many monitors share (a group, a
// device): the change is noted once, on the first item that carries
// it, not on every monitor under it.
func (r *Result) cleanShared(it *Item, what, s string) string {
	key := what + "\x00" + s
	if r.cleanedNotes[key] {
		return cleanName(s)
	}
	if r.cleanedNotes == nil {
		r.cleanedNotes = map[string]bool{}
	}
	r.cleanedNotes[key] = true
	return r.clean(it, what, s)
}

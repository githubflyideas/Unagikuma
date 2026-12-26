package probe

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// query= on a MYSQL or POSTGRES monitor runs one SELECT whose first
// column of the first row is a number: that number is the value the rules
// judge. A check must never change anything, so three things hold: the
// statement is a single SELECT (no second statement, no INTO), the session
// is made read-only before it runs (PostgreSQL: a read-only transaction;
// MySQL: SET SESSION TRANSACTION READ ONLY), and the manual says to use an
// account that can only read.

const maxQueryLen = 2000

// remainingMS is the time left before the check gives up, in ms (0 when
// the context has no deadline).
func remainingMS(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	dl, ok := ctx.Deadline()
	if !ok {
		return 0
	}
	if ms := time.Until(dl).Milliseconds(); ms > 0 {
		return ms
	}
	return 1
}

var intoWord = regexp.MustCompile(`(?i)\binto\b`)

// A locking read takes row locks even inside a read-only session (MySQL
// allows it), so a check must not ask for one. Comments between its words
// are space. SQL Server's hints are refused in tsql.go.
var lockingRead = func() *regexp.Regexp {
	const gap = `(?:\s|/\*.*?\*/|--[^\n]*\n|#[^\n]*\n)+`
	return regexp.MustCompile(strings.ReplaceAll(`(?is)\bfor_(?:update|share|no_key_update|key_share)\b|\block_in_share_mode\b`, "_", gap))
}()

// MySQL and MariaDB run what stands in a comment that begins with ! or M!,
// from the version it may name on, and read no word boundary after that.
var runComment = regexp.MustCompile(`(?i)/\*m?!`)

// validateQuery checks the statement without running it.
func validateQuery(q string) error {
	q = strings.TrimSpace(q)
	if q == "" {
		return errors.New("query is empty")
	}
	if len(q) > maxQueryLen {
		return fmt.Errorf("query is longer than %d characters", maxQueryLen)
	}
	if strings.ContainsRune(q, 0) {
		return errors.New("query holds a NUL character")
	}
	body := strings.TrimSpace(strings.TrimSuffix(q, ";"))
	if strings.Contains(body, ";") {
		return errors.New("query must be a single statement (no ; inside it)")
	}
	f := strings.Fields(body)
	if len(f) < 2 || !strings.EqualFold(f[0], "select") {
		return errors.New("query must be a SELECT")
	}
	if runComment.MatchString(body) {
		return errors.New("query must not hold a comment that MySQL runs (/*! … */)")
	}
	if intoWord.MatchString(body) {
		return errors.New("query must not use INTO")
	}
	if lockingRead.MatchString(body) {
		return errors.New("query must not lock rows (FOR UPDATE, FOR SHARE, LOCK IN SHARE MODE)")
	}
	return nil
}

// statement is the query as it is sent: without a closing ;.
func statement(q string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(q), ";"))
}

// queryNumber turns the query's answer into the check's value: exactly
// one row whose first column is a finite number (a boolean is 1 or 0). No row, more rows, NULL,
// text, NaN or infinity is no value: the database answered, so the check is
// unknown rather than down, and no number is recorded.
func queryNumber(r Result, o opts, text string, null bool, rows int) Result {
	q := statement(o.str("query", ""))
	short := q
	if r := []rune(q); len(r) > 60 {
		short = string(r[:60]) + "…"
	}
	switch {
	case rows == 0:
		return noData(r, "the query returned no rows: %s", short)
	case rows > 1:
		return noData(r, "the query returned more than one row: %s", short)
	case null:
		return noData(r, "the query returned NULL: %s", short)
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "t", "true": // a boolean, as PostgreSQL writes one: pg_is_in_recovery()
		v, err = 1, nil
	case "f", "false":
		v, err = 0, nil
	}
	if err != nil || !finite(v) {
		return noData(r, "the query returned %q, not a number: %s", oneLine(text), short)
	}
	if r.Metrics == nil {
		r.Metrics = map[string]float64{}
	}
	r.Metrics["value"] = v
	r.Detail += fmt.Sprintf(": %s = %s", short, strconv.FormatFloat(v, 'f', -1, 64))
	return r
}

// noData: the service answered, but not with a value the check can judge.
func noData(r Result, format string, args ...any) Result {
	r.Vote, r.Reason, r.Detail = VoteAbstain, ReasonNoData, oneLine(fmt.Sprintf(format, args...))
	return r
}

// pgNoData reports whether a PostgreSQL error (SQLSTATE) means the query
// cannot read its value, rather than the database failing: the account may
// not read it, it does not exist on this server, or it cannot be computed
// (a division by zero).
func pgNoData(code string) bool {
	switch code {
	case "42501", // insufficient_privilege
		"42P01", "42703", "42883", "42704", // undefined table, column, function, object
		"22012": // division_by_zero
		return true
	}
	return false
}

// myNoData is pgNoData for MySQL and MariaDB error numbers.
func myNoData(code int) bool {
	switch code {
	case 1044, 1142, 1143, 1227, 1370, // access denied to the database, a table, a column, a privilege, a routine
		1146, 1054, 1193, 1305, 1109: // no such table, column, variable, function, unknown table
		return true
	}
	return false
}

package probe

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// T-SQL needs no ; between statements and has no read-only session, so what
// keeps a SQL Server query from changing anything is what it may be made
// of: one SELECT, without a word that starts another statement, writes, or
// asks for a lock that others would wait for. Words inside quotes, brackets
// and comments do not count. The manual says to use an account that can
// only read, which is what the server itself enforces.

var tsqlRefused = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`insert update delete merge exec execute drop alter create truncate grant revoke deny
		backup restore shutdown kill dbcc waitfor begin commit rollback save tran transaction declare set use if while goto
		print raiserror throw return bulk reconfigure checkpoint openrowset openquery opendatasource into trigger writetext
		updatetext readtext setuser revert disable enable go receive send add
		updlock xlock tablockx tablock holdlock serializable repeatableread paglock rowlock`) {
		tsqlRefused[w] = true
	}
}

// sqlWords are the bare words of a statement, in lower case. A name may
// stand in [brackets] in T-SQL.
func sqlWords(q string, brackets bool) ([]string, error) {
	var out []string
	r := []rune(q)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == '\'' || c == '"' || c == '[' && brackets:
			end := c
			if c == '[' {
				end = ']'
			}
			for i++; ; i++ {
				if i >= len(r) {
					return nil, errors.New("query has a quote or a bracket that does not end")
				}
				if r[i] == end {
					if i+1 < len(r) && r[i+1] == end { // written twice: the character itself
						i++
						continue
					}
					i++
					break
				}
			}
		case c == '-' && i+1 < len(r) && r[i+1] == '-', c == '/' && i+1 < len(r) && r[i+1] == '*':
			return nil, errors.New("query must not hold comments")
		case c == ';':
			return nil, errors.New("query must be a single statement (no ; inside it)")
		case unicode.IsLetter(c) || c == '_' || c == '@' || c == '#':
			j := i
			for j < len(r) && (unicode.IsLetter(r[j]) || unicode.IsDigit(r[j]) || strings.ContainsRune("_@#$", r[j])) {
				j++
			}
			out = append(out, strings.ToLower(string(r[i:j])))
			i = j
		default:
			i++
		}
	}
	return out, nil
}

// validateTSQL checks a SQL Server query without running it.
func validateTSQL(q string) error {
	if err := validateQuery(q); err != nil {
		return err
	}
	words, err := sqlWords(statement(q), true)
	if err != nil {
		return err
	}
	selects := 0
	for i, w := range words {
		if w == "next" && i+2 < len(words) && words[i+1] == "value" && words[i+2] == "for" {
			return errors.New("query must only read (NEXT VALUE FOR moves a sequence on)")
		}
		if tsqlRefused[w] || strings.HasPrefix(w, "sp_") || strings.HasPrefix(w, "xp_") {
			return fmt.Errorf("query must be one SELECT that only reads (%s is not allowed; write a column of that name in [brackets])", strings.ToUpper(w))
		}
		if w == "select" {
			selects++
		}
	}
	// A second SELECT belongs inside brackets or after UNION and the like;
	// one that starts a statement of its own would answer twice, which the
	// check refuses when it reads the rows.
	if selects == 0 {
		return errors.New("query must be a SELECT")
	}
	return nil
}

// An Oracle query runs in a read-only transaction, so the server refuses a
// change. What that does not cover is refused here: a word that asks for
// code of its own, a sequence moved on, a package that reaches out of the
// database, and another database behind a link.
var oraRefused = map[string]bool{"function": true, "procedure": true, "begin": true, "declare": true, "nextval": true, "call": true, "execute": true,
	"httpuritype": true, "dburitype": true, "uritype": true, "urifactory": true, "q": true, "nq": true}

// validateOraSQL checks an Oracle query without running it.
func validateOraSQL(q string) error {
	if err := validateQuery(q); err != nil {
		return err
	}
	words, err := sqlWords(statement(q), false)
	if err != nil {
		return err
	}
	for _, w := range words {
		switch {
		case strings.Contains(w, "@"):
			return errors.New("query must not go through a database link (@): monitor that database itself")
		case oraRefused[w], strings.HasPrefix(w, "dbms_"), strings.HasPrefix(w, "utl_"), strings.HasPrefix(w, "owa_"):
			return fmt.Errorf("query must be one SELECT that only reads (%s is not allowed; write a column of that name in \"quotes\")", strings.ToUpper(w))
		}
	}
	return nil
}

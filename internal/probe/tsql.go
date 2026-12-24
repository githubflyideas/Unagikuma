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
		updlock xlock tablockx tablock holdlock serializable paglock rowlock`) {
		tsqlRefused[w] = true
	}
}

// tsqlWords are the bare words of a statement, in lower case.
func tsqlWords(q string) ([]string, error) {
	var out []string
	r := []rune(q)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case c == '\'' || c == '"' || c == '[':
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
	words, err := tsqlWords(statement(q))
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

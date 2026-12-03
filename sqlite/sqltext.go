// SPDX-License-Identifier: MIT

package sqlite

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// token is a lexical token of SQLite's SQL: a word, a quoted identifier, a string or blob
// literal, or punctuation. Comments and white space are dropped.
type token struct {
	text   string
	quoted bool // a quoted identifier, unquoted in text
	str    bool // a string or blob literal, with its quotes
	// start and end are the token's byte offsets in the statement.
	start, end int
}

// is reports whether t is the keyword or punctuation kw, which is lower case.
func (t token) is(kw string) bool { return !t.quoted && !t.str && strings.EqualFold(t.text, kw) }

var plainIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func tokenize(s string) ([]token, error) {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(s) && s[i+1] == '-':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				// SQLite ends an unterminated comment at the end of the input.
				return out, nil
			}
			i += j + 4
		case (c == 'x' || c == 'X') && i+1 < len(s) && s[i+1] == '\'':
			j := strings.IndexByte(s[i+2:], '\'')
			if j < 0 {
				return nil, fmt.Errorf("unterminated blob literal at %d", i)
			}
			out = append(out, token{text: "X" + s[i+1:i+3+j], str: true, start: i, end: i + 3 + j})
			i += j + 3
		case c == '\'' || c == '"' || c == '`' || c == '[':
			end := c
			if c == '[' {
				end = ']'
			}
			j := i + 1
			var b strings.Builder
			for {
				if j >= len(s) {
					return nil, fmt.Errorf("unterminated quote at %d", i)
				}
				if s[j] == end {
					if end != ']' && j+1 < len(s) && s[j+1] == end {
						b.WriteByte(end)
						j += 2
						continue
					}
					break
				}
				b.WriteByte(s[j])
				j++
			}
			if c == '\'' {
				out = append(out, token{text: s[i : j+1], str: true, start: i, end: j + 1})
			} else {
				out = append(out, token{text: b.String(), quoted: true, start: i, end: j + 1})
			}
			i = j + 1
		case isWord(c):
			j := i
			for j < len(s) && isWord(s[j]) {
				j++
			}
			out = append(out, token{text: s[i:j], start: i, end: j})
			i = j
		default:
			n := 1
			if i+1 < len(s) {
				switch s[i : i+2] {
				case "<>", "<=", ">=", "!=", "==", "||", "<<", ">>", "->":
					n = 2
				}
			}
			if n == 2 && s[i:i+2] == "->" && i+2 < len(s) && s[i+2] == '>' {
				n = 3
			}
			out = append(out, token{text: s[i : i+n], start: i, end: i + n})
			i += n
		}
	}
	return out, nil
}

func isWord(c byte) bool {
	return c == '_' || c == '.' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// norm is the normalized text of tokens: keywords and identifiers in lower case (SQLite's
// identifiers and keywords ignore case) with plain quoted identifiers unquoted, literals as
// written, and one space between tokens except around parentheses, commas, and dots.
func norm(ts []token) string {
	var b strings.Builder
	for i, t := range ts {
		text := t.text
		switch {
		case t.str:
		case t.quoted && !plainIdent.MatchString(text):
			text = `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
		default:
			text = strings.ToLower(text)
		}
		if i > 0 {
			prev := ts[i-1]
			tight := prev.is("(") || text == ")" || text == "," || (text == "(" && isFuncName(prev))
			if !tight {
				b.WriteByte(' ')
			}
		}
		b.WriteString(text)
	}
	return b.String()
}

// isFuncName reports whether a token before "(" reads as a function or type name rather than a
// keyword such as CHECK or IN, which the normalized form keeps a space after.
func isFuncName(t token) bool {
	if t.str {
		return false
	}
	if t.quoted {
		return true
	}
	switch strings.ToLower(t.text) {
	case "check", "in", "and", "or", "not", "key", "unique", "references", "as", "default", "on", "exists",
		"when", "then", "else", "is", "using", "where", "table", "constraint", "like", "glob", "between", "case":
		return false
	}
	return isWord(t.text[0])
}

// identName is the name an identifier token denotes, lower case unless quoting makes it
// something a plain identifier cannot be.
func identName(t token) string {
	if t.quoted && !plainIdent.MatchString(t.text) {
		return t.text
	}
	return strings.ToLower(t.text)
}

// group returns the index just past the parenthesized group that opens at ts[i].
func group(ts []token, i int) (int, error) {
	depth := 0
	for j := i; j < len(ts); j++ {
		switch {
		case ts[j].is("("):
			depth++
		case ts[j].is(")"):
			depth--
			if depth == 0 {
				return j + 1, nil
			}
		}
	}
	return 0, fmt.Errorf("unbalanced parentheses")
}

// split splits ts at the commas outside parentheses.
func split(ts []token) [][]token {
	var out [][]token
	depth, start := 0, 0
	for i, t := range ts {
		switch {
		case t.is("("):
			depth++
		case t.is(")"):
			depth--
		case t.is(",") && depth == 0:
			out = append(out, ts[start:i])
			start = i + 1
		}
	}
	return append(out, ts[start:])
}

// createTable is a parsed CREATE TABLE statement.
type createTable struct {
	// name is the table name token.
	name        token
	columns     [][]token // each: the name, then the definition
	constraints [][]token
	options     string
}

var tableConstraintStart = []string{"constraint", "primary", "unique", "check", "foreign"}

func parseCreateTable(sql string) (*createTable, error) {
	ts, err := tokenize(sql)
	if err != nil {
		return nil, err
	}
	open := slices.IndexFunc(ts, func(t token) bool { return t.is("(") })
	if len(ts) < 3 || !ts[0].is("create") || open < 2 {
		return nil, fmt.Errorf("not a CREATE TABLE statement: %.60q", sql)
	}
	ct := &createTable{name: ts[open-1]}
	end, err := group(ts, open)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ct.name.text, err)
	}
	for _, item := range split(ts[open+1 : end-1]) {
		if len(item) == 0 {
			return nil, fmt.Errorf("%s: an empty definition", ct.name.text)
		}
		if slices.ContainsFunc(tableConstraintStart, item[0].is) {
			ct.constraints = append(ct.constraints, item)
		} else {
			ct.columns = append(ct.columns, item)
		}
	}
	var opts []string
	for _, o := range split(ts[end:]) {
		if len(o) > 1 || len(o) == 1 && !o[0].is(";") {
			opts = append(opts, norm(o))
		}
	}
	slices.Sort(opts)
	ct.options = strings.Join(opts, ", ")
	return ct, nil
}

// columnStart lists the keywords that start a column constraint.
var columnStart = []string{"constraint", "primary", "not", "null", "unique", "check", "default", "collate", "references", "generated", "as"}

// clauses splits the column constraints of a column definition, which follow its type, into
// clauses that each start with a keyword of columnStart. It returns the type and the clauses.
func clauses(def []token) (typ []token, out [][]token, err error) {
	starts := func(i int) bool {
		if !slices.ContainsFunc(columnStart, def[i].is) {
			return false
		}
		// NOT DEFERRABLE belongs to a foreign-key clause.
		return !def[i].is("not") || i+1 >= len(def) || !def[i+1].is("deferrable")
	}
	i := 0
	for i < len(def) && !starts(i) {
		if def[i].is("(") {
			if i, err = group(def, i); err != nil {
				return nil, nil, err
			}
			continue
		}
		i++
	}
	typ = def[:i]
	for i < len(def) {
		start := i
		if def[i].is("constraint") {
			i += 2
		}
		if i >= len(def) {
			return nil, nil, fmt.Errorf("a constraint without a definition")
		}
		switch {
		case def[i].is("default"):
			i++
			if i < len(def) && (def[i].is("+") || def[i].is("-")) {
				i++
			}
			if i < len(def) && def[i].is("(") {
				if i, err = group(def, i); err != nil {
					return nil, nil, err
				}
			} else {
				i++
			}
		case def[i].is("collate"):
			i += 2
		case def[i].is("not") && i+1 < len(def) && def[i+1].is("null"):
			i += 2
		case def[i].is("generated"):
			// GENERATED ALWAYS AS: the AS does not start another clause.
			i += 3
		default:
			i++
		}
		for i < len(def) && !starts(i) {
			if def[i].is("(") {
				if i, err = group(def, i); err != nil {
					return nil, nil, err
				}
				continue
			}
			i++
		}
		out = append(out, def[start:min(i, len(def))])
	}
	return typ, out, nil
}

// fkTable returns the table that the REFERENCES clause in ts names.
func fkTable(ts []token) string {
	i := slices.IndexFunc(ts, func(t token) bool { return t.is("references") })
	if i < 0 || i+1 >= len(ts) {
		return ""
	}
	return identName(ts[i+1])
}

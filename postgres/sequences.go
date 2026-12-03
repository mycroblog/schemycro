// SPDX-License-Identifier: MIT

package postgres

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"strings"

	"github.com/mycroblog/schemycro"
)

// inspectSequences reads the sequences the schema creates into s, with their owners. The
// sequences of identity columns are read with their columns.
func inspectSequences(ctx context.Context, q querier, s *schemycro.Schema) error {
	return scan(ctx, q, `
SELECT c.relname, format_type(s.seqtypid, NULL), s.seqstart, s.seqincrement, s.seqmin, s.seqmax, s.seqcache,
       s.seqcycle, COALESCE(o.relname, ''), COALESCE(a.attname, '')
FROM pg_sequence s JOIN pg_class c ON c.oid = s.seqrelid JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_depend d ON d.classid = 'pg_class'::regclass AND d.objid = c.oid
  AND d.refclassid = 'pg_class'::regclass AND d.refobjsubid > 0 AND d.deptype = 'a'
LEFT JOIN pg_class o ON o.oid = d.refobjid
LEFT JOIN pg_attribute a ON a.attrelid = d.refobjid AND a.attnum = d.refobjsubid
WHERE n.nspname = $1 AND `+own("c")+` AND NOT EXISTS (
  SELECT 1 FROM pg_depend di WHERE di.classid = 'pg_class'::regclass AND di.objid = c.oid AND di.deptype = 'i')
ORDER BY 1`, s.Name, func(rows *sql.Rows) error {
		q := &schemycro.Sequence{}
		if err := rows.Scan(&q.Name, &q.Type, &q.Start, &q.Increment, &q.Min, &q.Max, &q.Cache, &q.Cycle,
			&q.OwnedBy.Relation, &q.OwnedBy.Column); err != nil {
			return err
		}
		q.Def = "CREATE SEQUENCE " + quoteIdent(q.Name) + " " + sequenceOptions(q)
		s.Sequences = append(s.Sequences, q)
		return nil
	})
}

// sequenceOptions writes the options of q as CREATE SEQUENCE and ALTER SEQUENCE take them.
func sequenceOptions(q *schemycro.Sequence) string {
	i := func(n int64) string { return strconv.FormatInt(n, 10) }
	out := "AS " + q.Type + " INCREMENT BY " + i(q.Increment) + " MINVALUE " + i(q.Min) + " MAXVALUE " + i(q.Max) +
		" START WITH " + i(q.Start) + " CACHE " + i(q.Cache)
	if q.Cycle {
		return out + " CYCLE"
	}
	return out + " NO CYCLE"
}

// alterSequences returns, by signature, the ALTER SEQUENCE statement that changes the options of
// each sequence that stays and changes them, which keeps its current value.
func alterSequences(cur, des *schemycro.Schema) map[string][]string {
	out := map[string][]string{}
	for _, c := range cur.Sequences {
		for _, d := range des.Sequences {
			if c.Name == d.Name && c.Def != d.Def {
				out[d.Signature()] = []string{"ALTER SEQUENCE " + quoteIdent(d.Name) + " " + sequenceOptions(d)}
			}
		}
	}
	return out
}

// owners returns the statements that take from the sequences of cur the owners that change, or
// whose sequence goes, so that dropping the column does not drop the sequence; and those that
// give the sequences of des the owners that change, once their tables have their columns.
func (p *planner) owners() (first, last []string) {
	for _, c := range p.cur.Sequences {
		var owner schemycro.Use
		for _, d := range p.des.Sequences {
			if d.Name == c.Name {
				owner = d.OwnedBy
			}
		}
		if c.OwnedBy.Relation != "" && c.OwnedBy != owner {
			first = append(first, "ALTER SEQUENCE "+quoteIdent(c.Name)+" OWNED BY NONE")
		}
	}
	for _, d := range p.des.Sequences {
		var owner schemycro.Use
		for _, c := range p.cur.Sequences {
			if c.Name == d.Name {
				owner = c.OwnedBy
			}
		}
		if d.OwnedBy.Relation != "" && d.OwnedBy != owner {
			last = append(last, "ALTER SEQUENCE "+quoteIdent(d.Name)+" OWNED BY "+
				quoteIdent(d.OwnedBy.Relation)+"."+quoteIdent(d.OwnedBy.Column))
		}
	}
	return first, last
}

// sequenceOption matches one option of a sequence as sequenceOptions and the identity options
// of a column write them.
var sequenceOption = regexp.MustCompile(`(INCREMENT BY|MINVALUE|MAXVALUE|START WITH|CACHE) -?[0-9]+|(NO )?CYCLE`)

// identities returns the statements that set the sequence of each column the plan makes an
// identity column after the greatest of its values (the least, when it counts down), when that
// is not before where the sequence starts.
func (p *planner) identities() []string {
	var out []string
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil {
			continue
		}
		for _, dc := range dt.Columns {
			if cc := ct.Column(dc.Name); cc == nil || cc.Identity != "" || dc.Identity == "" {
				continue
			}
			var increment, start string
			for _, o := range sequenceOption.FindAllString(dc.IdentityOptions, -1) {
				if v, ok := strings.CutPrefix(o, "INCREMENT BY "); ok {
					increment = v
				}
				if v, ok := strings.CutPrefix(o, "START WITH "); ok {
					start = v
				}
			}
			last, past := "max", ">="
			if strings.HasPrefix(increment, "-") {
				last, past = "min", "<="
			}
			out = append(out, "SELECT setval(pg_get_serial_sequence("+quoteLiteral(quoteIdent(dt.Name))+", "+
				quoteLiteral(dc.Name)+"), v) FROM (SELECT "+last+"("+quoteIdent(dc.Name)+") AS v FROM "+
				quoteIdent(dt.Name)+") x WHERE v "+past+" "+start)
		}
	}
	return out
}

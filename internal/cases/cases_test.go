// SPDX-License-Identifier: MIT

// Package cases_test runs the corpus of testdata on both dialects: one directory per case,
// holding for each dialect it applies to <dialect>.from.sql, <dialect>.to.sql, optionally
// <dialect>.rows.sql (rows inserted after from), <dialect>.kinds (the kinds of change the
// plan makes, one per line), and optionally postgres.since (the first major version of
// PostgreSQL whose syntax the case uses; it is skipped on earlier ones). For each, it applies from on an empty database, inserts the rows,
// plans and applies to, and checks that the catalog equals to applied from empty and that a
// second diff is empty. It fails if a kind of change that a dialect produces appears in no case,
// or if a page of docs/gallery, which shows the plans, is out of date (see gallery).
//
// PostgreSQL runs when SCHEMYCRO_PG_URL is set.
package cases_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/postgres"
	"github.com/mycroblog/schemycro/sqlite"
)

// allKinds are the kinds of change. PostgreSQL produces all but those of SQLite's column
// definitions and virtual tables; SQLite all but those of partitions, column options, exclusion constraints, extended
// statistics, row-level security and policies, rules, collations, operators and their classes
// and families, text search dictionaries and configurations, domains, composite types,
// range types, enum types, base types, conversions, sequences, identity columns, comments, privileges, materialized views, functions
// and the enabled state of triggers.
var allKinds = []schemycro.ChangeKind{
	schemycro.AddTable, schemycro.DropTable, schemycro.ChangeTableOptions,
	schemycro.AttachPartition, schemycro.DetachPartition,
	schemycro.AddVirtualTable, schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
	schemycro.AddColumn, schemycro.AddNotNullColumn, schemycro.DropColumn,
	schemycro.ChangeColumnType, schemycro.SetColumnNotNull, schemycro.DropColumnNotNull,
	schemycro.ChangeColumnDefault, schemycro.ChangeColumnCollation, schemycro.ChangeColumnGenerated,
	schemycro.ChangeColumn, schemycro.ChangeColumnOptions,
	schemycro.AddPrimaryKey, schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey,
	schemycro.AddUnique, schemycro.DropUnique, schemycro.ChangeUnique,
	schemycro.AddCheck, schemycro.DropCheck, schemycro.ChangeCheck,
	schemycro.AddForeignKey, schemycro.DropForeignKey, schemycro.ChangeForeignKey,
	schemycro.AddExclusion, schemycro.DropExclusion, schemycro.ChangeExclusion,
	schemycro.AddIndex, schemycro.AddUniqueIndex, schemycro.DropIndex,
	schemycro.ChangeIndex, schemycro.ChangeUniqueIndex,
	schemycro.AddView, schemycro.DropView, schemycro.ChangeView,
	schemycro.AddMaterializedView, schemycro.DropMaterializedView, schemycro.ChangeMaterializedView,
	schemycro.AddStatistics, schemycro.DropStatistics, schemycro.ChangeStatistics,
	schemycro.ChangeRowSecurity, schemycro.AddPolicy, schemycro.DropPolicy, schemycro.ChangePolicy,
	schemycro.AddRule, schemycro.DropRule, schemycro.ChangeRule,
	schemycro.AddCollation, schemycro.DropCollation, schemycro.ChangeCollation,
	schemycro.AddOperator, schemycro.DropOperator, schemycro.ChangeOperator,
	schemycro.AddOperatorClass, schemycro.DropOperatorClass, schemycro.ChangeOperatorClass,
	schemycro.AddOperatorFamily, schemycro.DropOperatorFamily,
	schemycro.AddTextSearchDictionary, schemycro.DropTextSearchDictionary, schemycro.ChangeTextSearchDictionary,
	schemycro.AddTextSearchConfiguration, schemycro.DropTextSearchConfiguration,
	schemycro.ChangeTextSearchConfiguration,
	schemycro.AddDomain, schemycro.DropDomain, schemycro.ChangeDomainType, schemycro.ChangeDomainCollation,
	schemycro.ChangeDomainDefault, schemycro.SetDomainNotNull, schemycro.DropDomainNotNull,
	schemycro.AddDomainCheck, schemycro.DropDomainCheck, schemycro.ChangeDomainCheck,
	schemycro.AddType, schemycro.DropType, schemycro.AddTypeAttribute, schemycro.DropTypeAttribute,
	schemycro.ChangeTypeAttribute,
	schemycro.AddRange, schemycro.DropRange, schemycro.ChangeRange,
	schemycro.AddEnum, schemycro.DropEnum, schemycro.AddEnumValue, schemycro.ChangeEnum,
	schemycro.AddBaseType, schemycro.DropBaseType, schemycro.ChangeBaseType,
	schemycro.AddConversion, schemycro.DropConversion, schemycro.ChangeConversion,
	schemycro.AddSequence, schemycro.DropSequence, schemycro.ChangeSequence,
	schemycro.AddIdentity, schemycro.DropIdentity, schemycro.ChangeIdentity,
	schemycro.ChangeComment, schemycro.ChangePrivileges,
	schemycro.AddTrigger, schemycro.DropTrigger, schemycro.ChangeTrigger, schemycro.ChangeTriggerEnabled,
	schemycro.AddFunction, schemycro.DropFunction, schemycro.ChangeFunction,
}

var (
	sqliteOnly = []schemycro.ChangeKind{
		schemycro.ChangeColumn,
		schemycro.AddVirtualTable, schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
	}
	postgresOnly = []schemycro.ChangeKind{
		schemycro.AttachPartition, schemycro.DetachPartition,
		schemycro.ChangeColumnOptions,
		schemycro.AddExclusion, schemycro.DropExclusion, schemycro.ChangeExclusion,
		schemycro.AddStatistics, schemycro.DropStatistics, schemycro.ChangeStatistics,
		schemycro.ChangeRowSecurity, schemycro.AddPolicy, schemycro.DropPolicy, schemycro.ChangePolicy,
		schemycro.AddRule, schemycro.DropRule, schemycro.ChangeRule,
		schemycro.AddCollation, schemycro.DropCollation, schemycro.ChangeCollation,
		schemycro.AddOperator, schemycro.DropOperator, schemycro.ChangeOperator,
		schemycro.AddOperatorClass, schemycro.DropOperatorClass, schemycro.ChangeOperatorClass,
		schemycro.AddOperatorFamily, schemycro.DropOperatorFamily,
		schemycro.AddTextSearchDictionary, schemycro.DropTextSearchDictionary, schemycro.ChangeTextSearchDictionary,
		schemycro.AddTextSearchConfiguration, schemycro.DropTextSearchConfiguration,
		schemycro.ChangeTextSearchConfiguration,
		schemycro.AddDomain, schemycro.DropDomain, schemycro.ChangeDomainType, schemycro.ChangeDomainCollation,
		schemycro.ChangeDomainDefault, schemycro.SetDomainNotNull, schemycro.DropDomainNotNull,
		schemycro.AddDomainCheck, schemycro.DropDomainCheck, schemycro.ChangeDomainCheck,
		schemycro.AddType, schemycro.DropType, schemycro.AddTypeAttribute, schemycro.DropTypeAttribute,
		schemycro.ChangeTypeAttribute,
		schemycro.AddRange, schemycro.DropRange, schemycro.ChangeRange,
		schemycro.AddEnum, schemycro.DropEnum, schemycro.AddEnumValue, schemycro.ChangeEnum,
		schemycro.AddBaseType, schemycro.DropBaseType, schemycro.ChangeBaseType,
		schemycro.AddConversion, schemycro.DropConversion, schemycro.ChangeConversion,
		schemycro.AddSequence, schemycro.DropSequence, schemycro.ChangeSequence,
		schemycro.AddIdentity, schemycro.DropIdentity, schemycro.ChangeIdentity,
		schemycro.ChangeComment, schemycro.ChangePrivileges,
		schemycro.ChangeTriggerEnabled,
		schemycro.AddMaterializedView, schemycro.DropMaterializedView, schemycro.ChangeMaterializedView,
		schemycro.AddFunction, schemycro.DropFunction, schemycro.ChangeFunction,
	}
)

// without returns kinds without those of except.
func without(kinds, except []schemycro.ChangeKind) []schemycro.ChangeKind {
	var out []schemycro.ChangeKind
	for _, k := range kinds {
		if !slices.Contains(except, k) {
			out = append(out, k)
		}
	}
	return out
}

type testCase struct {
	name             string
	from, to, rows   string
	kinds            []schemycro.ChangeKind
	fromFile, toFile string
	// since is the first major version of PostgreSQL the case runs on, or 0.
	since int
}

// load reads the cases of dialect.
func load(t *testing.T, dialect string) []testCase {
	t.Helper()
	testdata := os.DirFS("testdata")
	dirs, err := fs.ReadDir(testdata, ".")
	if err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		b, err := fs.ReadFile(testdata, path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return string(b)
	}
	var out []testCase
	for _, d := range dirs {
		dir := d.Name()
		c := testCase{
			name:     d.Name(),
			fromFile: path.Join(dir, dialect+".from.sql"),
			toFile:   path.Join(dir, dialect+".to.sql"),
		}
		c.from, c.to = read(c.fromFile), read(c.toFile)
		if c.to == "" {
			continue
		}
		c.rows = read(path.Join(dir, dialect+".rows.sql"))
		for _, k := range strings.Split(read(path.Join(dir, dialect+".kinds")), "\n") {
			if k = strings.TrimSpace(k); k != "" {
				c.kinds = append(c.kinds, schemycro.ChangeKind(k))
			}
		}
		if len(c.kinds) == 0 {
			t.Fatalf("%s: no %s.kinds", dir, dialect)
		}
		if since := strings.TrimSpace(read(path.Join(dir, dialect+".since"))); since != "" {
			if c.since, err = strconv.Atoi(since); err != nil {
				t.Fatalf("%s: %s.since: %v", dir, dialect, err)
			}
		}
		out = append(out, c)
	}
	return out
}

// coverage fails the test if a kind of change that the dialect produces appears in no case.
func coverage(t *testing.T, cases []testCase, produced []schemycro.ChangeKind) {
	t.Helper()
	for _, k := range produced {
		if !slices.ContainsFunc(cases, func(c testCase) bool { return slices.Contains(c.kinds, k) }) {
			t.Errorf("no case produces %q", k)
		}
	}
}

// databases holds what one case needs: the target, which holds from and the rows; the fresh
// database, which holds to; and the scratch connection for Desired.
type databases struct {
	d, freshDialect    schemycro.Dialect
	target, fresh, dev *sql.Conn
}

// run plans and applies the case, checks the result, and returns the plan.
func (c testCase) run(t *testing.T, db databases) *schemycro.Plan {
	t.Helper()
	ctx := t.Context()
	des, err := db.d.Desired(ctx, db.dev, c.to)
	if err != nil {
		t.Fatalf("desired %s: %v", c.toFile, err)
	}
	cur, err := db.d.Inspect(ctx, db.target)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	p, err := db.d.Plan(cur, des)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	t.Logf("plan:\n%s", strings.Join(p.Statements, ";\n"))
	if len(p.AfterCommit) > 0 {
		t.Logf("after the commit:\n%s", strings.Join(p.AfterCommit, ";\n"))
	}
	var kinds []schemycro.ChangeKind
	for _, ch := range p.Changes {
		if !slices.Contains(kinds, ch.Kind) {
			kinds = append(kinds, ch.Kind)
		}
	}
	want := slices.Clone(c.kinds)
	slices.Sort(kinds)
	slices.Sort(want)
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds of change %q, want %q; changes:\n%s", kinds, want, lines(p.Changes))
	}
	if err := db.d.Apply(ctx, db.target, p); err != nil {
		t.Fatalf("apply: %v", err)
	}
	after, err := db.d.Inspect(ctx, db.target)
	if err != nil {
		t.Fatalf("inspect after: %v", err)
	}
	fresh, err := db.freshDialect.Inspect(ctx, db.fresh)
	if err != nil {
		t.Fatalf("inspect fresh: %v", err)
	}
	if left := diff.Changes(after, fresh); len(left) > 0 {
		t.Errorf("the catalog differs from %s applied from empty:\n%s", c.toFile, lines(left))
	}
	if again := db.d.Diff(after, des); len(again) > 0 {
		t.Errorf("the second diff is not empty:\n%s", lines(again))
	}
	return p
}

func lines(cs []schemycro.Change) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString("  " + c.String() + "\n")
	}
	return b.String()
}

func TestSQLite(t *testing.T) {
	cases := load(t, "sqlite")
	coverage(t, cases, without(allKinds, postgresOnly))
	g := newGallery(t, "sqlite.md", sqliteGallery, len(cases), nil)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			open := func(ddl string) *sql.Conn {
				db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
				if err != nil {
					t.Fatal(err)
				}
				db.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = db.Close() })
				conn, err := db.Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
				if _, err := conn.ExecContext(t.Context(), ddl); err != nil {
					t.Fatal(err)
				}
				return conn
			}
			d := sqlite.New()
			g.add(c, c.run(t, databases{
				d: d, freshDialect: d,
				target: open(c.from + "\n" + c.rows), fresh: open(c.to), dev: open(""),
			}))
		})
	}
}

func TestPostgres(t *testing.T) {
	cases := load(t, "postgres")
	coverage(t, cases, without(allKinds, sqliteOnly))
	runPostgres(t, cases, "postgres.md", postgresGallery, nil)
}

// TestPostgresOnline runs the cases with online plans (see postgres.Online).
func TestPostgresOnline(t *testing.T) {
	runPostgres(t, load(t, "postgres"), "postgres-online.md", onlineGallery, func(p *schemycro.Plan) bool {
		return len(p.AfterCommit) > 0
	}, postgres.Online(time.Minute))
}

// runPostgres runs cases on the database of SCHEMYCRO_PG_URL, with the target's dialect made
// with opts. On the PostgreSQL version of the gallery, it checks the gallery page file, with
// intro, of the plans that keep accepts (all if keep is nil).
func runPostgres(t *testing.T, cases []testCase, file, intro string, keep func(*schemycro.Plan) bool, opts ...postgres.Option) {
	t.Helper()
	url := os.Getenv("SCHEMYCRO_PG_URL")
	if url == "" {
		t.Skip("SCHEMYCRO_PG_URL is not set")
	}
	pool, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	var version int
	if err := pool.QueryRowContext(t.Context(), "SELECT current_setting('server_version_num')::integer").Scan(&version); err != nil {
		t.Fatal(err)
	}
	var g *gallery
	if version/10000 == galleryPostgres {
		g = newGallery(t, file, intro, len(cases), keep)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if version < c.since*10000 {
				t.Skipf("needs PostgreSQL %d", c.since)
			}
			t.Parallel()
			conn := func() *sql.Conn {
				conn, err := pool.Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = conn.Close() })
				return conn
			}
			// schema creates a schema with a unique name holding ddl, dropped when the test
			// ends.
			schema := func(conn *sql.Conn, ddl string) string {
				b := make([]byte, 6)
				_, _ = rand.Read(b)
				name := "cases_" + hex.EncodeToString(b)
				t.Cleanup(func() {
					_, _ = conn.ExecContext(context.WithoutCancel(t.Context()), "DROP SCHEMA IF EXISTS "+name+" CASCADE")
				})
				q := fmt.Sprintf("CREATE SCHEMA %s; SET search_path TO %s, public; %s; RESET search_path", name, name, ddl)
				if _, err := conn.ExecContext(t.Context(), q); err != nil {
					t.Fatal(err)
				}
				return name
			}
			target, fresh := conn(), conn()
			targetSchema, freshSchema := schema(target, c.from+"\n"+c.rows), schema(fresh, c.to)
			p := c.run(t, databases{
				d:            postgres.New(targetSchema, opts...),
				freshDialect: postgres.New(freshSchema),
				target:       target, fresh: fresh, dev: conn(),
			})
			if g != nil {
				g.add(c, p)
			}
		})
	}
}

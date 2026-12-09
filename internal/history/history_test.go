// SPDX-License-Identifier: MIT

// Package history_test is the convergence check of ADR-0023 §2 of mycroblog/my: for every pair
// of consecutive revisions of my's desired schema, a database at the old revision, brought to
// the new one by schemycro, equals the new revision applied from empty, and a second diff is
// empty.
//
// It runs when SCHEMYCRO_MY_REPO names a clone of mycroblog/my with the history of schema/ on
// its main branch; PostgreSQL also needs SCHEMYCRO_PG_URL.
package history_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
	"github.com/mycroblog/schemycro/postgres"
	"github.com/mycroblog/schemycro/sqlite"
)

// since is the first revision of my's per-module schema layout.
const since = "31ee0fad6"

type revision struct {
	rev       string
	ddl, boot string
}

// repo returns the path of the clone of mycroblog/my, or skips the test.
func repo(t *testing.T) string {
	t.Helper()
	path := os.Getenv("SCHEMYCRO_MY_REPO")
	if path == "" {
		t.Skip("SCHEMYCRO_MY_REPO is not set")
	}
	return path
}

// objects reads the objects of a git repository through one git cat-file --batch process.
type objects struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
}

func openObjects(t *testing.T, dir string) *objects {
	t.Helper()
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	o := &objects{cmd: cmd, in: in, out: bufio.NewReader(out)}
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	return o
}

// read returns the content and type of the object named name, such as "<rev>:schema", or ok
// false if there is none.
func (o *objects) read(t *testing.T, name string) (content []byte, typ string, ok bool) {
	t.Helper()
	if _, err := io.WriteString(o.in, name+"\n"); err != nil {
		t.Fatal(err)
	}
	header, err := o.out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(header)
	if len(f) == 2 && f[1] == "missing" {
		return nil, "", false
	}
	if len(f) != 3 {
		t.Fatalf("git cat-file: %q", header)
	}
	size, err := strconv.Atoi(f[2])
	if err != nil {
		t.Fatal(err)
	}
	content = make([]byte, size+1) // the content and a newline
	if _, err := io.ReadFull(o.out, content); err != nil {
		t.Fatal(err)
	}
	return content[:size], f[1], true
}

// tree returns the names of the entries of the tree object named name, with "/" after those
// that are trees.
func (o *objects) tree(t *testing.T, name string) []string {
	t.Helper()
	b, typ, ok := o.read(t, name)
	if !ok || typ != "tree" {
		return nil
	}
	var out []string
	// Each entry is "<mode> <name>\x00" and a 20-byte object id.
	for len(b) > 0 {
		sp, nul := bytes.IndexByte(b, ' '), bytes.IndexByte(b, 0)
		if sp < 0 || nul < sp || len(b) < nul+21 {
			t.Fatalf("git cat-file: a malformed tree %s", name)
		}
		entry := string(b[sp+1 : nul])
		if string(b[:sp]) == "40000" {
			entry += "/"
		}
		out = append(out, entry)
		b = b[nul+21:]
	}
	return out
}

var bootstraps = []string{"schema/ddl/postgres.bootstrap.sql", "schema/postgres.bootstrap.sql"}

var moduleName = regexp.MustCompile(`^\d\d-[^/]+$`)

// history returns the revisions of the desired schema of dialect on the first-parent line of
// main since the per-module layout, each with the schema files concatenated in module order
// and, for PostgreSQL, the bootstrap SQL. Consecutive revisions whose schema is the same are
// one revision.
func history(t *testing.T, dir, dialect string) []revision {
	t.Helper()
	log := exec.Command("git", "log", "--first-parent", "--reverse", "--format=%H", since+"^..main", "--", "schema/")
	log.Dir = dir
	list, err := log.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	o := openObjects(t, dir)
	var out []revision
	seen := ""
	for _, rev := range strings.Fields(string(list)) {
		// schema/<NN>-<module>/<dialect>.sql, or the earlier schema/<dialect>/<NN>-<module>.sql.
		type module struct{ key, path string }
		var modules []module
		for _, e := range o.tree(t, rev+":schema") {
			if name := strings.TrimSuffix(e, "/"); name != e && moduleName.MatchString(name) {
				modules = append(modules, module{name, "schema/" + name + "/" + dialect + ".sql"})
			}
		}
		for _, e := range o.tree(t, rev+":schema/"+dialect) {
			if name := strings.TrimSuffix(e, ".sql"); name != e && moduleName.MatchString(name) {
				modules = append(modules, module{name, "schema/" + dialect + "/" + e})
			}
		}
		slices.SortFunc(modules, func(a, b module) int { return strings.Compare(a.key, b.key) })
		var b strings.Builder
		for _, m := range modules {
			if text, _, ok := o.read(t, rev+":"+m.path); ok {
				b.Write(text)
				b.WriteString("\n")
			}
		}
		r := revision{rev: rev[:12], ddl: b.String()}
		if dialect == "postgres" {
			for _, p := range bootstraps {
				if text, _, ok := o.read(t, rev+":"+p); ok {
					r.boot = string(text)
					break
				}
			}
		}
		sum := fmt.Sprintf("%x", sha256.Sum256([]byte(r.boot+"\x00"+r.ddl)))
		if sum == seen {
			continue
		}
		seen = sum
		out = append(out, r)
	}
	if len(out) < 2 {
		t.Fatalf("%d revisions of the %s schema since %s", len(out), dialect, since)
	}
	return out
}

// pair is the work of one pair of revisions on one dialect.
type pair struct {
	d schemycro.Dialect
	// target holds the old revision and receives the plan; fresh holds the new revision; dev is
	// the scratch connection for Desired.
	target, fresh, dev *sql.Conn
	// freshDialect inspects fresh.
	freshDialect schemycro.Dialect
}

// check plans and applies the new revision on the target and checks the result.
func (p pair) check(ctx context.Context, ddl string) error {
	des, err := p.d.Desired(ctx, p.dev, ddl)
	if err != nil {
		return fmt.Errorf("desired: %w", err)
	}
	cur, err := p.d.Inspect(ctx, p.target)
	if err != nil {
		return fmt.Errorf("inspect: %w", err)
	}
	plan, err := p.d.Plan(cur, des)
	if err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	if err := p.d.Apply(ctx, p.target, plan); err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	after, err := p.d.Inspect(ctx, p.target)
	if err != nil {
		return fmt.Errorf("inspect after: %w", err)
	}
	fresh, err := p.freshDialect.Inspect(ctx, p.fresh)
	if err != nil {
		return fmt.Errorf("inspect fresh: %w", err)
	}
	if left := diff.Changes(after, fresh); len(left) > 0 {
		return fmt.Errorf("the catalog differs from the new schema applied from empty:\n%s", lines(left))
	}
	if again := p.d.Diff(after, des); len(again) > 0 {
		return fmt.Errorf("the second diff is not empty:\n%s", lines(again))
	}
	return nil
}

func lines(cs []schemycro.Change) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString("  " + c.String() + "\n")
	}
	return b.String()
}

func TestHistorySQLite(t *testing.T) {
	dir := repo(t)
	ctx := t.Context()
	revs := history(t, dir, "sqlite")
	// fromEmpty returns a new in-memory database holding r applied from empty.
	fromEmpty := func(r revision) (*sql.Conn, error) {
		db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_, err = c.ExecContext(ctx, r.ddl)
		return c, err
	}
	// prev holds the revision of the last pair applied from empty, which is the old revision of
	// the next pair; nil if applying it failed.
	prev, err := fromEmpty(revs[0])
	if err != nil {
		prev = nil
	}
	failed := 0
	for i := 1; i < len(revs); i++ {
		old, nw := revs[i-1], revs[i]
		target := prev
		fresh, freshErr := fromEmpty(nw)
		prev = fresh
		if freshErr != nil {
			prev = nil
		}
		err := func() error {
			if target == nil {
				var err error
				if target, err = fromEmpty(old); err != nil {
					return fmt.Errorf("old schema from empty: %w", err)
				}
			}
			if freshErr != nil {
				return fmt.Errorf("new schema from empty: %w", freshErr)
			}
			dev, err := fromEmpty(revision{})
			if err != nil {
				return err
			}
			d := sqlite.New()
			return pair{d: d, target: target, fresh: fresh, dev: dev, freshDialect: d}.check(ctx, nw.ddl)
		}()
		if target != nil {
			_ = target.Close()
		}
		if err != nil {
			failed++
			t.Errorf("sqlite %s..%s: %v", old.rev, nw.rev, err)
		}
	}
	t.Logf("sqlite: %d pairs, %d failed", len(revs)-1, failed)
}

func TestHistoryPostgres(t *testing.T) {
	dir := repo(t)
	url := os.Getenv("SCHEMYCRO_PG_URL")
	if url == "" {
		t.Skip("SCHEMYCRO_PG_URL is not set")
	}
	ctx := t.Context()
	revs := history(t, dir, "postgres")
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	conn := func() *sql.Conn {
		c, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c, dev := conn(), conn()
	// Two schemas take turns: the one that holds the new revision applied from empty for a
	// pair is the target of the next pair.
	schemas := [2]string{"history_a", "history_b"}
	defer func() {
		for _, name := range schemas {
			_, _ = c.ExecContext(context.WithoutCancel(ctx), "DROP SCHEMA IF EXISTS "+name+" CASCADE")
		}
		_ = c.Close()
		_ = dev.Close()
	}()
	fromEmpty := func(name string, r revision) error {
		if _, err := c.ExecContext(ctx, "RESET search_path; DROP SCHEMA IF EXISTS "+name+" CASCADE; CREATE SCHEMA "+name); err != nil {
			return err
		}
		if r.boot != "" {
			if _, err := c.ExecContext(ctx, r.boot); err != nil {
				return fmt.Errorf("bootstrap: %w", err)
			}
		}
		if _, err := c.ExecContext(ctx, "SET search_path TO "+name+", public"); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, r.ddl); err != nil {
			return err
		}
		_, err := c.ExecContext(ctx, "RESET search_path")
		return err
	}
	// ready reports whether the target schema holds the old revision of the next pair.
	target := 0
	ready := fromEmpty(schemas[target], revs[0]) == nil
	failed := 0
	for i := 1; i < len(revs); i++ {
		old, nw := revs[i-1], revs[i]
		freshName := schemas[1-target]
		freshErr := fromEmpty(freshName, nw)
		err := func() error {
			if !ready {
				if err := fromEmpty(schemas[target], old); err != nil {
					return fmt.Errorf("old schema from empty: %w", err)
				}
			}
			if freshErr != nil {
				return fmt.Errorf("new schema from empty: %w", freshErr)
			}
			// The bootstrap runs on the target before the plan, as my schema apply does.
			if nw.boot != "" {
				if _, err := c.ExecContext(ctx, nw.boot); err != nil {
					return fmt.Errorf("bootstrap: %w", err)
				}
			}
			p := pair{
				d:      postgres.New(schemas[target]),
				target: c, fresh: c, dev: dev,
				freshDialect: postgres.New(freshName),
			}
			return p.check(ctx, nw.ddl)
		}()
		if err != nil {
			failed++
			t.Errorf("postgres %s..%s: %v", old.rev, nw.rev, err)
		}
		target, ready = 1-target, freshErr == nil
	}
	t.Logf("postgres: %d pairs, %d failed", len(revs)-1, failed)
}

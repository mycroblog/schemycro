// SPDX-License-Identifier: MIT

package postgres

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mycroblog/schemycro"
	"github.com/mycroblog/schemycro/internal/diff"
)

// Plan implements schemycro.Dialect. First, each collation that changes is renamed, and the new
// and changed collations are created (see collations); the rest of the plan is made from the
// current schema as it is once they are renamed (see renameCollations). Then the statements run
// in this order, so that each one is valid when it runs:
//
//  0. the triggers, the rules (see decideRules), the policies (see decidePolicies), the
//     extended statistics objects (see statistics), then the views and the materialized views,
//     that go, or that the plan drops to create again, are dropped (see objects), with the
//     functions that read them;
//  1. the foreign keys that change or go, those that reference a table whose keys or column
//     types change, and those between tables that go, are dropped, one ALTER TABLE per table;
//  2. the indexes that change or go, and those that call a function that changes or goes, are
//     dropped;
//  3. the enum types gain the labels they gain in place (see alterEnums); the sequences lose
//     the owners that change or whose sequence goes (see owners); the
//     domains the plan keeps drop the defaults, NOT NULL and checks that change (see
//     alterDomains), and the composite types drop and add attributes (see alterTypes); what
//     calls a function that the plan drops is removed: defaults, generated
//     columns and checks, and the columns of a domain the plan drops are cast to its base type,
//     and those of a range type, an enum type or a base type it drops or of a composite type it
//     drops or changes the type of an attribute of, to text (see cast), one ALTER TABLE per table;
//  4. the tables and the other functions that go, or that the plan drops to create again, are
//     dropped, dependents first;
//  5. each table that stays and calls no function that the plan creates or changes gets one
//     ALTER TABLE with all its other actions: drop constraints, drop columns, change columns (a
//     type change casts the values with USING), add columns, add constraints;
//  6. the new tables are created, with their constraints other than foreign keys, and the
//     functions are created or replaced, each after what it needs, except those that read a view
//     the plan creates or replaces; then the composite types change the types of attributes, and
//     add the others;
//  7. the other tables that stay get their ALTER TABLE: what step 3 removed is put back, and the
//     stored generated columns and the checks that call a function whose body changed are
//     computed and checked again; then the columns made identity columns have their sequences
//     set after their values (see identities), the domains set and add their defaults, NOT NULL
//     and checks, and the sequences take the owners that change;
//  8. the new and changed indexes are created, and those step 2 dropped; then each table gets
//     one ALTER TABLE for its options and those of its columns, its replica identity and its
//     row-level security, each materialized view that stays one ALTER MATERIALIZED VIEW for the
//     settings of its columns, and
//     the extended statistics objects are created;
//  9. the foreign keys are added, one ALTER TABLE per table;
//  10. the views and the materialized views, and the functions step 6 left, are created or
//     replaced, each after what it needs;
//  11. the triggers are created, the rules created or replaced, and the policies created or
//     altered; then the objects get their comments (see comments) and their privileges (see
//     privileges);
//  12. the collations that go, and those renamed, are dropped.
//
// A changed primary key or unique constraint that foreign keys reference is thus dropped and
// recreated between the drop and the re-creation of those foreign keys.
func (d *Dialect) Plan(cur, des *schemycro.Schema) (*schemycro.Plan, error) {
	changes := diff.Changes(cur, des)
	cur, renamedTables, err := renameRecreated(cur, changes)
	if err != nil {
		return nil, err
	}
	cur, renamed, err := renameCollations(cur, changes)
	if err != nil {
		return nil, err
	}
	addValues := alterEnums(cur, des)
	in := standIns{create: map[string][]string{}, drop: map[string]string{}, kept: map[string]string{}}
	for _, e := range cur.Enums {
		if _, ok := addValues[e.Signature()]; ok {
			in.kept[e.Signature()] = e.Def
		}
	}
	pc, pd := partitionViews(withStandIns(cur, in), withStandIns(des, in))
	var goneColls []string
	for _, c := range changes {
		if c.Kind == schemycro.DropCollation {
			goneColls = append(goneColls, c.Table)
		}
	}
	p := planner{
		online: d.online, goneColls: append(goneColls, slices.Collect(maps.Values(renamed))...),
		cur: pc, des: pd, changes: diff.Changes(pc, pd),
		standIns: in, inPlace: alterTextSearch(cur, des), pseudo: map[string]*schemycro.Function{},
	}
	maps.Copy(p.inPlace, alterSequences(cur, des))
	maps.Copy(p.inPlace, alterBaseTypes(cur, des))
	for _, f := range slices.Concat(pd.Functions, pc.Functions) {
		if _, ok := in.drop[f.Signature()]; ok {
			p.pseudo[f.Signature()] = f
		}
	}
	p.objects()
	p.lateFunctions()
	p.tables()
	p.foreignKeys()
	var dropIdx, dropTables, addIdx []string
	after := afterCommit{indexes: map[string]bool{}, constraints: map[string]bool{}}
	// built holds the tables and materialized views that stay whose indexes the transaction
	// builds.
	built := map[string]bool{}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil {
			continue
		}
		for _, i := range ct.Indexes {
			di := dt.Index(i.Name)
			if di == nil || di.Def != i.Def || di.Unique != i.Unique || i.Invalid {
				continue // the diff drops or changes it
			}
			// An index that a table rebuild drops, or that calls a function that changes.
			if p.rebuilt[dt.Name] || p.calls(i.DependsOn, p.goneFns) || p.calls(i.DependsOn, p.replacedFns) {
				dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(i.Name))
				addIdx = append(addIdx, di.Def)
				built[dt.Name] = true
			}
		}
	}
	for _, m := range p.des.MaterializedViews {
		cm := p.cur.MaterializedView(m.Name)
		if cm == nil || p.goneViews[m.Name] {
			continue
		}
		for _, i := range cm.Indexes {
			di := m.Index(i.Name)
			if di != nil && di.Def == i.Def && di.Unique == i.Unique && !i.Invalid &&
				(p.calls(i.DependsOn, p.goneFns) || p.calls(i.DependsOn, p.replacedFns)) {
				dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(i.Name))
				addIdx = append(addIdx, di.Def)
				built[m.Name] = true
			}
		}
	}
	for _, c := range p.changes {
		dt := p.des.Table(c.Table)
		if dt == nil {
			if p.goneViews[c.Table] {
				continue // the indexes of a materialized view go and come with it
			}
			if m := p.des.MaterializedView(c.Table); m != nil {
				dt = &schemycro.Table{Name: m.Name, Indexes: m.Indexes}
			}
		}
		late := p.concurrently(c.Table, c.Object)
		drop := func() {
			if late {
				after.dropIdx = append(after.dropIdx, "DROP INDEX CONCURRENTLY IF EXISTS "+quoteIdent(c.Object))
				after.indexes[c.Object] = true
			} else {
				dropIdx = append(dropIdx, "DROP INDEX "+quoteIdent(c.Object))
			}
		}
		add := func() {
			if late {
				after.addIdx = append(after.addIdx, concurrently(dt.Index(c.Object).Def))
				after.indexes[c.Object] = true
			} else {
				addIdx = append(addIdx, dt.Index(c.Object).Def)
				built[c.Table] = true
			}
		}
		switch c.Kind {
		case schemycro.DropTable:
			dropTables = append(dropTables, c.Table)
		case schemycro.AddTable:
			for _, i := range dt.Indexes {
				addIdx = append(addIdx, i.Def)
			}
		case schemycro.DropIndex:
			drop()
		case schemycro.ChangeIndex, schemycro.ChangeUniqueIndex:
			drop()
			add()
		case schemycro.AddIndex, schemycro.AddUniqueIndex:
			add()
		}
	}
	p.lateConstraints(&after)
	p.validateLater(&after)
	p.notNullLater(&after)
	dropViews, createViews := p.views()
	dropTriggers, createTriggers := p.triggers()
	dropStatistics, createStatistics := p.statistics()
	dropPolicies, createPolicies := p.policies()
	dropRules, createRules := p.rules()
	firstColls, lastColls := collations(changes, des, renamed)
	detach, attach := partitions(pc, pd, p.changes)
	stmts := slices.Concat(renamedTables, firstColls, detach, dropTriggers, dropRules, dropPolicies, dropStatistics, dropViews)
	stmts = append(stmts, p.alterAll(cur, p.dropFK)...)
	stmts = append(stmts, dropIdx...)
	firstDomains, lastDomains := p.alterDomains()
	firstTypes, lastTypes := p.alterTypes()
	firstOwners, lastOwners := p.owners()
	for _, e := range des.Enums {
		stmts = append(stmts, addValues[e.Signature()]...)
	}
	stmts = append(stmts, firstOwners...)
	stmts = append(stmts, firstDomains...)
	stmts = append(stmts, firstTypes...)
	for _, t := range cur.Tables {
		if a := p.pre[t.Name]; len(a) > 0 {
			stmts = append(stmts, alterStmt(t.Name, a))
		}
	}
	// Dropping a partitioned table drops its partitions.
	dropTables = slices.DeleteFunc(dropTables, func(t string) bool { return slices.Contains(dropTables, p.cur.Table(t).PartitionOf) })
	stmts = append(stmts, p.drops(dropTables)...)
	for _, t := range des.Tables {
		if a := p.alter[t.Name]; len(a) > 0 && !p.post[t.Name] {
			stmts = append(stmts, alterStmt(t.Name, a))
		}
	}
	stmts = append(stmts, p.creates()...)
	stmts = append(stmts, lastTypes...)
	for _, t := range des.Tables {
		if a := p.alter[t.Name]; len(a) > 0 && p.post[t.Name] {
			stmts = append(stmts, alterStmt(t.Name, a))
		}
	}
	stmts = append(stmts, p.identities()...)
	stmts = append(stmts, lastDomains...)
	stmts = append(stmts, lastOwners...)
	stmts = append(stmts, addIdx...)
	stmts = append(stmts, p.options(stmts)...)
	stmts = append(stmts, attach...)
	stmts = append(stmts, createStatistics...)
	stmts = append(stmts, p.alterAll(des, p.addFK)...)
	stmts = append(stmts, createViews...)
	stmts = append(stmts, createTriggers...)
	stmts = append(stmts, createRules...)
	stmts = append(stmts, createPolicies...)
	// The comments see the indexes dropped after the commit as dropped.
	var dropped []string
	for _, s := range after.dropIdx {
		dropped = append(dropped, strings.Replace(s, " CONCURRENTLY IF EXISTS", "", 1))
	}
	stmts = append(stmts, comments(cur, des, in.drop, slices.Concat(stmts, dropped))...)
	stmts = append(stmts, privileges(cur, des, in.drop, stmts)...)
	stmts = append(stmts, lastColls...)
	// The comments of what comes after the commit come after it too.
	var inTx, comments []string
	for _, s := range stmts {
		if after.comments(s) {
			comments = append(comments, s)
		} else {
			inTx = append(inTx, s)
		}
	}
	return &schemycro.Plan{
		Changes: changes, Statements: inTx, Blocking: p.blocking(built, lastDomains, inTx),
		AfterCommit: slices.Concat(after.dropIdx, after.addIdx, after.validate, after.notNull, after.addCons, comments),
	}, nil
}

// blocking returns, sorted, the tables and materialized views that stay and that the
// transaction of the plan rewrites or reads in full while it holds a lock that blocks writes
// to them (see schemycro.Plan.Blocking), given those whose indexes it builds, the statements
// that change domains after the tables, and the statements of the transaction.
func (p *planner) blocking(built map[string]bool, domains, stmts []string) []string {
	out := map[string]bool{}
	for name := range built {
		out[name] = true
	}
	// holders are the signatures of the domains that the transaction checks again, and of the
	// types and domains that hold one.
	holders := map[string]bool{}
	for _, s := range domains {
		for _, d := range p.des.Domains {
			alter := "ALTER DOMAIN " + quoteIdent(d.Name) + " "
			if s == alter+"SET NOT NULL" || strings.HasPrefix(s, alter+"ADD CONSTRAINT ") && !strings.HasSuffix(s, " NOT VALID") {
				holders[d.Signature()] = true
			}
		}
	}
	held := func(fns []string) bool { return slices.ContainsFunc(fns, func(f string) bool { return holders[f] }) }
	for more := len(holders) > 0; more; {
		more = false
		for _, d := range p.cur.Domains {
			if !holders[d.Signature()] && held(d.DependsOn) {
				holders[d.Signature()], more = true, true
			}
		}
		for _, t := range p.cur.Types {
			if !holders[t.Signature()] && held(t.DependsOn) {
				holders[t.Signature()], more = true, true
			}
		}
		for _, r := range p.cur.Ranges {
			if !holders[r.Signature()] && held(r.DependsOn) {
				holders[r.Signature()], more = true, true
			}
		}
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil {
			continue
		}
		if slices.ContainsFunc(ct.Columns, func(c *schemycro.Column) bool { return held(c.DependsOn) }) {
			out[dt.Name] = true
		}
		for _, a := range slices.Concat(p.pre[dt.Name], p.alter[dt.Name], p.addFK[dt.Name]) {
			if scans(a, dt) {
				out[dt.Name] = true
			}
			for _, k := range dt.Constraints {
				if k.Kind == schemycro.ForeignKey && a == addConstraint(k) && p.cur.Table(k.References) != nil {
					out[k.References] = true // its lock blocks writes to the referenced table too
				}
			}
		}
		alter := "ALTER TABLE " + quoteIdent(dt.Name) + "\n"
		if slices.ContainsFunc(stmts, func(s string) bool {
			return strings.HasPrefix(s, alter) && (strings.Contains(s, "  SET LOGGED") || strings.Contains(s, "  SET UNLOGGED"))
		}) {
			out[dt.Name] = true
		}
	}
	for _, m := range p.des.MaterializedViews {
		if p.cur.MaterializedView(m.Name) != nil && p.goneViews[m.Name] {
			out[m.Name] = true
		}
	}
	// ATTACH PARTITION reads the table to check that its rows fit the bound.
	for _, c := range p.changes {
		if c.Kind == schemycro.AttachPartition {
			out[c.Table] = true
		}
	}
	return slices.Sorted(maps.Keys(out))
}

// scans reports whether the action a of an ALTER TABLE on dt rewrites the table or reads it in
// full: a change of column type, SET NOT NULL, a constraint that is checked or whose index is
// built, a column added with a stored generation expression, an identity or a default that
// calls a function, or a stored generation expression set.
func scans(a string, dt *schemycro.Table) bool {
	if def, ok := strings.CutPrefix(a, "ADD CONSTRAINT "); ok {
		return !strings.HasSuffix(def, " NOT VALID") && !strings.Contains(def, "NOT ENFORCED")
	}
	for _, c := range dt.Columns {
		col := quoteIdent(c.Name) + " "
		switch {
		case strings.HasPrefix(a, "ALTER COLUMN "+col+"TYPE "), a == "ALTER COLUMN "+col+"SET NOT NULL":
			return true
		case strings.HasPrefix(a, "ADD COLUMN "+col):
			return c.Generated != "" && c.GeneratedStored || c.Identity != "" || strings.Contains(c.Default, "(")
		case strings.HasPrefix(a, "ALTER COLUMN "+col+"SET EXPRESSION "):
			return c.GeneratedStored
		}
	}
	return false
}

// afterCommit holds the statements of an online plan that run after its transaction, in this
// order: the indexes dropped and built concurrently; the checks and foreign keys validated; the
// columns set NOT NULL; and the primary keys and unique constraints added with the indexes built
// for them, once their columns are NOT NULL. It also holds the names of those indexes, and of
// those constraints by table and name, whose comments wait for them.
type afterCommit struct {
	dropIdx, addIdx, validate, notNull, addCons []string
	indexes, constraints                        map[string]bool
}

// comments reports whether the statement s sets the comment of an index or a constraint that
// a holds.
func (a *afterCommit) comments(s string) bool {
	for name := range a.indexes {
		if strings.HasPrefix(s, "COMMENT ON INDEX "+quoteIdent(name)+" IS ") {
			return true
		}
	}
	for key := range a.constraints {
		table, name, _ := strings.Cut(key, ".")
		if strings.HasPrefix(s, "COMMENT ON CONSTRAINT "+quoteIdent(name)+" ON "+quoteIdent(table)+" IS ") {
			return true
		}
	}
	return false
}

// concurrently reports whether an online plan drops and builds the index named name of the
// table or materialized view on, or the index of its constraint named name, after its
// transaction: on stays, its replica identity does not use the
// index, no foreign key that the plan adds references on, as it needs the index in the
// transaction, and the current index uses no function or collation that the transaction drops.
func (p *planner) concurrently(on, name string) bool {
	if !p.online || p.goneViews[on] {
		return false
	}
	ct, dt := p.cur.Table(on), p.des.Table(on)
	var ci *schemycro.Index
	switch {
	case ct != nil && dt != nil:
		ci = ct.Index(name)
	case p.cur.MaterializedView(on) != nil && p.des.MaterializedView(on) != nil:
		ci = p.cur.MaterializedView(on).Index(name)
	default:
		return false
	}
	if ci != nil && (p.calls(ci.DependsOn, p.goneFns) || slices.ContainsFunc(p.goneColls, func(c string) bool {
		return strings.Contains(ci.Def, "COLLATE "+c) || strings.Contains(ci.Def, "COLLATE "+quoteIdent(c))
	})) {
		return false
	}
	if ct == nil {
		return true
	}
	// PostgreSQL builds no index of a partitioned table concurrently.
	if ct.PartitionBy != "" || dt.PartitionBy != "" {
		return false
	}
	if ct.ReplicaIdentity == "index "+name || dt.ReplicaIdentity == "index "+name {
		return false
	}
	for _, t := range p.des.Tables {
		for _, k := range t.Constraints {
			if k.Kind == schemycro.ForeignKey && k.References == on && slices.Contains(p.addFK[t.Name], addConstraint(k)) {
				return false
			}
		}
	}
	return true
}

// lateConstraints moves, in an online plan, the primary keys and unique constraints that the
// plan adds to a table that stays out of its ALTER TABLE (see concurrently): their index is
// built concurrently after the transaction, and the constraint added with USING INDEX.
// Temporal ones (WITHOUT OVERLAPS) stay, as USING INDEX takes only a B-tree index.
func (p *planner) lateConstraints(a *afterCommit) {
	for _, dt := range p.des.Tables {
		for _, k := range dt.Constraints {
			if k.Kind != schemycro.PrimaryKey && k.Kind != schemycro.Unique || k.Index == "" ||
				strings.Contains(k.Def, "WITHOUT OVERLAPS") || !p.concurrently(dt.Name, k.Name) {
				continue
			}
			i := slices.Index(p.alter[dt.Name], addConstraint(k))
			if i < 0 {
				continue
			}
			p.alter[dt.Name] = slices.Delete(p.alter[dt.Name], i, i+1)
			a.addIdx = append(a.addIdx, concurrently(k.Index))
			kind := "UNIQUE"
			if k.Kind == schemycro.PrimaryKey {
				kind = "PRIMARY KEY"
			}
			stmt := alterStmt(dt.Name, []string{"ADD CONSTRAINT " + quoteIdent(k.Name) + " " + kind + " USING INDEX " + quoteIdent(k.Name)})
			for _, d := range []string{" DEFERRABLE INITIALLY DEFERRED", " DEFERRABLE"} {
				if strings.HasSuffix(k.Def, d) {
					stmt += d
					break
				}
			}
			a.addCons = append(a.addCons, stmt)
			a.constraints[dt.Name+"."+k.Name] = true
		}
	}
}

// validateLater makes, in an online plan, the checks and foreign keys that the plan adds to the
// tables that stay, and the foreign keys of new tables, NOT VALID, so that adding them does not scan the table under its lock, and
// validates them after the transaction, which reads the rows without blocking writes. A
// constraint already NOT VALID or NOT ENFORCED in des is left as it is.
func (p *planner) validateLater(a *afterCommit) {
	if !p.online {
		return
	}
	for _, dt := range p.des.Tables {
		if p.attached(dt.Name) {
			continue
		}
		for _, k := range dt.Constraints {
			if k.Kind != schemycro.Check && k.Kind != schemycro.ForeignKey ||
				strings.HasSuffix(k.Def, " NOT VALID") || strings.Contains(k.Def, "NOT ENFORCED") {
				continue
			}
			add := addConstraint(k)
			for _, actions := range []map[string][]string{p.alter, p.addFK} {
				if i := slices.Index(actions[dt.Name], add); i >= 0 {
					actions[dt.Name][i] = add + " NOT VALID"
					a.validate = append(a.validate, alterStmt(dt.Name, []string{"VALIDATE CONSTRAINT " + quoteIdent(k.Name)}))
				}
			}
		}
	}
}

// attached reports whether the plan attaches table as a partition: ATTACH PARTITION, in the
// transaction, needs the table's checks valid and its columns NOT NULL as its partitioned
// table's are, so an online plan keeps those in the transaction.
func (p *planner) attached(table string) bool {
	return slices.ContainsFunc(p.changes, func(c schemycro.Change) bool {
		return c.Kind == schemycro.AttachPartition && c.Table == table
	})
}

// notNullLater makes, in an online plan, the columns of tables that stay NOT NULL without a
// scan of the table under its lock: the transaction adds a check that the column is not null,
// NOT VALID; after it, the check is validated, which reads the rows without blocking writes, and
// SET NOT NULL, which PostgreSQL proves from the check, drops the check with it. A column that
// becomes an identity column is set NOT NULL in the transaction, as ADD GENERATED needs it.
func (p *planner) notNullLater(a *afterCommit) {
	if !p.online {
		return
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil || p.attached(dt.Name) {
			continue
		}
		for _, dc := range dt.Columns {
			cc := ct.Column(dc.Name)
			if cc == nil || cc.NotNull || !dc.NotNull || cc.Identity == "" && dc.Identity != "" {
				continue
			}
			set := "ALTER COLUMN " + quoteIdent(dc.Name) + " SET NOT NULL"
			i := slices.Index(p.alter[dt.Name], set)
			if i < 0 {
				continue
			}
			check := notNullCheck(ct, dt, dc.Name)
			p.alter[dt.Name][i] = "ADD CONSTRAINT " + quoteIdent(check) + " CHECK (" + quoteIdent(dc.Name) + " IS NOT NULL) NOT VALID"
			a.validate = append(a.validate, alterStmt(dt.Name, []string{"VALIDATE CONSTRAINT " + quoteIdent(check)}))
			a.notNull = append(a.notNull, alterStmt(dt.Name, []string{set, "DROP CONSTRAINT " + quoteIdent(check)}))
		}
	}
}

// notNullCheck names the check that stands for NOT NULL on the column of ct and dt while an
// online plan makes it NOT NULL: a name that neither table gives a constraint, and short enough
// that PostgreSQL keeps it whole.
func notNullCheck(ct, dt *schemycro.Table, column string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(column))
	base := fmt.Sprintf("schemycro_not_null_%08x", h.Sum32())
	name := base
	for n := 2; ct.Constraint("name "+name) != nil || dt.Constraint("name "+name) != nil; n++ {
		name = base + "_" + strconv.Itoa(n)
	}
	return name
}

// concurrently turns the CREATE INDEX statement def into one that builds the index without
// blocking writes to its table.
func concurrently(def string) string {
	return strings.Replace(def, " INDEX ", " INDEX CONCURRENTLY ", 1)
}

type planner struct {
	// online reports whether the plan is online (see Online), and goneColls are the collations
	// the plan drops, under their temporary names for those it creates again.
	online        bool
	goneColls     []string
	cur, des      *schemycro.Schema
	changes       []schemycro.Change
	dropFK, addFK map[string][]string

	// goneViews are the views the plan drops, to create again if des has them; replacedViews
	// those it changes with CREATE OR REPLACE VIEW. goneFns and replacedFns are the same for
	// functions, by signature.
	goneViews, replacedViews map[string]bool
	goneFns, replacedFns     map[string]bool
	// goneTriggers are the triggers the plan drops, by triggerKey, to create again if des has
	// them.
	goneTriggers map[string]bool
	// gonePolicies are the policies the plan drops, by triggerKey, to create again if des has
	// them.
	gonePolicies map[string]bool
	// goneRules are the rules the plan drops, by triggerKey, to create again if des has them.
	goneRules map[string]bool
	// pseudo are the functions withStandIns adds, by signature, those of cur over those of des;
	// standIns the statements that create and drop them, and inPlace those that change them in
	// place (see alterTextSearch).
	pseudo   map[string]*schemycro.Function
	standIns standIns
	inPlace  map[string][]string
	// lateFns are the functions created with the views rather than before the tables' actions,
	// and earlyFns those dropped with the views rather than with the tables (see
	// lateFunctions).
	lateFns, earlyFns map[string]bool

	// pre holds the actions of step 3 by table, alter those of steps 5 and 7, and post the
	// tables whose actions wait for step 7.
	pre, alter map[string][]string
	post       map[string]bool
	// rebuilt holds the tables whose indexes and constraints the plan drops and creates again,
	// as it drops and adds columns that they may use.
	rebuilt map[string]bool
	// added holds, by table, the columns the plan adds or drops and adds again.
	added map[string]map[string]bool
}

// calls reports whether one of the signatures is in set, or stands for an operator, operator
// class or family, or text search object (see withStandIns) that uses one in set.
func (p *planner) calls(signatures []string, set map[string]bool) bool {
	return slices.ContainsFunc(signatures, func(s string) bool {
		return set[s] || p.pseudo[s] != nil && p.calls(p.pseudo[s].DependsOn, set)
	})
}

// made returns the signatures of the functions the plan creates or replaces.
func (p *planner) made() map[string]bool {
	made := map[string]bool{}
	for _, f := range p.des.Functions {
		if sig := f.Signature(); p.cur.Function(sig) == nil || p.goneFns[sig] || p.replacedFns[sig] {
			made[sig] = true
		}
	}
	return made
}

// objects decides which views, materialized views, functions and triggers the plan drops (to
// create them again when des has them) and which it replaces. A view or function that changes in
// a way CREATE OR REPLACE cannot make is dropped, as is a materialized view that changes. So is, as PostgreSQL refuses to change what it depends on, one that
// reads a table that goes, a column that goes or changes its type or collation or is a
// generated column dropped and added again, or a view that goes, or that calls a function that
// goes.
func (p *planner) objects() {
	p.goneViews, p.replacedViews = map[string]bool{}, map[string]bool{}
	p.goneFns, p.replacedFns = map[string]bool{}, map[string]bool{}
	droppedTable := map[string]bool{}
	blocked := map[string]map[string]bool{}
	block := func(table, column string) {
		if blocked[table] == nil {
			blocked[table] = map[string]bool{}
		}
		blocked[table][column] = true
	}
	for _, c := range p.changes {
		switch c.Kind {
		case schemycro.DropTable:
			droppedTable[c.Table] = true
		case schemycro.DropColumn, schemycro.ChangeColumnType, schemycro.ChangeColumnCollation,
			schemycro.DropTypeAttribute, schemycro.ChangeTypeAttribute:
			block(c.Table, c.Object)
		case schemycro.DropView, schemycro.DropMaterializedView, schemycro.ChangeMaterializedView:
			p.goneViews[c.Table] = true
		case schemycro.ChangeView:
			if replaceable(p.cur.View(c.Table), p.des.View(c.Table)) {
				p.replacedViews[c.Table] = true
			} else {
				p.goneViews[c.Table] = true
			}
		case schemycro.DropFunction:
			p.goneFns[c.Table] = true
		case schemycro.ChangeFunction:
			cf, df := p.cur.Function(c.Table), p.des.Function(c.Table)
			if cf.Kind == df.Kind && cf.Returns == df.Returns && cf.Params == df.Params {
				p.replacedFns[c.Table] = true
			} else {
				p.goneFns[c.Table] = true
			}
		}
	}
	for _, ct := range p.cur.Tables {
		if dt := p.des.Table(ct.Name); dt != nil {
			for column := range regenerated(ct, dt) {
				block(ct.Name, column)
			}
		}
	}
	reads := func(uses []schemycro.Use) bool {
		return slices.ContainsFunc(uses, func(u schemycro.Use) bool {
			return droppedTable[u.Relation] || p.goneViews[u.Relation] || u.Column != "" && blocked[u.Relation][u.Column]
		})
	}
	for more := true; more; {
		more = false
		// A generated column that calls a function that goes, or a stored one that calls a
		// function whose body changes, is dropped and added again.
		for _, ct := range p.cur.Tables {
			for _, c := range ct.Columns {
				if c.Generated != "" && !blocked[ct.Name][c.Name] &&
					(p.calls(c.DependsOn, p.goneFns) || c.GeneratedStored && p.calls(c.DependsOn, p.replacedFns)) {
					block(ct.Name, c.Name)
					more = true
				}
			}
		}
		// A column of a domain the plan drops is cast to its base type around it, and one of a
		// composite type the plan drops or changes the type of an attribute of, to text.
		for _, ct := range p.cur.Tables {
			for _, c := range ct.Columns {
				if _, ok := p.cast(c); ok && !blocked[ct.Name][c.Name] {
					block(ct.Name, c.Name)
					more = true
				}
			}
		}
		for _, v := range p.cur.Views {
			if !p.goneViews[v.Name] && (reads(v.Uses) || p.calls(v.DependsOn, p.goneFns)) {
				p.goneViews[v.Name], more = true, true
				delete(p.replacedViews, v.Name)
			}
		}
		// A materialized view stores the rows of its query: it is created again, so that they are
		// computed again, when a function it calls changes its body or a view it reads its query.
		for _, m := range p.cur.MaterializedViews {
			stale := p.calls(m.DependsOn, p.replacedFns) ||
				slices.ContainsFunc(m.Uses, func(u schemycro.Use) bool { return p.replacedViews[u.Relation] })
			if !p.goneViews[m.Name] && (reads(m.Uses) || p.calls(m.DependsOn, p.goneFns) || stale) {
				p.goneViews[m.Name], more = true, true
			}
		}
		for _, f := range p.cur.Functions {
			sig := f.Signature()
			if !p.goneFns[sig] && (reads(f.Uses) || p.calls(f.DependsOn, p.goneFns)) {
				p.goneFns[sig], more = true, true
				delete(p.replacedFns, sig)
			}
		}
	}
	p.decideTriggers(droppedTable, blocked)
	p.decidePolicies(droppedTable, reads)
	p.decideRules(reads)
}

// tables decides the actions on each table that stays: those that remove what calls a function
// the plan drops (step 3), and the others (step 5 or 7).
func (p *planner) tables() {
	p.pre, p.alter = map[string][]string{}, map[string][]string{}
	p.post, p.rebuilt, p.added = map[string]bool{}, map[string]bool{}, map[string]map[string]bool{}
	made := p.made()
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil {
			continue
		}
		// after is ct as step 3 leaves it.
		after := &schemycro.Table{Name: ct.Name}
		var dropCons, dropCols []string
		var dropped bool
		for _, c := range ct.Columns {
			dc := dt.Column(c.Name)
			switch {
			case c.Generated != "" && p.calls(c.DependsOn, p.goneFns):
				if c.GeneratedStored && dc != nil && dc.Generated == "" {
					// The column keeps its values and becomes an ordinary one.
					dropCols = append(dropCols, "ALTER COLUMN "+quoteIdent(c.Name)+" DROP EXPRESSION")
					k := *c
					k.Generated, k.GeneratedStored = "", false
					after.Columns = append(after.Columns, &k)
					continue
				}
				dropCols = append(dropCols, "DROP COLUMN "+quoteIdent(c.Name))
				dropped = true
			case p.castsType(c):
				// The column holds its domain's base type, or text, while the plan drops the
				// domain or changes the type, and gets the type back with the other actions.
				base, _ := p.cast(c)
				k := *c
				if c.Default != "" {
					dropCols = append(dropCols, "ALTER COLUMN "+quoteIdent(c.Name)+" DROP DEFAULT")
					k.Default = ""
				}
				dropCols = append(dropCols, "ALTER COLUMN "+quoteIdent(c.Name)+" TYPE "+base+" USING "+quoteIdent(c.Name)+"::"+base)
				k.Type = base
				after.Columns = append(after.Columns, &k)
			case c.Default != "" && p.calls(c.DependsOn, p.goneFns):
				dropCols = append(dropCols, "ALTER COLUMN "+quoteIdent(c.Name)+" DROP DEFAULT")
				k := *c
				k.Default = ""
				after.Columns = append(after.Columns, &k)
			default:
				after.Columns = append(after.Columns, c)
			}
		}
		for _, k := range ct.Constraints {
			// Dropping a column drops the constraints that use it: all but the foreign keys go
			// first, and come back with the column.
			if k.Kind != schemycro.ForeignKey && (dropped || p.calls(k.DependsOn, p.goneFns)) {
				dropCons = append(dropCons, "DROP CONSTRAINT "+quoteIdent(k.Name))
				continue
			}
			after.Constraints = append(after.Constraints, k)
		}
		p.pre[dt.Name] = slices.Concat(dropCons, dropCols)

		regen := regenerated(after, dt)
		for _, c := range after.Columns {
			if dc := dt.Column(c.Name); dc != nil && c.GeneratedStored && dc.Generated != "" && p.calls(c.DependsOn, p.replacedFns) {
				regen[c.Name] = true
			}
		}
		recheck := map[string]bool{}
		for _, k := range after.Constraints {
			if k.Kind != schemycro.ForeignKey && p.calls(k.DependsOn, p.replacedFns) {
				recheck[k.Name] = true
			}
		}
		p.alter[dt.Name] = alterTable(after, dt, regen, recheck)
		p.added[dt.Name] = map[string]bool{}
		for _, c := range dt.Columns {
			if after.Column(c.Name) == nil || regen[c.Name] {
				p.added[dt.Name][c.Name] = true
			}
		}
		p.rebuilt[dt.Name] = dropped || len(regen) > 0
		// The actions wait for the functions when the table calls one the plan creates or
		// replaces.
		callsMade := slices.ContainsFunc(dt.Columns, func(c *schemycro.Column) bool { return p.calls(c.DependsOn, made) }) ||
			slices.ContainsFunc(dt.Constraints, func(k *schemycro.Constraint) bool { return p.calls(k.DependsOn, made) })
		p.post[dt.Name] = len(p.pre[dt.Name]) > 0 || callsMade
	}
}

// castsType reports whether c, a column of cur, is cast around a change of its type (see cast).
func (p *planner) castsType(c *schemycro.Column) bool {
	_, ok := p.cast(c)
	return ok
}

// cast returns the type that c, a column of cur, holds while the plan drops a range type, an enum
// type, a base type or a composite type it holds, itself or through other types and domains, or
// changes the type of an attribute of such a composite type (text); or else drops its domain (the
// domain's base type); and true; or false.
func (p *planner) cast(c *schemycro.Column) (string, bool) {
	retyped := map[string]bool{}
	for _, t := range p.cur.Types {
		if p.retyped(t) {
			retyped[t.Signature()] = true
		}
	}
	for _, r := range p.cur.Ranges {
		if p.goneFns[r.Signature()] {
			retyped[r.Signature()] = true
		}
	}
	for _, e := range p.cur.Enums {
		if p.goneFns[e.Signature()] {
			retyped[e.Signature()] = true
		}
	}
	for _, b := range p.cur.BaseTypes {
		if p.goneFns[b.Signature()] {
			retyped[b.Signature()] = true
		}
	}
	if p.calls(c.DependsOn, retyped) {
		return "text", true
	}
	if d, base := domainOf(p.cur, c.Type); d != nil && p.goneFns[d.Signature()] {
		return base, true
	}
	return "", false
}

// drops returns the statements that drop the tables (by name) and the functions that go, each
// before what it depends on.
func (p *planner) drops(tables []string) []string {
	type node struct {
		table string
		fn    *schemycro.Function
	}
	var nodes []node
	for _, t := range tables {
		nodes = append(nodes, node{table: t})
	}
	for _, f := range p.cur.Functions {
		if sig := f.Signature(); p.goneFns[sig] && !p.earlyFns[sig] {
			nodes = append(nodes, node{fn: f})
		}
	}
	// dependent reports whether a depends on b.
	dependent := func(a, b node) bool {
		switch {
		case a.table != "" && b.fn != nil:
			return tableCalls(p.cur.Table(a.table), b.fn.Signature(), true)
		case a.fn != nil && b.table != "":
			return slices.ContainsFunc(a.fn.Uses, func(u schemycro.Use) bool { return u.Relation == b.table })
		case a.fn != nil && b.fn != nil:
			return slices.Contains(a.fn.DependsOn, b.fn.Signature())
		}
		return false
	}
	var out []string
	done := make([]bool, len(nodes))
	var visit func(i int)
	visit = func(i int) {
		if done[i] {
			return
		}
		done[i] = true
		for j := range nodes {
			if j != i && dependent(nodes[j], nodes[i]) {
				visit(j)
			}
		}
		if n := nodes[i]; n.table != "" {
			out = append(out, "DROP TABLE "+quoteIdent(n.table))
		} else {
			out = append(out, p.dropRoutine(n.fn))
		}
	}
	for i := range nodes {
		visit(i)
	}
	return out
}

// creates returns the statements that create the new tables and create or replace the
// functions, each after the tables and functions of the plan it needs. A function created again
// gets back its owner, privileges and comment.
func (p *planner) creates() []string {
	type node struct {
		table *schemycro.Table
		fn    *schemycro.Function
	}
	var nodes []node
	for _, c := range p.changes {
		if c.Kind == schemycro.AddTable {
			nodes = append(nodes, node{table: p.des.Table(c.Table)})
		}
	}
	made := p.made()
	for _, f := range p.des.Functions {
		if sig := f.Signature(); made[sig] && !p.lateFns[sig] {
			nodes = append(nodes, node{fn: f})
		}
	}
	// needs reports whether a needs b to exist.
	needs := func(a, b node) bool {
		switch {
		case a.table != nil && b.table != nil:
			return a.table.PartitionOf == b.table.Name
		case a.table != nil && b.fn != nil:
			return tableCalls(a.table, b.fn.Signature(), false)
		case a.fn != nil && b.table != nil:
			return slices.ContainsFunc(a.fn.Uses, func(u schemycro.Use) bool { return u.Relation == b.table.Name })
		case a.fn != nil && b.fn != nil:
			return slices.Contains(a.fn.DependsOn, b.fn.Signature())
		}
		return false
	}
	var out []string
	done := make([]bool, len(nodes))
	var visit func(i int)
	visit = func(i int) {
		if done[i] {
			return
		}
		done[i] = true
		for j := range nodes {
			if j != i && needs(nodes[i], nodes[j]) {
				visit(j)
			}
		}
		if n := nodes[i]; n.table != nil {
			out = append(out, createTable(n.table))
		} else {
			out = append(out, p.define(n.fn)...)
		}
	}
	for i := range nodes {
		visit(i)
	}
	return out
}

// tableCalls reports whether a column or a constraint of t, or an index when indexes is true,
// calls the function signature.
func tableCalls(t *schemycro.Table, signature string, indexes bool) bool {
	has := func(fs []string) bool { return slices.Contains(fs, signature) }
	return slices.ContainsFunc(t.Columns, func(c *schemycro.Column) bool { return has(c.DependsOn) }) ||
		slices.ContainsFunc(t.Constraints, func(k *schemycro.Constraint) bool { return has(k.DependsOn) }) ||
		indexes && slices.ContainsFunc(t.Indexes, func(i *schemycro.Index) bool { return has(i.DependsOn) })
}

// foreignKeys decides which foreign keys are dropped before the other statements and which are
// added after them.
func (p *planner) foreignKeys() {
	p.dropFK, p.addFK = map[string][]string{}, map[string][]string{}
	// The tables whose keys, or the columns under them, change: the foreign keys that reference
	// them are dropped and added again.
	keyed := map[string]bool{}
	dropped := map[string]bool{}
	for _, c := range p.changes {
		switch c.Kind {
		case schemycro.DropTable:
			dropped[c.Table] = true
		case schemycro.DropPrimaryKey, schemycro.ChangePrimaryKey, schemycro.DropUnique, schemycro.ChangeUnique,
			schemycro.DropIndex, schemycro.ChangeIndex, schemycro.ChangeUniqueIndex,
			schemycro.ChangeColumnType, schemycro.ChangeColumnCollation, schemycro.DropColumn:
			keyed[c.Table] = true
		}
	}
	for _, ct := range p.cur.Tables {
		if p.rebuilt[ct.Name] {
			keyed[ct.Name] = true
		}
	}
	readded := map[string]bool{}
	for _, ct := range p.cur.Tables {
		dt := p.des.Table(ct.Name)
		if dt == nil {
			// A table that goes keeps its foreign keys until it goes, except those that
			// reference another table that goes: the tables may reference each other.
			for _, k := range ct.Constraints {
				if k.Kind == schemycro.ForeignKey && k.References != ct.Name && dropped[k.References] {
					p.dropFK[ct.Name] = append(p.dropFK[ct.Name], "DROP CONSTRAINT "+quoteIdent(k.Name))
				}
			}
			continue
		}
		regen := p.rebuilt[ct.Name]
		for _, k := range ct.Constraints {
			if k.Kind != schemycro.ForeignKey {
				continue
			}
			dk := dt.Constraint(k.Key())
			same := dk != nil && dk.Kind == k.Kind && dk.Def == k.Def && dk.References == k.References
			if same && !regen && !keyed[k.References] && !dropped[k.References] {
				continue
			}
			p.dropFK[ct.Name] = append(p.dropFK[ct.Name], "DROP CONSTRAINT "+quoteIdent(k.Name))
			if same {
				p.addFK[ct.Name] = append(p.addFK[ct.Name], addConstraint(dk))
				readded[ct.Name+"."+k.Name] = true
			}
		}
	}
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		for _, k := range dt.Constraints {
			if k.Kind != schemycro.ForeignKey || readded[dt.Name+"."+k.Name] {
				continue
			}
			if ct != nil {
				if ck := ct.Constraint(k.Key()); ck != nil && ck.Kind == k.Kind && ck.Def == k.Def && ck.References == k.References {
					continue
				}
			}
			p.addFK[dt.Name] = append(p.addFK[dt.Name], addConstraint(k))
		}
	}
}

// alterAll makes one ALTER TABLE per table of actions, in the order of the tables of s.
func (p *planner) alterAll(s *schemycro.Schema, actions map[string][]string) []string {
	var out []string
	for _, t := range s.Tables {
		if a := actions[t.Name]; len(a) > 0 {
			out = append(out, alterStmt(t.Name, a))
		}
	}
	return out
}

func alterStmt(table string, actions []string) string {
	return "ALTER TABLE " + quoteIdent(table) + "\n  " + strings.Join(actions, ",\n  ")
}

func addConstraint(k *schemycro.Constraint) string {
	return "ADD CONSTRAINT " + quoteIdent(k.Name) + " " + k.Def
}

// alterTable returns the actions that bring the table ct to dt, other than those on foreign
// keys and indexes. regen holds the columns to drop and add again (see regenerated); when it is
// not empty, all the constraints are dropped and added again, as are those named in recheck.
func alterTable(ct, dt *schemycro.Table, regen, recheck map[string]bool) []string {
	var drop, cols, add, addCons []string
	again := func(k *schemycro.Constraint) bool { return len(regen) > 0 || recheck[k.Name] }
	for _, k := range ct.Constraints {
		if k.Kind == schemycro.ForeignKey {
			continue
		}
		if dk := dt.Constraint(k.Key()); dk == nil || dk.Kind != k.Kind || dk.Def != k.Def || again(k) {
			drop = append(drop, "DROP CONSTRAINT "+quoteIdent(k.Name))
		}
	}
	for _, c := range ct.Columns {
		if dt.Column(c.Name) == nil {
			drop = append(drop, "DROP COLUMN "+quoteIdent(c.Name))
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			add = append(add, "ADD COLUMN "+columnDef(dc))
			continue
		}
		col := "ALTER COLUMN " + quoteIdent(dc.Name) + " "
		if regen[dc.Name] {
			drop = append(drop, "DROP COLUMN "+quoteIdent(dc.Name))
			add = append(add, "ADD COLUMN "+columnDef(dc))
			continue
		}
		if cc.Generated != dc.Generated || cc.GeneratedStored != dc.GeneratedStored {
			switch {
			case cc.Generated != "" && dc.Generated != "" && cc.GeneratedStored == dc.GeneratedStored:
				cols = append(cols, col+"SET EXPRESSION AS ("+dc.Generated+")")
			default:
				// The column keeps its values and becomes an ordinary one.
				cols = append(cols, col+"DROP EXPRESSION")
				cols = append(cols, columnAttrs(cc, dc)...)
			}
			continue
		}
		cols = append(cols, columnAttrs(cc, dc)...)
	}
	for _, k := range dt.Constraints {
		if k.Kind == schemycro.ForeignKey {
			continue
		}
		if ck := ct.Constraint(k.Key()); ck == nil || ck.Kind != k.Kind || ck.Def != k.Def || again(ck) {
			addCons = append(addCons, addConstraint(k))
		}
	}
	return slices.Concat(drop, cols, add, addCons)
}

// columnAttrs returns the actions that change the identity, type, collation, nullability, and
// default of the column cc into dc. An identity goes first and comes last, after the default it
// replaces and the NOT NULL it needs (see identities for where its sequence starts).
func columnAttrs(cc, dc *schemycro.Column) []string {
	var cols []string
	col := "ALTER COLUMN " + quoteIdent(dc.Name) + " "
	if cc.Identity != "" && dc.Identity == "" {
		cols = append(cols, col+"DROP IDENTITY")
	}
	defaultDone := false
	if cc.Type != dc.Type || cc.Collation != dc.Collation {
		// A collation clause only where it is needed: when the type changes, the column
		// takes the default collation of the new type, and a type without collations
		// refuses the clause.
		coll := ""
		switch {
		case dc.Collation != "":
			coll = " COLLATE " + quoteIdent(dc.Collation)
		case cc.Type == dc.Type:
			coll = ` COLLATE "default"`
		}
		// The default is dropped around the change, as it may not cast to the new type.
		if cc.Default != "" {
			cols = append(cols, col+"DROP DEFAULT")
		}
		cols = append(cols, col+"TYPE "+dc.Type+coll+" USING "+quoteIdent(dc.Name)+"::"+dc.Type)
		if dc.Default != "" {
			cols = append(cols, col+"SET DEFAULT "+dc.Default)
		}
		defaultDone = true
	}
	switch {
	case !cc.NotNull && dc.NotNull:
		cols = append(cols, col+"SET NOT NULL")
	case cc.NotNull && !dc.NotNull:
		cols = append(cols, col+"DROP NOT NULL")
	}
	if !defaultDone && cc.Default != dc.Default {
		if dc.Default != "" {
			cols = append(cols, col+"SET DEFAULT "+dc.Default)
		} else {
			cols = append(cols, col+"DROP DEFAULT")
		}
	}
	switch {
	case cc.Identity == "" && dc.Identity != "":
		cols = append(cols, col+"ADD GENERATED "+dc.Identity+" AS IDENTITY ("+dc.IdentityOptions+")")
	case cc.Identity != "" && dc.Identity != "" && (cc.Identity != dc.Identity || cc.IdentityOptions != dc.IdentityOptions):
		set := col + "SET GENERATED " + dc.Identity
		for _, o := range sequenceOption.FindAllString(dc.IdentityOptions, -1) {
			set += " SET " + o
		}
		cols = append(cols, set)
	}
	return cols
}

// regenerated returns the columns of the table that the plan drops and adds again: those whose
// generation changes in a way SET EXPRESSION and DROP EXPRESSION cannot make, and the generated
// columns that read a column whose type or collation changes, as PostgreSQL refuses that change
// while they exist. Dropping a column drops the indexes and constraints that use it, so when the
// set is not empty the plan drops and recreates all those of the table.
func regenerated(ct, dt *schemycro.Table) map[string]bool {
	out := map[string]bool{}
	retyped := map[string]bool{}
	for _, dc := range dt.Columns {
		if cc := ct.Column(dc.Name); cc != nil && (cc.Type != dc.Type || cc.Collation != dc.Collation) {
			retyped[dc.Name] = true
		}
	}
	for _, dc := range dt.Columns {
		cc := ct.Column(dc.Name)
		if cc == nil {
			continue
		}
		if cc.Generated != "" && dc.Generated != "" && slices.ContainsFunc(cc.Uses, func(u string) bool { return retyped[u] }) {
			out[dc.Name] = true
			continue
		}
		if cc.Generated == dc.Generated && cc.GeneratedStored == dc.GeneratedStored {
			continue
		}
		setExpr := cc.Generated != "" && dc.Generated != "" && cc.GeneratedStored == dc.GeneratedStored
		dropExpr := cc.Generated != "" && cc.GeneratedStored && dc.Generated == ""
		if !setExpr && !dropExpr {
			out[dc.Name] = true
		}
	}
	return out
}

// createTable returns the CREATE TABLE statement of t, with its columns, unless it is a
// partition, and its constraints other than foreign keys; a partition with its partitioned
// table and its bound, a partitioned table with its partition key.
func createTable(t *schemycro.Table) string {
	var defs []string
	if t.PartitionOf == "" {
		for _, c := range t.Columns {
			defs = append(defs, columnDef(c))
		}
	}
	for _, k := range t.Constraints {
		if k.Kind != schemycro.ForeignKey {
			defs = append(defs, "CONSTRAINT "+quoteIdent(k.Name)+" "+k.Def)
		}
	}
	s := "CREATE TABLE " + quoteIdent(t.Name)
	if t.PartitionOf != "" {
		s += " PARTITION OF " + quoteIdent(t.PartitionOf)
	}
	if len(defs) > 0 || t.PartitionOf == "" {
		s += " (\n  " + strings.Join(defs, ",\n  ") + "\n)"
	}
	if t.PartitionOf != "" {
		s += " " + t.PartitionBound
	}
	if t.PartitionBy != "" {
		s += " PARTITION BY " + t.PartitionBy
	}
	return s
}

func columnDef(c *schemycro.Column) string {
	var b strings.Builder
	b.WriteString(quoteIdent(c.Name) + " " + c.Type)
	if c.Collation != "" {
		b.WriteString(" COLLATE " + quoteIdent(c.Collation))
	}
	switch {
	case c.Generated != "" && c.GeneratedStored:
		b.WriteString(" GENERATED ALWAYS AS (" + c.Generated + ") STORED")
	case c.Generated != "":
		b.WriteString(" GENERATED ALWAYS AS (" + c.Generated + ") VIRTUAL")
	case c.Default != "":
		b.WriteString(" DEFAULT " + c.Default)
	case c.Identity != "":
		b.WriteString(" GENERATED " + c.Identity + " AS IDENTITY (" + c.IdentityOptions + ")")
	}
	if c.NotNull {
		b.WriteString(" NOT NULL")
	}
	return b.String()
}

// dropRoutine returns the statement that drops the function or procedure f, or the object f
// stands for (see withStandIns).
func (p *planner) dropRoutine(f *schemycro.Function) string {
	if stmt, ok := p.standIns.drop[f.Signature()]; ok {
		return stmt
	}
	return "DROP ROUTINE " + quoteIdent(f.Name) + "(" + f.Args + ")"
}

// define returns the statements that create or replace the function f of des, and give it back
// its owner if the plan drops it; or those that create the object f stands for (see
// withStandIns), or change it in place.
func (p *planner) define(f *schemycro.Function) []string {
	sig := f.Signature()
	if create, ok := p.standIns.create[sig]; ok {
		if p.replacedFns[sig] {
			return p.inPlace[sig]
		}
		return create
	}
	out := []string{f.Def}
	if cf := p.cur.Function(sig); p.goneFns[sig] && cf.Owner != "" {
		out = append(out, "ALTER ROUTINE "+quoteIdent(cf.Name)+"("+cf.Args+") OWNER TO "+cf.Owner)
	}
	return out
}

// options returns the statements that bring the options of each table of des, and of its
// columns, and its replica identity, to des, given the statements before them. A new table, a
// column that is added, and a column whose type changes (which resets its storage and
// compression) start from the defaults. The replica identity is set again when the index it
// uses is dropped by stmts, as PostgreSQL then forgets it. It also brings the settings of the
// columns of the materialized views that the plan keeps to des.
func (p *planner) options(stmts []string) []string {
	var out []string
	for _, dt := range p.des.Tables {
		ct := p.cur.Table(dt.Name)
		if ct == nil {
			ct = &schemycro.Table{Name: dt.Name}
		}
		var actions []string
		if ct.Unlogged != dt.Unlogged {
			if dt.Unlogged {
				actions = append(actions, "SET UNLOGGED")
			} else {
				actions = append(actions, "SET LOGGED")
			}
		}
		actions = append(actions, parameters("", ct.Parameters, dt.Parameters)...)
		if ct.RowSecurity != dt.RowSecurity {
			actions = append(actions, map[bool]string{true: "ENABLE", false: "DISABLE"}[dt.RowSecurity]+" ROW LEVEL SECURITY")
		}
		if ct.ForceRowSecurity != dt.ForceRowSecurity {
			actions = append(actions, map[bool]string{true: "FORCE", false: "NO FORCE"}[dt.ForceRowSecurity]+" ROW LEVEL SECURITY")
		}
		for _, dc := range dt.Columns {
			base := &schemycro.Column{}
			if cc := ct.Column(dc.Name); cc != nil && !p.added[dt.Name][dc.Name] {
				base = cc
				if cc.Type != dc.Type {
					k := *cc
					k.Storage, k.Compression = "", ""
					base = &k
				}
			}
			actions = append(actions, columnSettings(base, dc)...)
		}
		identity := dt.ReplicaIdentity != ct.ReplicaIdentity
		if index, ok := strings.CutPrefix(dt.ReplicaIdentity, "index "); ok && !identity {
			alter := "ALTER TABLE " + quoteIdent(dt.Name)
			identity = slices.ContainsFunc(stmts, func(s string) bool {
				return s == "DROP INDEX "+quoteIdent(index) ||
					strings.HasPrefix(s, alter) && strings.Contains(s, "DROP CONSTRAINT "+quoteIdent(index)+",") ||
					strings.HasPrefix(s, alter) && strings.HasSuffix(s, "DROP CONSTRAINT "+quoteIdent(index))
			})
		}
		if identity {
			switch index, ok := strings.CutPrefix(dt.ReplicaIdentity, "index "); {
			case ok:
				actions = append(actions, "REPLICA IDENTITY USING INDEX "+quoteIdent(index))
			case dt.ReplicaIdentity == "":
				actions = append(actions, "REPLICA IDENTITY DEFAULT")
			default:
				actions = append(actions, "REPLICA IDENTITY "+strings.ToUpper(dt.ReplicaIdentity))
			}
		}
		if len(actions) > 0 {
			out = append(out, alterStmt(dt.Name, actions))
		}
	}
	for _, m := range p.des.MaterializedViews {
		// One the plan creates gets its settings with it (see createObject).
		if cm := p.cur.MaterializedView(m.Name); cm != nil && !p.goneViews[m.Name] {
			out = append(out, materializedSettings(cm, m)...)
		}
	}
	return out
}

// columnSettings returns the ALTER COLUMN actions that bring the storage, compression,
// statistics target and options of the column base to those of dc, a column of a table or a
// materialized view.
func columnSettings(base, dc *schemycro.Column) []string {
	var out []string
	column := "ALTER COLUMN " + quoteIdent(dc.Name) + " "
	for _, o := range [][3]string{
		{"STORAGE", base.Storage, dc.Storage},
		{"COMPRESSION", base.Compression, dc.Compression},
		{"STATISTICS", base.Statistics, dc.Statistics},
	} {
		if o[1] != o[2] {
			out = append(out, column+"SET "+o[0]+" "+cmp.Or(strings.ToUpper(o[2]), "DEFAULT"))
		}
	}
	return append(out, parameters(column, base.Parameters, dc.Parameters)...)
}

// materializedSettings returns the ALTER MATERIALIZED VIEW statement that brings the settings of
// the columns of m, a materialized view of des, from those of cur to its own, or from the
// defaults when cur is nil; or nothing.
func materializedSettings(cur, m *schemycro.MaterializedView) []string {
	from := &schemycro.Table{}
	if cur != nil {
		from.Columns = cur.Columns
	}
	var actions []string
	for _, dc := range m.Columns {
		base := from.Column(dc.Name)
		if base == nil {
			base = &schemycro.Column{}
		}
		actions = append(actions, columnSettings(base, dc)...)
	}
	if len(actions) == 0 {
		return nil
	}
	return []string{"ALTER MATERIALIZED VIEW " + quoteIdent(m.Name) + "\n  " + strings.Join(actions, ",\n  ")}
}

// parameters returns the actions, each prefixed with prefix, that bring the storage parameters
// from to to: one SET of those that change or come, one RESET of those that go.
func parameters(prefix string, from, to []string) []string {
	var set, reset []string
	for _, p := range to {
		if !slices.Contains(from, p) {
			set = append(set, p)
		}
	}
	for _, p := range from {
		name, _, _ := strings.Cut(p, "=")
		if !slices.ContainsFunc(to, func(q string) bool { return strings.HasPrefix(q, name+"=") }) {
			reset = append(reset, name)
		}
	}
	var out []string
	if len(set) > 0 {
		out = append(out, prefix+"SET ("+strings.Join(set, ", ")+")")
	}
	if len(reset) > 0 {
		out = append(out, prefix+"RESET ("+strings.Join(reset, ", ")+")")
	}
	return out
}

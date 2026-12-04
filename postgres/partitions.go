// SPDX-License-Identifier: MIT

package postgres

import (
	"encoding/json"
	"slices"

	"github.com/mycroblog/schemycro"
)

// oldTable is the name a table that the plan creates again takes until the plan drops it.
func oldTable(table string) string { return "schemycro_old_" + table }

// renameRecreated returns a copy of cur in which the tables that changes drop and add again (a
// change of partitioning, see schemycro.Diff) have their temporary names (see oldTable),
// wherever cur names them, with the statements that rename them. The plan made from the copy
// drops them under those names, and what reads or references them with them, and creates the
// tables of des.
func renameRecreated(cur *schemycro.Schema, changes []schemycro.Change) (*schemycro.Schema, []string, error) {
	dropped, again := map[string]bool{}, map[string]bool{}
	for _, c := range changes {
		if c.Kind == schemycro.DropTable {
			dropped[c.Table] = true
		}
	}
	for _, c := range changes {
		if c.Kind == schemycro.AddTable && dropped[c.Table] {
			again[c.Table] = true
		}
	}
	var stmts []string
	for _, t := range cur.Tables {
		if again[t.Name] {
			stmts = append(stmts, "ALTER TABLE "+quoteIdent(t.Name)+" RENAME TO "+quoteIdent(oldTable(t.Name)))
		}
	}
	if len(stmts) == 0 {
		return cur, nil, nil
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return nil, nil, err
	}
	out := &schemycro.Schema{}
	if err := json.Unmarshal(b, out); err != nil {
		return nil, nil, err
	}
	rename := func(name *string) {
		if again[*name] {
			*name = oldTable(*name)
		}
	}
	for _, t := range out.Tables {
		rename(&t.Name)
		rename(&t.PartitionOf)
		for _, k := range t.Constraints {
			rename(&k.References)
		}
	}
	uses := func(us []schemycro.Use) {
		for i := range us {
			rename(&us[i].Relation)
		}
	}
	for _, v := range out.Views {
		uses(v.Uses)
	}
	for _, m := range out.MaterializedViews {
		uses(m.Uses)
	}
	for _, f := range out.Functions {
		uses(f.Uses)
	}
	return out, stmts, nil
}

// partitionViews returns copies of cur and des in which each partition shows the plan only
// what it manages (see schemycro.Diff): a partition that keeps its partitioned table and bound
// has no columns, which follow its partitioned table's, nor the constraints and indexes it has
// from its partitioned table; a table that becomes a partition, or is detached to be attached
// again, has of those only its checks and those that it has the same; a new partition has none
// of them. A partition that is detached or dropped keeps them all, as detaching it makes them
// its own.
func partitionViews(cur, des *schemycro.Schema) (*schemycro.Schema, *schemycro.Schema) {
	c, d := *cur, *des
	c.Tables, d.Tables = slices.Clone(cur.Tables), slices.Clone(des.Tables)
	for i, dt := range d.Tables {
		if dt.PartitionOf == "" {
			continue
		}
		ct := cur.Table(dt.Name)
		switch {
		case ct == nil:
			d.Tables[i] = local(dt, nil)
		case ct.PartitionOf == dt.PartitionOf && ct.PartitionBound == dt.PartitionBound:
			d.Tables[i] = local(dt, nil)
			d.Tables[i].Columns = nil
			j := slices.Index(c.Tables, ct)
			c.Tables[j] = local(ct, nil)
			c.Tables[j].Columns = nil
		default:
			d.Tables[i] = local(dt, ct)
		}
	}
	return &c, &d
}

// local returns a copy of the partition t without the constraints and indexes it has from its
// partitioned table, other than its checks and those that keep has the same when keep, the
// table it is before it becomes a partition, is not nil.
func local(t, keep *schemycro.Table) *schemycro.Table {
	out := *t
	out.Constraints, out.Indexes = nil, nil
	for _, k := range t.Constraints {
		if !k.Inherited {
			out.Constraints = append(out.Constraints, k)
		} else if keep != nil {
			// ATTACH PARTITION needs the checks of the partitioned table on the table.
			if c := keep.Constraint(k.Key()); k.Kind == schemycro.Check || c != nil && c.Kind == k.Kind && c.Def == k.Def {
				out.Constraints = append(out.Constraints, k)
			}
		}
	}
	for _, i := range t.Indexes {
		if !i.Inherited {
			out.Indexes = append(out.Indexes, i)
		} else if keep != nil {
			if c := keep.Index(i.Name); c != nil && c.Def == i.Def {
				out.Indexes = append(out.Indexes, i)
			}
		}
	}
	return &out
}

// partitions returns the statements that detach the partitions that changes detach, and those
// that they drop while their partitioned table stays, which PostgreSQL refuses to drop when a
// foreign key references the partitioned table; they run first. It returns too the statements
// that attach the partitions that changes attach, which run once the tables and their indexes
// are in place.
func partitions(cur, des *schemycro.Schema, changes []schemycro.Change) (detach, attach []string) {
	dropped := map[string]bool{}
	for _, c := range changes {
		if c.Kind == schemycro.DropTable {
			dropped[c.Table] = true
		}
	}
	for _, c := range changes {
		switch c.Kind {
		case schemycro.DropTable:
			if parent := cur.Table(c.Table).PartitionOf; parent != "" && !dropped[parent] {
				detach = append(detach, "ALTER TABLE "+quoteIdent(parent)+" DETACH PARTITION "+quoteIdent(c.Table))
			}
		case schemycro.DetachPartition:
			ct := cur.Table(c.Table)
			detach = append(detach, "ALTER TABLE "+quoteIdent(ct.PartitionOf)+" DETACH PARTITION "+quoteIdent(c.Table))
		case schemycro.AttachPartition:
			dt := des.Table(c.Table)
			attach = append(attach, "ALTER TABLE "+quoteIdent(dt.PartitionOf)+" ATTACH PARTITION "+quoteIdent(c.Table)+" "+dt.PartitionBound)
		}
	}
	return detach, attach
}

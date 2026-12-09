// SPDX-License-Identifier: MIT

package schemycro_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mycroblog/schemycro"
)

func TestDestructive(t *testing.T) {
	destructive := []schemycro.ChangeKind{
		schemycro.DropTable, schemycro.DropColumn, schemycro.DropTypeAttribute,
		schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
	}
	for _, k := range []schemycro.ChangeKind{
		schemycro.AddTable, schemycro.DropTable, schemycro.ChangeTableOptions,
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
		schemycro.AddSequence, schemycro.DropSequence, schemycro.ChangeSequence,
		schemycro.AddIdentity, schemycro.DropIdentity, schemycro.ChangeIdentity,
		schemycro.ChangeComment, schemycro.ChangePrivileges,
		schemycro.AddTrigger, schemycro.DropTrigger, schemycro.ChangeTrigger, schemycro.ChangeTriggerEnabled,
		schemycro.AddFunction, schemycro.DropFunction, schemycro.ChangeFunction,
		schemycro.AttachPartition, schemycro.DetachPartition,
		schemycro.AddVirtualTable, schemycro.DropVirtualTable, schemycro.ChangeVirtualTable,
	} {
		want := slices.Contains(destructive, k)
		if got := (schemycro.Change{Kind: k, Table: "t"}).Destructive(); got != want {
			t.Errorf("%s: Destructive() = %v, want %v", k, got, want)
		}
	}
}

func TestUnsupportedError(t *testing.T) {
	err := fmt.Errorf("inspect: %w", &schemycro.UnsupportedError{Kind: "foreign table", Name: "v"})
	var u *schemycro.UnsupportedError
	if !errors.As(err, &u) || u.Name != "v" || u.Kind != "foreign table" {
		t.Fatalf("errors.As(%v) = %v", err, u)
	}
	if got, want := u.Error(), "schemycro: foreign table v is not supported"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

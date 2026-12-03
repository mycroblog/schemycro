// SPDX-License-Identifier: MIT

package postgres

import "testing"

// TestPrivilegeSplitsEntries checks that an entry of a list of privileges splits into its
// grantee, quoted or not, its privilege, and its grant option.
func TestPrivilegeSplitsEntries(t *testing.T) {
	for _, tc := range []struct {
		entry, grantee, privilege string
		option                    bool
	}{
		{"PUBLIC SELECT", "PUBLIC", "SELECT", false},
		{"reader INSERT WITH GRANT OPTION", "reader", "INSERT", true},
		{`"a b" UPDATE`, `"a b"`, "UPDATE", false},
		{`"a "" b" USAGE WITH GRANT OPTION`, `"a "" b"`, "USAGE", true},
		{`"""" EXECUTE`, `""""`, "EXECUTE", false},
	} {
		grantee, privilege, option := privilege(tc.entry)
		if grantee != tc.grantee || privilege != tc.privilege || option != tc.option {
			t.Errorf("privilege(%q) = %q, %q, %v; want %q, %q, %v", tc.entry, grantee, privilege, option,
				tc.grantee, tc.privilege, tc.option)
		}
	}
}

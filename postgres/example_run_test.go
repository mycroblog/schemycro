// SPDX-License-Identifier: MIT

package postgres_test

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/mycroblog/schemycro/postgres"
)

// TestExample runs the migrate of Example from several goroutines at once on an empty schema,
// then once more: each must succeed, and the schema must end equal to appSchema.
func TestExample(t *testing.T) {
	c := conn(t)
	ctx := t.Context()
	drop := func() {
		if _, err := c.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS app CASCADE"); err != nil {
			t.Fatal(err)
		}
	}
	drop()
	t.Cleanup(drop)
	// The schema exists, so that what runs at once is the plans of migrate.
	if _, err := c.ExecContext(ctx, "CREATE SCHEMA app"); err != nil {
		t.Fatal(err)
	}
	url := os.Getenv("SCHEMYCRO_PG_URL")

	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i := range errs {
		wg.Go(func() { errs[i] = migrate(ctx, url) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("migrate %d: %v", i, err)
		}
	}
	if err := migrate(ctx, url); err != nil {
		t.Fatalf("migrate again: %v", err)
	}

	d := postgres.New("app")
	desired, err := d.Desired(ctx, c, appSchema)
	if err != nil {
		t.Fatal(err)
	}
	current, err := d.Inspect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if left := d.Diff(current, desired); len(left) > 0 {
		t.Errorf("app differs from appSchema: %v", left)
	}
}

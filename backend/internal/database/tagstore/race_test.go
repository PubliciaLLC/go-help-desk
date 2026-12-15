package tagstore_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/tagstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// S-9: eight callers resolve one new name at once, and all of them get the same
// tag. This COMMITS, in a database of its own, because the loser of the race
// waits on the winner's uncommitted row, which one rolled-back transaction
// cannot show.
//
// A smoke test: the interleaving is likely but not forced. The deterministic
// test of the losing step is TestCreate_ExistingNameReturnsTheRow.
func TestResolve_ConcurrentNewNameBothGetTheSameTag(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	svc := tag.NewService(tagstore.New(db.Queries))
	ctx := context.Background()

	const callers = 8
	for round := 0; round < 20; round++ {
		name := fmt.Sprintf("race-%d", round)
		start := make(chan struct{})
		ids := make([]uuid.UUID, callers)
		errs := make([]error, callers)
		var wg sync.WaitGroup
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				got, err := svc.Resolve(ctx, name)
				ids[i], errs[i] = got.ID, err
			}()
		}
		close(start)
		wg.Wait()

		for i := 0; i < callers; i++ {
			require.NoError(t, errs[i], "round %d caller %d", round, i)
			require.Equal(t, ids[0], ids[i], "round %d caller %d", round, i)
		}
	}
}

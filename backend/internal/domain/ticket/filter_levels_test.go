package ticket

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The filter on an item (or a type) is refused to a caller who cannot see that
// level, as every other unavailable filter is.
func TestAllowedForViewer_Levels(t *testing.T) {
	item := mustParse(t, "item_id=2b2fd5de-6b77-4a43-a0f1-0b9f0d2a4f10")
	typ := mustParse(t, "type_id=2b2fd5de-6b77-4a43-a0f1-0b9f0d2a4f10")
	plain := mustParse(t, "category_id=2b2fd5de-6b77-4a43-a0f1-0b9f0d2a4f10")
	noItems := catalogue.Levels{Types: true}

	asReq := func(role user.Role, lv catalogue.Levels) viewer.Viewer {
		v := viewerFor(role, true)
		v.Levels = lv
		return v
	}
	for _, role := range []user.Role{user.RoleUser, user.Role("")} {
		err := item.AllowedForViewer(asReq(role, noItems))
		var fe *FilterError
		require.ErrorAs(t, err, &fe)
		require.Equal(t, FilterForbidden, fe.Kind)
		require.Contains(t, fe.Msg, "item_id")
		require.NoError(t, item.AllowedForViewer(asReq(role, catalogue.Levels{Types: true, Items: true})), "allowed once Items is visible")
		require.NoError(t, typ.AllowedForViewer(asReq(role, noItems)), "the type filter stays while Types is visible")
		require.ErrorAs(t, typ.AllowedForViewer(asReq(role, catalogue.Levels{})), &fe)
		require.Contains(t, fe.Msg, "type_id")
		require.NoError(t, plain.AllowedForViewer(asReq(role, noItems)))
	}
	for _, role := range []user.Role{user.RoleStaff, user.RoleAdmin} {
		require.NoError(t, item.AllowedForViewer(asReq(role, catalogue.Levels{})), "staff are never narrowed")
	}
	// It still runs every other check.
	require.Error(t, mustParse(t, "reporter_id=2b2fd5de-6b77-4a43-a0f1-0b9f0d2a4f10").AllowedForViewer(asReq(user.RoleUser, catalogue.Levels{Types: true, Items: true})))
}

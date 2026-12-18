package group_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// Archiving and restoring a group writes one entry, only on a change of active,
// with the group's name on both sides (a rename in the same update shows).
func TestGroupActiveChangeEntry(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	active := group.Group{ID: id, Name: "Desk", Active: true}
	archived := group.Group{ID: id, Name: "Desk", Active: false}

	e := group.ActiveChangeEntry(&actor, active, archived)
	require.NotNil(t, e)
	require.Equal(t, "group_archived", e.Action)
	require.Equal(t, "group", e.EntityType)
	require.Equal(t, id, e.EntityID)
	require.Equal(t, &actor, e.ActorID)
	require.Equal(t, map[string]any{"group_name": "Desk", "active": true}, e.Before)
	require.Equal(t, map[string]any{"group_name": "Desk", "active": false}, e.After)

	e = group.ActiveChangeEntry(nil, archived, active)
	require.NotNil(t, e)
	require.Equal(t, "group_restored", e.Action)

	renamed := group.Group{ID: id, Name: "Service Desk", Active: false}
	e = group.ActiveChangeEntry(nil, archived, renamed)
	require.Nil(t, e, "archiving an archived group writes nothing")
	e = group.ActiveChangeEntry(nil, active, group.Group{ID: id, Name: "Renamed", Active: true})
	require.Nil(t, e, "a rename alone writes nothing")
	e = group.ActiveChangeEntry(nil, active, group.Group{ID: id, Name: "Service Desk", Active: false})
	require.NotNil(t, e)
	require.Equal(t, "Desk", e.Before["group_name"])
	require.Equal(t, "Service Desk", e.After["group_name"])
}

func TestGroupDeletedEntry(t *testing.T) {
	actor := uuid.New()
	g := group.Group{ID: uuid.New(), Name: "Old Desk", Active: true}
	e := group.DeletedEntry(&actor, g)
	require.Equal(t, "group_deleted", e.Action)
	require.Equal(t, map[string]any{"group_name": "Old Desk", "active": true}, e.Before)
	require.Nil(t, e.After)
}

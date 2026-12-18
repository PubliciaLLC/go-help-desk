package ticket

import (
	"errors"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// `relation` is the requester's picker (design 2.8): mine, copied to me, or
// both. It is parsed here and checked against the caller in AllowedForViewer;
// the store reads the copied tickets only when the request takes them.

func TestRelation_Parse(t *testing.T) {
	cases := []struct {
		name    string
		query   string
		want    Relation
		wantErr bool
	}{
		{name: "absent is the default", query: "", want: ""},
		{name: "mine", query: "relation=mine", want: RelationMine},
		{name: "cc", query: "relation=cc", want: RelationCC},
		{name: "all", query: "relation=all", want: RelationAll},
		{name: "an unknown value is refused", query: "relation=copied", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			require.NoError(t, err)
			f, err := ParseListFilter(q)
			if tc.wantErr {
				var fe *FilterError
				require.True(t, errors.As(err, &fe), "got %v", err)
				require.Equal(t, FilterInvalid, fe.Kind)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, f.Relation)
		})
	}
}

// Staff and administrators never send relation: any value is a 400, whatever
// the copy switch says.
func TestList_RelationStaffIs400(t *testing.T) {
	for _, kind := range []viewer.Kind{viewer.Staff, viewer.Admin} {
		for _, rel := range []string{"mine", "cc", "all"} {
			for _, reach := range []viewer.CopyReach{viewer.CopyReachAll, viewer.CopyReachNone} {
				v := viewer.Viewer{Kind: kind, UserID: uuid.New(), CopyReach: reach,
					Levels: catalogue.Levels{Types: true, Items: true}}
				f, err := ParseListFilter(url.Values{"relation": {rel}})
				require.NoError(t, err)
				err = f.AllowedForViewer(v)
				var fe *FilterError
				require.True(t, errors.As(err, &fe), "%s %s reach=%v: got %v", kind, rel, reach, err)
				require.Equal(t, FilterInvalid, fe.Kind, "400 bad_request")
			}
		}
	}
}

// A machine credential may not ask for the copied tickets, or for both: those
// are the session's (design D6). mine is the default and stays open to it.
func TestList_RelationMachineIs403(t *testing.T) {
	machine := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Machine: true, CopyReach: viewer.CopyReachAll,
		Levels: catalogue.Levels{Types: true, Items: true}}
	session := machine
	session.Machine = false

	for _, rel := range []string{"all", "cc"} {
		f, err := ParseListFilter(url.Values{"relation": {rel}})
		require.NoError(t, err)
		err = f.AllowedForViewer(machine)
		var fe *FilterError
		require.True(t, errors.As(err, &fe), "machine %s: got %v", rel, err)
		require.Equal(t, FilterSessionRequired, fe.Kind)
		require.NoError(t, f.AllowedForViewer(session), "a session may send %s", rel)
	}

	f, err := ParseListFilter(url.Values{"relation": {"mine"}})
	require.NoError(t, err)
	require.NoError(t, f.AllowedForViewer(machine), "mine is open to a machine")
}

// With no reach, relation answers the caller's own tickets whatever it says
// (the ungated row of the capability table), and the store reads nothing copied.
// Any reach takes the copied tickets for cc and all; which of them a guest's
// tickets are among is the store's question (TestList_RelationCCFollowsReach).
func TestRelation_TakesWhatTheReachAllows(t *testing.T) {
	cases := []struct {
		name     string
		rel      Relation
		reach    viewer.CopyReach
		reported bool
		copied   bool
	}{
		{"absent, all", "", viewer.CopyReachAll, true, false},
		{"mine, all", RelationMine, viewer.CopyReachAll, true, false},
		{"cc, all", RelationCC, viewer.CopyReachAll, false, true},
		{"all, all", RelationAll, viewer.CopyReachAll, true, true},
		{"absent, account tickets", "", viewer.CopyReachAccountTickets, true, false},
		{"mine, account tickets", RelationMine, viewer.CopyReachAccountTickets, true, false},
		{"cc, account tickets", RelationCC, viewer.CopyReachAccountTickets, false, true},
		{"all, account tickets", RelationAll, viewer.CopyReachAccountTickets, true, true},
		{"absent, none", "", viewer.CopyReachNone, true, false},
		{"mine, none", RelationMine, viewer.CopyReachNone, true, false},
		{"cc, none", RelationCC, viewer.CopyReachNone, true, false},
		{"all, none", RelationAll, viewer.CopyReachNone, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := Filter{Relation: tc.rel, Copies: tc.reach}
			require.Equal(t, tc.reported, f.TakesReported(), "reported")
			require.Equal(t, tc.copied, f.TakesCopied(), "copied")
		})
	}
}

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
			for _, copiesOn := range []bool{true, false} {
				v := viewer.Viewer{Kind: kind, UserID: uuid.New(), TicketCCEnabled: copiesOn,
					Levels: catalogue.Levels{Types: true, Items: true}}
				f, err := ParseListFilter(url.Values{"relation": {rel}})
				require.NoError(t, err)
				err = f.AllowedForViewer(v)
				var fe *FilterError
				require.True(t, errors.As(err, &fe), "%s %s copies=%v: got %v", kind, rel, copiesOn, err)
				require.Equal(t, FilterInvalid, fe.Kind, "400 bad_request")
			}
		}
	}
}

// A machine credential may not ask for the copied tickets, or for both: those
// are the session's (design D6). mine is the default and stays open to it.
func TestList_RelationMachineIs403(t *testing.T) {
	machine := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Machine: true, TicketCCEnabled: true,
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

// With copies off, relation answers the caller's own tickets whatever it says
// (the ungated row of the capability table), and the store reads nothing copied.
func TestRelation_TakesWhatTheSwitchAllows(t *testing.T) {
	cases := []struct {
		name     string
		rel      Relation
		copiesOn bool
		reported bool
		copied   bool
	}{
		{"absent, copies on", "", true, true, false},
		{"mine, copies on", RelationMine, true, true, false},
		{"cc, copies on", RelationCC, true, false, true},
		{"all, copies on", RelationAll, true, true, true},
		{"absent, copies off", "", false, true, false},
		{"cc, copies off", RelationCC, false, true, false},
		{"all, copies off", RelationAll, false, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := Filter{Relation: tc.rel, CopiesOn: tc.copiesOn}
			require.Equal(t, tc.reported, f.TakesReported(), "reported")
			require.Equal(t, tc.copied, f.TakesCopied(), "copied")
		})
	}
}

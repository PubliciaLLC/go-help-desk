package notify

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/emailtemplate"
)

// #584: the size checks run stored HTML, which can be written straight to the
// database past the save's checks. Only what the parse-tree walk accepts may be
// executed.

const printfBomb = `{{printf "%0200000d" 1}}`

func TestHTMLSize_ExecutesOnlyWhatTheWalkAccepts(t *testing.T) {
	def := mustDef(t, NameHeader)
	cases := []struct {
		name    string
		src     string
		want    int
		wantErr string
	}{
		{name: "range over int", src: `<b>{{range 3}}x{{end}}</b>`, wantErr: "range"},
		{name: "printf bomb", src: printfBomb, wantErr: "printf is not allowed"},
		{name: "with", src: `{{with .SiteName}}x{{end}}`, wantErr: "with"},
		{name: "variable", src: `{{$x := .SiteName}}{{$x}}`, wantErr: "variable"},
		{name: "pipe", src: `{{.SiteName | len}}`, wantErr: "pipes (|) are not allowed"},
		{name: "define recursion", src: `{{define "a"}}{{template "a"}}{{end}}{{template "a"}}`, wantErr: "{{define}}"},
		{name: "plain field", src: `<b>{{.SiteName}}</b>`, want: len("<b>Go Help Desk</b>")},
		{name: "if", src: `{{if .SiteName}}<b>x</b>{{end}}`, want: 8},
		{name: "empty", src: ``, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := htmlSize(def, tc.src, defaultSiteName)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				require.Zero(t, n)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, n)
		})
	}
}

func rowList(rows map[string]emailtemplate.Override) []emailtemplate.Override {
	out := make([]emailtemplate.Override, 0, len(rows))
	for _, r := range rows {
		out = append(out, r)
	}
	return out
}

func TestOverCapHTML_AHostileStoredRowIsNotExecuted(t *testing.T) {
	cases := []struct {
		name string
		rows map[string]emailtemplate.Override
		bad  string
	}{
		{
			name: "hostile header",
			rows: map[string]emailtemplate.Override{NameHeader: {Name: NameHeader, HTML: printfBomb}},
			bad:  NameHeader,
		},
		{
			name: "hostile footer",
			rows: map[string]emailtemplate.Override{NameFooter: {Name: NameFooter, HTML: printfBomb}},
			bad:  NameFooter,
		},
		{
			name: "hostile content row beside a good header",
			rows: map[string]emailtemplate.Override{
				NameHeader:       htmlHeader,
				"ticket_created": {Name: "ticket_created", Subject: "s", Body: "{{.TicketURL}}", HTML: printfBomb + `<a href="{{.TicketURL}}">x</a>`},
			},
			bad: "ticket_created",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Empty(t, OverCapHTML(tc.rows, defaultSiteName))
			broken := BrokenTemplatesFor(rowList(tc.rows), defaultSiteName)
			require.Len(t, broken, 1)
			require.Equal(t, tc.bad, broken[0].Name)
			require.Contains(t, broken[0].Reason, "printf is not allowed")
		})
	}
}

func TestCheckJoinedHTML_AHostileStoredHeaderDoesNotBlockAValidSave(t *testing.T) {
	rows := map[string]emailtemplate.Override{NameHeader: {Name: NameHeader, HTML: printfBomb}}
	def := mustDef(t, "ticket_created")
	cand := emailtemplate.Override{Subject: "s", Body: "{{.TicketURL}}", HTML: `<a href="{{.TicketURL}}">x</a>`}
	require.Nil(t, CheckJoinedHTML(def, rows, cand, defaultSiteName))
}

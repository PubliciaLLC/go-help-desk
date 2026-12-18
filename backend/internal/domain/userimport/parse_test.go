package userimport

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// summary is what the table tests compare: a row's preview columns, without
// the reason text, which TestParse_ReasonText pins on its own.
type summary struct {
	Line        int
	Email       string
	DisplayName string
	Role        user.Role
	Result      Result
	Code        ReasonCode
}

func created(line int, email, name string, role user.Role) summary {
	return summary{Line: line, Email: email, DisplayName: name, Role: role, Result: ResultCreated}
}

func refused(line int, email, name string, role user.Role, code ReasonCode) summary {
	return summary{Line: line, Email: email, DisplayName: name, Role: role, Result: ResultError, Code: code}
}

func summarise(rows []Row) []summary {
	var out []summary
	for _, r := range rows {
		out = append(out, summary{r.Line, r.Email, r.DisplayName, r.Role, r.Result, r.Code})
	}
	return out
}

// parseText parses an in-line file with the New user form's default role and
// no domain list.
func parseText(in string) (Parsed, error) {
	return Parse(strings.NewReader(in), user.RoleUser, nil)
}

// rowsFile is a header and n ordinary requester rows.
func rowsFile(n int) string {
	var b strings.Builder
	b.WriteString("email,display_name,role\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "u%d@example.com,Person %d,user\n", i, i)
	}
	return b.String()
}

func TestParse_Fixtures(t *testing.T) {
	heskRows := []summary{
		created(2, "arturo.carrera@example.com", "Arturo Carrera (MS1 Shipping)", user.RoleUser),
		created(3, "b.lee@example.com", "Lee, Bo (Front desk)", user.RoleUser),
		created(4, "c.ng@example.com", "Cy Ng", user.RoleUser),
	}
	cases := []struct {
		name   string
		file   string
		header bool
		delim  rune
		want   []summary
	}{
		{"reference sample", "hesk_sample.csv", true, ',', heskRows},
		{"UTF-8 byte order mark", "hesk_sample_bom.csv", true, ',', heskRows},
		{"semicolon delimiter", "hesk_sample_semicolon.csv", true, ';', heskRows},
		{"CRLF line endings", "hesk_sample_crlf.csv", true, ',', heskRows},
		{"header in another order, display name with a space", "hesk_sample_reordered.csv", true, ',', heskRows},
		{"headerless two columns, role takes the default", "hesk_sample_headerless_2col.csv", false, ',', []summary{
			created(1, "arturo.carrera@example.com", "Arturo Carrera (MS1 Shipping)", user.RoleUser),
			created(2, "b.lee@example.com", "Lee, Bo (Front desk)", user.RoleUser),
			created(3, "c.ng@example.com", "Cy Ng", user.RoleUser),
		}},
		{"headerless three columns, blank role takes the default", "hesk_sample_headerless_3col.csv", false, ',', []summary{
			created(1, "arturo.carrera@example.com", "Arturo Carrera (MS1 Shipping)", user.RoleUser),
			created(2, "b.lee@example.com", "Lee, Bo (Front desk)", user.RoleStaff),
			created(3, "c.ng@example.com", "Cy Ng", user.RoleUser),
		}},
		{"blank lines, ,, rows and spaces around values", "hesk_sample_blank_lines.csv", true, ',', []summary{
			created(3, "arturo.carrera@example.com", "Arturo Carrera (MS1 Shipping)", user.RoleUser),
			created(6, "b.lee@example.com", "Lee, Bo (Front desk)", user.RoleUser),
			created(7, "c.ng@example.com", "Cy Ng", user.RoleUser),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(bytes.NewReader(in), user.RoleUser, nil)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got.Header != tc.header {
				t.Errorf("Header = %v, want %v", got.Header, tc.header)
			}
			if got.Delimiter != tc.delim {
				t.Errorf("Delimiter = %q, want %q", got.Delimiter, tc.delim)
			}
			if rows := summarise(got.Rows); !reflect.DeepEqual(rows, tc.want) {
				t.Errorf("rows\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

func TestParse_FileRefused(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string // a fragment of the reason
	}{
		{"UTF-16 byte order mark", "\xff\xfee\x00m\x00a\x00i\x00l\x00", "save the file as UTF-8"},
		{"NUL byte", "email,display_name,role\na@example.com,Ann\x00,user\n", "not UTF-8 text"},
		{"not UTF-8", "email,display_name,role\na@example.com,Caf\xe9,user\n", "not UTF-8 text"},
		{"bare quote in a field", "email,display_name,role\na@example.com,Ann \"Q\" Lee,user\n", "at line 2"},
		{"unterminated quote", "email,display_name,role\na@example.com,\"Ann Lee,user\n", "not valid CSV"},
		{"header without an email column", "display_name,role\nAnn,user\n", "no email column"},
		{"header without a display name column", "email,role\na@example.com,user\n", "no display name column"},
		{"column named twice", "email,display_name,email\n", "appears twice"},
		{"column named twice under another spelling", "email,e-mail,display_name\n", "appears twice"},
		{"password column in the header", "email,display_name,password\na@example.com,Ann,x\n", "passwords are not imported"},
		{"password cell on the first record", "a@example.com,Ann Lee,password\n", "passwords are not imported"},
		{"more than 1,000 data rows", rowsFile(1001), "more than 1,000 rows"},
		{"one byte over 256 KiB", strings.Repeat("\n", MaxFileBytes) + "x", "larger than 256 KiB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseText(tc.in)
			if err == nil {
				t.Fatal("Parse accepted the file, want a file-level refusal")
			}
			if !errors.Is(err, ErrInvalidFile) {
				t.Errorf("error %v does not wrap ErrInvalidFile", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
		})
	}
}

func TestParse_Limits(t *testing.T) {
	t.Run("1,000 data rows are accepted", func(t *testing.T) {
		got, err := parseText(rowsFile(MaxRows))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got.Rows) != MaxRows {
			t.Fatalf("got %d rows, want %d", len(got.Rows), MaxRows)
		}
		for _, r := range got.Rows {
			if r.Result != ResultCreated {
				t.Fatalf("line %d: %+v, want created", r.Line, r)
			}
		}
	})
	t.Run("exactly 256 KiB is accepted", func(t *testing.T) {
		header := "email,display_name,role\n"
		in := header + strings.Repeat("\n", MaxFileBytes-len(header))
		got, err := parseText(in)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got.Rows) != 0 {
			t.Errorf("got %d rows, want none", len(got.Rows))
		}
	})
}

func TestParse_Header(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		header bool
		want   []summary
	}{
		{"aliases in any order", "Role,Full Name,E-Mail\nuser,Ann Lee,a.lee@example.com\n", true,
			[]summary{created(2, "a.lee@example.com", "Ann Lee", user.RoleUser)}},
		{"names in any case, no role column takes the default", "EMAIL,Display_Name\nA@example.com,Ann\n", true,
			[]summary{created(2, "a@example.com", "Ann", user.RoleUser)}},
		{"email_address and name aliases", "email_address,name\na@example.com,Ann\n", true,
			[]summary{created(2, "a@example.com", "Ann", user.RoleUser)}},
		{"blank header cell is an ignored column", "email,,display_name,role\na@example.com,x,Ann,staff\n", true,
			[]summary{created(2, "a@example.com", "Ann", user.RoleStaff)}},
		{"a cell that is not a known name means no header", "email,display_name,notes\na@example.com,Ann,hi\n", false,
			[]summary{
				refused(1, "email", "display_name", "", ReasonRoleUnknown),
				refused(2, "a@example.com", "Ann", "", ReasonRoleUnknown),
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText(tc.in)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got.Header != tc.header {
				t.Errorf("Header = %v, want %v", got.Header, tc.header)
			}
			if rows := summarise(got.Rows); !reflect.DeepEqual(rows, tc.want) {
				t.Errorf("rows\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

func TestParse_Delimiter(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		delim rune
	}{
		{"semicolons in the header", "email;display_name\na@example.com;Ann\n", ';'},
		{"commas in the header win over a semicolon", "email,display_name;role\n", ','},
		{"commas in the data do not count", "email;display_name\na@example.com;Lee, Bo\n", ';'},
		{"a quoted comma in the header does not count", "\"email,x\";display_name\n", ';'},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText(tc.in)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got.Delimiter != tc.delim {
				t.Errorf("Delimiter = %q, want %q", got.Delimiter, tc.delim)
			}
		})
	}
}

func TestParse_Rows(t *testing.T) {
	const header = "email,display_name,role\n"
	long := strings.Repeat("é", MaxDisplayNameRunes+1)
	atLimit := strings.Repeat("é", MaxDisplayNameRunes)
	cases := []struct {
		name    string
		in      string
		domains []string
		want    []summary
	}{
		{"admin refused, in any capitals", header +
			"admin@example.com,Ada,admin\nops@example.com,Ops,ADMINISTRATOR\n", nil,
			[]summary{
				refused(2, "admin@example.com", "Ada", "", ReasonRoleAdmin),
				refused(3, "ops@example.com", "Ops", "", ReasonRoleAdmin),
			}},
		{"unknown role refused", header + "boss@example.com,The Boss,boss\n", nil,
			[]summary{refused(2, "boss@example.com", "The Boss", "", ReasonRoleUnknown)}},
		{"role spellings", header +
			"a@example.com,A,requester\nb@example.com,B,USER\nc@example.com,C,Staff \n", nil,
			[]summary{
				created(2, "a@example.com", "A", user.RoleUser),
				created(3, "b@example.com", "B", user.RoleUser),
				created(4, "c@example.com", "C", user.RoleStaff),
			}},
		{"email is lower-cased and checked", header + "A.Lee@Example.COM,Ann Lee,user\n", nil,
			[]summary{created(2, "a.lee@example.com", "Ann Lee", user.RoleUser)}},
		{"invalid addresses refused", header +
			"not-an-address,Nobody,user\n\"Ann <a@example.com>\",Ann,user\n", nil,
			[]summary{
				refused(2, "not-an-address", "Nobody", user.RoleUser, ReasonInvalidEmail),
				refused(3, "Ann <a@example.com>", "Ann", user.RoleUser, ReasonInvalidEmail),
			}},
		{"display name required", header + "a@example.com,   ,user\n", nil,
			[]summary{refused(2, "a@example.com", "", user.RoleUser, ReasonDisplayNameRequired)}},
		{"display name is trimmed", header + "a@example.com,  Ann Lee  ,user\n", nil,
			[]summary{created(2, "a@example.com", "Ann Lee", user.RoleUser)}},
		{"display name of 200 characters is accepted, though it is 400 bytes", header +
			"a@example.com," + atLimit + ",user\n", nil,
			[]summary{created(2, "a@example.com", atLimit, user.RoleUser)}},
		{"display name of 201 characters is refused", header +
			"a@example.com," + long + ",user\n", nil,
			[]summary{refused(2, "a@example.com", long, user.RoleUser, ReasonDisplayNameTooLong)}},
		{"role is checked before the address", header + "not-an-address,Ann,admin\n", nil,
			[]summary{refused(2, "not-an-address", "Ann", "", ReasonRoleAdmin)}},
		{"too many cells against the header", header + "a@example.com,Ann,user,extra\n", nil,
			[]summary{refused(2, "a@example.com", "Ann", "", ReasonColumns)}},
		{"one cell under a header is a missing name, not a column error", header + "lonely@example.com\n", nil,
			[]summary{refused(2, "lonely@example.com", "", user.RoleUser, ReasonDisplayNameRequired)}},
		{"duplicate: first wins, later refused", header +
			"a@example.com,Ann,user\nA@Example.com,Ann again,user\n", nil,
			[]summary{
				created(2, "a@example.com", "Ann", user.RoleUser),
				refused(3, "a@example.com", "Ann again", user.RoleUser, ReasonDuplicate),
			}},
		{"a refused row does not claim its address", header +
			"a@example.com,,user\na@example.com,Ann,staff\n", nil,
			[]summary{
				refused(2, "a@example.com", "", user.RoleUser, ReasonDisplayNameRequired),
				created(3, "a@example.com", "Ann", user.RoleStaff),
			}},
		{"domain list refuses an address off it", header +
			"a@other.org,Ann,user\nB@EXAMPLE.com,Bo,user\n", []string{"example.com"},
			[]summary{
				refused(2, "a@other.org", "Ann", user.RoleUser, ReasonDomainNotAllowed),
				created(3, "b@example.com", "Bo", user.RoleUser),
			}},
		{"an empty domain list accepts any domain", header + "a@other.org,Ann,user\n", []string{},
			[]summary{created(2, "a@other.org", "Ann", user.RoleUser)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tc.in), user.RoleUser, tc.domains)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if rows := summarise(got.Rows); !reflect.DeepEqual(rows, tc.want) {
				t.Errorf("rows\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

func TestParse_Columns(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []summary
	}{
		{"headerless with one cell", "a@example.com\n", []summary{
			refused(1, "a@example.com", "", "", ReasonColumns),
		}},
		{"headerless with four cells", "a@example.com,Ann,user,extra\n", []summary{
			refused(1, "a@example.com", "Ann", "", ReasonColumns),
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText(tc.in)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if rows := summarise(got.Rows); !reflect.DeepEqual(rows, tc.want) {
				t.Errorf("rows\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

func TestParse_DefaultRole(t *testing.T) {
	got, err := Parse(strings.NewReader("a@example.com,Ann\n"), user.RoleStaff, nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if rows := summarise(got.Rows); !reflect.DeepEqual(rows, []summary{
		created(1, "a@example.com", "Ann", user.RoleStaff),
	}) {
		t.Errorf("rows %+v, want the staff default", rows)
	}
	for _, def := range []user.Role{user.RoleAdmin, user.Role(""), user.Role("boss")} {
		if _, err := Parse(strings.NewReader("a@example.com,Ann\n"), def, nil); err == nil {
			t.Errorf("default role %q accepted, want an error", def)
		}
	}
}

func TestParse_ReasonText(t *testing.T) {
	const header = "email,display_name,role\n"
	cases := []struct {
		name    string
		in      string
		domains []string
		want    string
	}{
		{"role_admin", header + "a@example.com,Ann,admin\n", nil, "administrators are created one at a time"},
		{"role_unknown", header + "a@example.com,Ann,boss\n", nil, "unknown role 'boss' (use requester or staff)"},
		{"invalid_email", header + "not-an-address,Ann,user\n", nil, `"not-an-address" is not an email address`},
		{"domain_not_allowed", header + "a@other.org,Ann,user\n", []string{"example.com"}, "the email domain is not on the list of allowed domains"},
		{"display_name_required", header + "a@example.com,,user\n", nil, "display name is required"},
		{"display_name_too_long", header + "a@example.com," + strings.Repeat("x", 201) + ",user\n", nil, "display name is longer than 200 characters"},
		{"duplicate", header + "a@example.com,Ann,user\na@example.com,Ann,user\n", nil, "the same address as line 2"},
		{"columns", "a@example.com\n", nil, "expected email, display name and optionally role"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tc.in), user.RoleUser, tc.domains)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			last := got.Rows[len(got.Rows)-1]
			if last.Reason != tc.want {
				t.Errorf("Reason = %q, want %q", last.Reason, tc.want)
			}
		})
	}
}

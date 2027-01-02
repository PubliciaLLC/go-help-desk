package userimport

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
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

// secrets are values a file must never get back out of a Reason, a Row or an
// error.
var secrets = []string{"Hunter2!", "correct horse 9"}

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

// TestParse_NamedFixtures runs every fixture that is not a HESK variant, with
// the outcome each one is written to show.
func TestParse_NamedFixtures(t *testing.T) {
	cases := []struct {
		file    string
		want    []summary
		refusal string // a fragment of the file-level reason, instead of rows
	}{
		{file: "admin_row.csv", want: []summary{
			refused(2, "admin.one@example.com", "Ada Admin", "", ReasonRoleAdmin),
			refused(3, "ops@example.com", "Ops Team", "", ReasonRoleAdmin),
			created(4, "c.ng@example.com", "Cy Ng", user.RoleUser),
		}},
		{file: "duplicate_case.csv", want: []summary{
			created(2, "a.lee@example.com", "Ann Lee", user.RoleUser),
			refused(3, "a.lee@example.com", "Ann Lee again", user.RoleStaff, ReasonDuplicate),
			created(4, "b.ng@example.com", "Bo Ng", user.RoleUser),
		}},
		{file: "invalid_address.csv", want: []summary{
			refused(2, "not-an-address", "Nobody", user.RoleUser, ReasonInvalidEmail),
			created(3, "e.kim@example.com", "Eun Kim", user.RoleUser),
			refused(4, "Ann Lee <ann.lee@example.com>", "Ann Lee", user.RoleUser, ReasonInvalidEmail),
		}},
		{file: "unknown_role.csv", want: []summary{
			refused(2, "boss@example.com", "The Boss", "", ReasonRoleUnknown),
			created(3, "d.wu@example.com", "Di Wu", user.RoleStaff),
		}},
		{file: "headerless_password_column.csv", want: []summary{
			refused(1, "arturo.carrera@example.com", "Arturo Carrera (MS1 Shipping)", "", ReasonRoleUnknown),
			refused(2, "b.lee@example.com", "Lee, Bo (Front desk)", "", ReasonRoleUnknown),
			created(3, "c.ng@example.com", "Cy Ng", user.RoleUser),
		}},
		{file: "non_utf8.csv", refusal: "not UTF-8 text"},
		{file: "password_header.csv", refusal: "passwords are never imported"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			in, err := os.ReadFile(filepath.Join("testdata", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			got, err := Parse(bytes.NewReader(in), user.RoleUser, nil)
			if tc.refusal != "" {
				if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), tc.refusal) {
					t.Fatalf("error %v, want an ErrInvalidFile containing %q", err, tc.refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse: %v", err)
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
		{"bare quote in a field", "email,display_name,role\na@example.com,Ann \"Q\" Lee,user\n", "at line 2:"},
		{"space after a closing quote", "email,display_name,role\na@example.com,\"Lee, Bo\" ,user\n", "at line 2:"},
		{"unterminated quote", "email,display_name,role\na@example.com,\"Ann Lee,user\n", "not valid CSV"},
		{"header without an email column", "display_name,role\nAnn,user\n", "no email column"},
		{"header without a display name column", "email,role\na@example.com,user\n", "no display name column"},
		{"email column named twice", "email,display_name,email\n", `columns "email" and "email" are the same field`},
		{"name spelt two ways", "email,name,display_name\n", `columns "name" and "display_name" are the same field`},
		{"email spelt two ways", "email,e-mail,display_name\n", `columns "email" and "e-mail" are the same field`},
		{"password column in the header", "email,display_name,password\na@example.com,Ann,x\n", "passwords are never imported"},
		{"one byte over 256 KiB", strings.Repeat("\n", MaxFileBytes) + "x", "larger than 1 MiB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText(tc.in)
			if err == nil {
				t.Fatal("Parse accepted the file, want a file-level refusal")
			}
			if !errors.Is(err, ErrInvalidFile) {
				t.Errorf("error %v does not wrap ErrInvalidFile", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not contain %q", err, tc.want)
			}
			if got.Rows == nil {
				t.Errorf("Rows is nil on a refused file, want an empty slice")
			}
		})
	}
}

// TestParse_QuoteLine pins the line a quoting error is reported on: the line
// where the record starts, not the line where the parser gave up.
func TestParse_QuoteLine(t *testing.T) {
	var good strings.Builder
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(&good, "p%d@example.com,Person %d,user\n", i, i)
	}
	cases := []struct {
		name string
		bad  string
	}{
		{"bare quote", "a@example.com,Ann \"Q\" Lee,user\n"},
		{"unterminated quote", "a@example.com,\"Ann Lee,user\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseText("email,display_name,role\n" + tc.bad + good.String())
			if !errors.Is(err, ErrInvalidFile) {
				t.Fatalf("error %v, want ErrInvalidFile", err)
			}
			if !strings.Contains(err.Error(), "at line 2:") {
				t.Errorf("error %q, want it to name line 2", err)
			}
		})
	}
}

func TestParse_NoRows(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"blank lines only", "\n \n\t\n"},
		{"byte order mark only", "\uFEFF"},
		{"header only", "email,display_name,role\n"},
		{"header and blank lines", "email,display_name,role\n\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText(tc.in)
			if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), "the file has no rows") {
				t.Fatalf("error %v, want ErrInvalidFile saying the file has no rows", err)
			}
			if got.Rows == nil {
				t.Errorf("Rows is nil, want an empty slice (JSON [])")
			}
		})
	}
}

func TestParse_Limits(t *testing.T) {
	// There is no limit on rows, only on the file's size.
	t.Run("many rows are accepted", func(t *testing.T) {
		got, err := parseText(rowsFile(5000))
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got.Rows) != 5000 {
			t.Fatalf("got %d rows, want 5000", len(got.Rows))
		}
		for _, r := range got.Rows {
			if r.Result != ResultCreated {
				t.Fatalf("line %d: %+v, want created", r.Line, r)
			}
		}
	})
	t.Run("exactly 1 MiB is accepted", func(t *testing.T) {
		row := "a@example.com,Ann,user\n"
		in := "email,display_name,role\n" + row
		in += strings.Repeat("\n", MaxFileBytes-len(in))
		got, err := parseText(in)
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if len(got.Rows) != 1 {
			t.Errorf("got %d rows, want 1", len(got.Rows))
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

// TestParse_SecretColumns refuses the whole file when the first row names a
// password, a secret or a token, in any spelling, and says nothing about the
// value.
func TestParse_SecretColumns(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"passwd", "email,display_name,passwd\n"},
		{"pwd", "email,display_name,pwd\n"},
		{"pass", "email,display_name,pass\n"},
		{"initial password", "email,display_name,initial password\n"},
		{"temp_password", "email,display_name,temp_password\n"},
		{"password_hash", "email,display_name,password_hash\n"},
		{"secret", "email,display_name,secret\n"},
		{"token", "email,display_name,token\n"},
		{"Api-Token", "email,display_name,Api-Token\n"},
		{"header with a password cell and no address", "email,name,pwd\nAnn,pwd\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseText(tc.in)
			if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), "passwords are never imported") {
				t.Fatalf("error %v, want the file refused as a password column", err)
			}
		})
	}
}

// TestParse_HeaderlessFirstRowIsData: a first row with a valid address in it
// is data, so its names are not checked as column headings. A display name
// that happens to start with a secret word is a name, not a refusal.
func TestParse_HeaderlessFirstRowIsData(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []summary
	}{
		{"display name starting with pass", "a@example.com,Passion Pat,user\n", []summary{
			created(1, "a@example.com", "Passion Pat", user.RoleUser),
		}},
		{"display name starting with token", "b@example.com,Tokenomics Ltd,staff\n", []summary{
			created(1, "b@example.com", "Tokenomics Ltd", user.RoleStaff),
		}},
		{"headerless password in the third column is a role error", "a@example.com,Ann,pwd\n", []summary{
			refused(1, "a@example.com", "Ann", "", ReasonRoleUnknown),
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
	t.Run("headerless password in the third column never appears in a Reason", func(t *testing.T) {
		got, err := parseText("a@example.com,Ann,Hunter2!\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if r := got.Rows[0]; r.Result != ResultError || strings.Contains(r.Reason, "Hunter2!") {
			t.Errorf("row %+v: want an error row whose Reason holds no value", r)
		}
	})
}

// TestParse_SecretNeverEchoed: a password in the role column is refused with
// a reason that names no value, and no Reason, Row or error anywhere in the
// fixture set contains a secret.
func TestParse_SecretNeverEchoed(t *testing.T) {
	got, err := parseText("a@example.com,Ann,Hunter2!\n")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(got.Rows))
	}
	row := got.Rows[0]
	if row.Reason != "unknown role (use requester or staff)" {
		t.Errorf("Reason = %q, want the role refusal without the value", row.Reason)
	}
	if row.Role != "" {
		t.Errorf("Role = %q, want empty", row.Role)
	}

	files, err := filepath.Glob(filepath.Join("testdata", "*.csv"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures found: %v", err)
	}
	for _, f := range files {
		in, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse(bytes.NewReader(in), user.RoleUser, nil)
		if err != nil {
			checkNoSecret(t, f, err.Error())
			continue
		}
		for _, r := range got.Rows {
			checkNoSecret(t, f, r.Reason)
			checkNoSecret(t, f, r.Email)
			checkNoSecret(t, f, r.DisplayName)
			checkNoSecret(t, f, string(r.Role))
		}
	}
}

func checkNoSecret(t *testing.T, file, s string) {
	t.Helper()
	for _, sec := range secrets {
		if strings.Contains(s, sec) {
			t.Errorf("%s: %q contains the secret %q", file, s, sec)
		}
	}
}

// TestParse_FieldTooLong: a cell over 1,024 bytes makes its row a field_too_long
// error. The value is never copied in full: the stored copy is 64 runes.
func TestParse_FieldTooLong(t *testing.T) {
	long := strings.Repeat("a", 200000)
	cases := []struct {
		name string
		row  string
	}{
		{"200,000-character email", long + "@example.com,Ann,user"},
		{"200,000-character role", "a@example.com,Ann," + strings.Repeat("r", 200000)},
		{"200,000-character name", "a@example.com," + strings.Repeat("N", 200000) + ",user"},
		{"1,025-byte role", "a@example.com,Ann," + strings.Repeat("r", 1025)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseText("email,display_name,role\n" + tc.row + "\n")
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(got.Rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(got.Rows))
			}
			r := got.Rows[0]
			if r.Code != ReasonFieldTooLong || r.Result != ResultError {
				t.Errorf("row = %+v, want field_too_long", r)
			}
			if r.Reason != "a cell is longer than 1,024 bytes" {
				t.Errorf("Reason = %q", r.Reason)
			}
			if n := len([]rune(r.Email)); n > 64 {
				t.Errorf("Email holds %d runes, want at most 64", n)
			}
			if n := len([]rune(r.DisplayName)); n > 64 {
				t.Errorf("DisplayName holds %d runes, want at most 64", n)
			}
			if r.Role != "" {
				t.Errorf("Role = %q, want empty", r.Role)
			}
		})
	}
	t.Run("a long cell in an unnamed column is still refused", func(t *testing.T) {
		got, err := parseText("email,display_name,role,\na@example.com,Ann,user," + strings.Repeat("n", 2000) + "\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Rows[0].Code != ReasonFieldTooLong {
			t.Errorf("Code = %q, want field_too_long", got.Rows[0].Code)
		}
	})
	t.Run("a role of exactly 1,024 bytes is a role error, not a length error", func(t *testing.T) {
		got, err := parseText("email,display_name,role\na@example.com,Ann," + strings.Repeat("r", 1024) + "\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Rows[0].Code != ReasonRoleUnknown {
			t.Errorf("Code = %q, want role_unknown", got.Rows[0].Code)
		}
	})
}

func TestParse_Delimiter(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		delim rune
	}{
		{"semicolons in the header", "email;display_name\na@example.com;Ann\n", ';'},
		{"commas and semicolons, neither first cell an address: comma", "email,display_name;role\n", ','},
		{"commas in the data do not count", "email;display_name\na@example.com;Lee, Bo\n", ';'},
		{"a quoted comma in the header does not count", "\"email,x\";display_name\n", ';'},
		{"both occur, the semicolon's first cell is an address", "a@example.com;Lee, Bo;user\n", ';'},
		{"both occur, the comma's first cell is an address", "a@example.com,Lee; Bo,user\n", ','},
		{"both occur, quoted comma does not count", "\"Lee, Bo\";a@example.com;user\n", ';'},
		{"a quoted newline in the first record is read as one record", "\"Ann\nLee\";a@example.com;user\n", ';'},
		{"BOM before a semicolon header", "\uFEFFemail;display_name\na@example.com;Ann\n", ';'},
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

// TestParse_SepLine: an Excel sep= line names the delimiter and is skipped. It
// keeps its line, so the rows after it keep their physical line numbers.
func TestParse_SepLine(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		delim rune
		want  []summary
	}{
		{"sep=; then semicolons", "sep=;\nemail;display_name\na@example.com;Ann\n", ';',
			[]summary{created(3, "a@example.com", "Ann", user.RoleUser)}},
		{"sep=, overrides a semicolon-looking data line", "sep=,\nemail,display_name\na@example.com,Lee; Bo\n", ',',
			[]summary{created(3, "a@example.com", "Lee; Bo", user.RoleUser)}},
		{"SEP=; in capitals", "SEP=;\nemail;display_name\na@example.com;Ann\n", ';',
			[]summary{created(3, "a@example.com", "Ann", user.RoleUser)}},
		{"sep= after a byte order mark", "\uFEFFsep=;\nemail;display_name\na@example.com;Ann\n", ';',
			[]summary{created(3, "a@example.com", "Ann", user.RoleUser)}},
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
			if rows := summarise(got.Rows); !reflect.DeepEqual(rows, tc.want) {
				t.Errorf("rows\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

func TestParse_LineEndings(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		header bool
		want   []summary
	}{
		{"CR-only line endings", "email,display_name,role\rarturo.carrera@example.com,Arturo,user\r", true,
			[]summary{created(2, "arturo.carrera@example.com", "Arturo", user.RoleUser)}},
		{"two byte order marks", "\uFEFF\uFEFFemail,display_name,role\na@example.com,Ann,user\n", true,
			[]summary{created(2, "a@example.com", "Ann", user.RoleUser)}},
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

// TestParse_Quoting pins the CSV reading: doubled quotes, newlines inside
// quotes, the spaces TrimLeadingSpace drops, and the space that is refused.
func TestParse_Quoting(t *testing.T) {
	t.Run("doubled quotes inside a quoted field", func(t *testing.T) {
		got, err := parseText("email,display_name,role\na@example.com,\"Ann \"\"Annie\"\" Lee\",user\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		want := []summary{created(2, "a@example.com", `Ann "Annie" Lee`, user.RoleUser)}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("a newline inside quotes: the next row keeps its physical line", func(t *testing.T) {
		got, err := parseText("email,display_name,role\na@example.com,\"Ann\nLee\",user\nb@example.com,Bo,user\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		want := []summary{
			created(2, "a@example.com", "Ann\nLee", user.RoleUser),
			created(4, "b@example.com", "Bo", user.RoleUser),
		}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("spaces before a quoted field are dropped", func(t *testing.T) {
		got, err := parseText("email,display_name,role\na@example.com,   \"Lee, Bo\",user\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		want := []summary{created(2, "a@example.com", "Lee, Bo", user.RoleUser)}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("a space after a closing quote is refused, as the CSV is malformed", func(t *testing.T) {
		_, err := parseText("email,display_name,role\na@example.com,\"Lee, Bo\" ,user\n")
		if !errors.Is(err, ErrInvalidFile) {
			t.Errorf("error %v, want ErrInvalidFile", err)
		}
	})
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
			[]summary{refused(2, "a@example.com", strings.Repeat("é", 64), user.RoleUser, ReasonDisplayNameTooLong)}},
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
		_, err := Parse(strings.NewReader("a@example.com,Ann\n"), def, nil)
		if !errors.Is(err, ErrBadDefaultRole) {
			t.Errorf("default role %q: error %v, want ErrBadDefaultRole", def, err)
		}
		if errors.Is(err, ErrInvalidFile) {
			t.Errorf("default role %q: error also wraps ErrInvalidFile; the HTTP layer must tell them apart", def)
		}
	}
}

// TestValidateRow pins the per-row rules on their own, which is what the
// confirm step calls.
func TestValidateRow(t *testing.T) {
	cases := []struct {
		name    string
		email   string
		name_   string
		role    string
		def     user.Role
		domains []string
		want    summary
	}{
		{"requester in any case, email lower-cased", "A.Lee@Example.COM", "Ann Lee", "Requester", user.RoleUser, nil,
			created(0, "a.lee@example.com", "Ann Lee", user.RoleUser)},
		{"blank role takes the staff default", "a@example.com", "Ann", "", user.RoleStaff, nil,
			created(0, "a@example.com", "Ann", user.RoleStaff)},
		{"admin refused", "a@example.com", "Ann", "admin", user.RoleUser, nil,
			refused(0, "a@example.com", "Ann", "", ReasonRoleAdmin)},
		{"domain refused", "a@other.org", "Ann", "user", user.RoleUser, []string{"example.com"},
			refused(0, "a@other.org", "Ann", user.RoleUser, ReasonDomainNotAllowed)},
		{"200,000-character email", strings.Repeat("a", 200000) + "@example.com", "Ann", "user", user.RoleUser, nil,
			refused(0, strings.Repeat("a", 64), "Ann", "", ReasonFieldTooLong)},
		{"200,000-character role", "a@example.com", "Ann", strings.Repeat("r", 200000), user.RoleUser, nil,
			refused(0, "a@example.com", "Ann", "", ReasonFieldTooLong)},
		{"200,000-character name", "a@example.com", strings.Repeat("N", 200000), "user", user.RoleUser, nil,
			refused(0, "a@example.com", strings.Repeat("N", 64), "", ReasonFieldTooLong)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidateRow(tc.email, tc.name_, tc.role, tc.def, tc.domains)
			if rows := summarise([]Row{got}); !reflect.DeepEqual(rows, []summary{tc.want}) {
				t.Errorf("row\n got %+v\nwant %+v", rows, tc.want)
			}
		})
	}
}

// TestParse_AgreesWithValidateRow: every fixture row that Parse decides on the
// row's own values gets the same answer from ValidateRow, given the values
// Parse stored. Duplicates and column-count refusals depend on the rest of the
// file, and role refusals on the raw text Parse does not keep, so those are
// not compared.
func TestParse_AgreesWithValidateRow(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.csv"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures found: %v", err)
	}
	compared := 0
	for _, f := range files {
		in, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Parse(bytes.NewReader(in), user.RoleUser, nil)
		if err != nil {
			continue
		}
		for _, row := range got.Rows {
			switch row.Code {
			case ReasonDuplicate, ReasonColumns, ReasonRoleAdmin, ReasonRoleUnknown:
				continue
			}
			want := ValidateRow(row.Email, row.DisplayName, string(row.Role), user.RoleUser, nil)
			want.Line = row.Line
			if !reflect.DeepEqual(want, row) {
				t.Errorf("%s line %d:\nParse       %+v\nValidateRow %+v", f, row.Line, row, want)
			}
			compared++
		}
	}
	if compared == 0 {
		t.Fatal("no rows compared")
	}
}

// TestParse_SecretColumnForms: a password column is refused in every form a
// first row can take, and the refusal names no value.
func TestParse_SecretColumnForms(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"tab-joined header line", "email\tname\tpassword\na@b.co\tAl\tHunter2!\n"},
		{"pipe-joined header line", "email|name|password\na@b.co|Al|Hunter2!\n"},
		{"whole header line quoted", "\"email,name,password\"\n"},
		{"capitalised compound", "email,name,InitialPassword\n"},
		{"dotted name", "email,name,user.password\n"},
		{"parenthesised", "email,name,(password)\n"},
		{"pw as a whole word", "email,pw,name\n"},
		{"pw with no name column", "email,pw\n"},
		{"credential", "email,name,credential\n"},
		{"pin as a whole word", "email,name,PIN\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseText(tc.in)
			if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), "passwords are never imported") {
				t.Fatalf("error %v, want the file refused as a password column", err)
			}
		})
	}
}

// TestParse_MarkerNeverLeaks: a password typed into the wrong place, in every
// shape a wrong delimiter or a whole line can give, reaches no Row field, no
// Reason, no Code and no error.
func TestParse_MarkerNeverLeaks(t *testing.T) {
	const marker = "Hunter2!"
	inputs := []string{
		"email\tname\tpassword\na@b.co\tAl\tHunter2!\n",
		"email|name|password\na@b.co|Al|Hunter2!\n",
		"\"email,name,password\"\na@b.co,Al,Hunter2!\n",
		"\"a@b.co,Al,Hunter2!\"\n",
		"sep=\t\nemail\tname\tpassword\na@b.co\tAl\tHunter2!\n",
		"Staff list\nemail;name;password\na@b.co;Al;Hunter2!\n",
		"Staff list\n\"email,name,password\"\na@b.co,Al,Hunter2!\n",
		"email,pw,name\na@b.co,Al,Hunter2!\n",
		"email,pw\na@b.co,Hunter2!\n",
		"a@b.co,Al,Hunter2!\n",
		"a@b.co;Al;Hunter2!\n",
		"email,name,role\na@b.co,Al,Hunter2!\n",
	}
	for i, in := range inputs {
		t.Run(fmt.Sprintf("input %d", i), func(t *testing.T) {
			got, err := parseText(in)
			if err != nil {
				if strings.Contains(err.Error(), marker) {
					t.Errorf("error %q holds the marker", err)
				}
				return
			}
			for _, r := range got.Rows {
				for _, s := range []string{r.Email, r.DisplayName, string(r.Role), r.Reason, string(r.Code)} {
					if strings.Contains(s, marker) {
						t.Errorf("row %+v holds the marker", r)
					}
				}
			}
		})
	}
}

// TestParse_OneCellStoresNoDelimitedValue: an unsplit line that holds a
// delimiter stores no value, since the file's real delimiter may have put a
// password in it.
func TestParse_OneCellStoresNoDelimitedValue(t *testing.T) {
	got, err := parseText("\"a@b.co,Al,Hunter2!\"\n")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("got %d rows, want 1", len(got.Rows))
	}
	r := got.Rows[0]
	if r.Code != ReasonColumns || r.Email != "" || r.DisplayName != "" {
		t.Errorf("row %+v, want a columns refusal storing no value", r)
	}
}

// TestParse_DuplicateHeaderMessageIsClipped: a duplicate heading in the error
// is shown in at most 64 runes.
func TestParse_DuplicateHeaderMessageIsClipped(t *testing.T) {
	spaced := "e" + strings.Repeat(" ", 100) + "mail"
	_, err := parseText("email," + spaced + ",display_name\n")
	if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), "are the same field") {
		t.Fatalf("error %v, want a duplicate-heading refusal", err)
	}
	if strings.Contains(err.Error(), strings.Repeat(" ", 65)) {
		t.Errorf("error %q quotes more than 64 runes of the heading", err)
	}
}

// TestParse_MixedLineEndings: a bare carriage return ends a row only when the
// file has no line feeds outside quotes; a file with both kinds is refused.
func TestParse_MixedLineEndings(t *testing.T) {
	t.Run("CRLF and bare CR together are refused", func(t *testing.T) {
		_, err := parseText("a@b.co,Al\r\nb@b.co,Bo\rc@b.co,Cy\r\n")
		if !errors.Is(err, ErrInvalidFile) || !strings.Contains(err.Error(), "the file mixes line endings") {
			t.Errorf("error %v, want a mixed-line-endings refusal", err)
		}
	})
	t.Run("CR-only rows with a line feed inside quotes parse", func(t *testing.T) {
		got, err := parseText("a@b.co,Al\rb@b.co,Bo\rc@b.co,\"Cy\nD\"\r")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		want := []summary{
			created(1, "a@b.co", "Al", user.RoleUser),
			created(2, "b@b.co", "Bo", user.RoleUser),
			created(3, "c@b.co", "Cy\nD", user.RoleUser),
		}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("a header and a quoted line feed in CR-only rows parse", func(t *testing.T) {
		got, err := parseText("email,name\ra@b.co,\"Al\nBig\"\rb@b.co,Bo\r")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		want := []summary{
			created(2, "a@b.co", "Al\nBig", user.RoleUser),
			created(4, "b@b.co", "Bo", user.RoleUser),
		}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
}

// TestParse_EmptyRecordsAndBOMs: rows with only delimiters do not decide the
// delimiter, and a byte order mark after blank lines is still a byte order mark.
func TestParse_EmptyRecordsAndBOMs(t *testing.T) {
	t.Run("an all-empty row before the data does not decide the delimiter", func(t *testing.T) {
		got, err := parseText(",,\na@example.com;Lee, Bo;user\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Delimiter != ';' {
			t.Errorf("Delimiter = %q, want ';'", got.Delimiter)
		}
		want := []summary{created(2, "a@example.com", "Lee, Bo", user.RoleUser)}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("a byte order mark after a blank line starts a header", func(t *testing.T) {
		got, err := parseText("\n\uFEFFemail;display_name\na@example.com;Ann\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if !got.Header || got.Delimiter != ';' {
			t.Errorf("Header = %v, Delimiter = %q, want a ';' header", got.Header, got.Delimiter)
		}
		want := []summary{created(3, "a@example.com", "Ann", user.RoleUser)}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
	t.Run("a byte order mark on a sep= line", func(t *testing.T) {
		got, err := parseText("\n\uFEFFsep=;\nemail;display_name\na@example.com;Ann\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if got.Delimiter != ';' {
			t.Errorf("Delimiter = %q, want ';'", got.Delimiter)
		}
		want := []summary{created(4, "a@example.com", "Ann", user.RoleUser)}
		if rows := summarise(got.Rows); !reflect.DeepEqual(rows, want) {
			t.Errorf("rows\n got %+v\nwant %+v", rows, want)
		}
	})
}

// TestValidateRow_BadDefaultRole: an invalid default refuses every row, so no
// row can come out created with a role other than requester or staff.
func TestValidateRow_BadDefaultRole(t *testing.T) {
	for _, def := range []user.Role{user.RoleAdmin, user.Role(""), user.Role("boss")} {
		for _, role := range []string{"", "user", "staff", "admin"} {
			got := ValidateRow("a@b.co", "Al", role, def, nil)
			if got.Result != ResultError || got.Code != ReasonBadDefaultRole {
				t.Errorf("default %q, role %q: row %+v, want a bad_default_role refusal", def, role, got)
			}
			if got.Role != "" {
				t.Errorf("default %q, role %q: Role = %q, want empty", def, role, got.Role)
			}
			if got.Reason != "the default role must be requester or staff" {
				t.Errorf("default %q: Reason = %q", def, got.Reason)
			}
		}
	}
}

// TestValidateRow_Mutants pins the edges a rule can silently lose: the
// fixed reason text, control characters in a stored copy, the length cap running
// before the column count, and trimming the role text.
func TestValidateRow_Mutants(t *testing.T) {
	t.Run("a 100-rune invalid address is stored clipped and not quoted", func(t *testing.T) {
		got := ValidateRow(strings.Repeat("é", 100), "Al", "user", user.RoleUser, nil)
		if want := "not an email address"; got.Reason != want || got.Email != strings.Repeat("é", 64) {
			t.Errorf("Reason = %q, want %q", got.Reason, want)
		}
	})
	t.Run("control characters in a stored copy are replaced", func(t *testing.T) {
		got := ValidateRow("a\x01b@x", "Al", "user", user.RoleUser, nil)
		if got.Email != "a�b@x" {
			t.Errorf("Email = %q, want the control character replaced", got.Email)
		}
		if strings.Contains(got.Reason, "\x01") {
			t.Errorf("Reason %q holds the control character", got.Reason)
		}
	})
	t.Run("a headerless four-cell row with a 2,000-byte cell is field_too_long within 64 runes", func(t *testing.T) {
		got, err := parseText("a@example.com,Ann,user," + strings.Repeat("n", 2000) + "\n")
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		r := got.Rows[0]
		if r.Code != ReasonFieldTooLong {
			t.Fatalf("Code = %q, want field_too_long", r.Code)
		}
		if n := len([]rune(r.Email)); n > 64 {
			t.Errorf("Email holds %d runes, want at most 64", n)
		}
		if n := len([]rune(r.DisplayName)); n > 64 {
			t.Errorf("DisplayName holds %d runes, want at most 64", n)
		}
	})
	t.Run("a role with surrounding spaces is trimmed", func(t *testing.T) {
		got := ValidateRow("a@b.co", "Al", " staff ", user.RoleUser, nil)
		if got.Result != ResultCreated || got.Role != user.RoleStaff {
			t.Errorf("row %+v, want created as staff", got)
		}
	})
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
		{"role_unknown", header + "a@example.com,Ann,boss\n", nil, "unknown role (use requester or staff)"},
		{"invalid_email", header + "not-an-address,Ann,user\n", nil, "not an email address"},
		{"domain_not_allowed", header + "a@other.org,Ann,user\n", []string{"example.com"}, "the email domain is not on the list of allowed domains"},
		{"display_name_required", header + "a@example.com,,user\n", nil, "display name is required"},
		{"display_name_too_long", header + "a@example.com," + strings.Repeat("x", 201) + ",user\n", nil, "display name is longer than 200 characters"},
		{"duplicate", header + "a@example.com,Ann,user\na@example.com,Ann,user\n", nil, "the same address as line 2"},
		{"columns", "a@example.com\n", nil, "expected email, display name and optionally role"},
		{"field_too_long", header + "a@example.com,Ann," + strings.Repeat("r", 1025) + "\n", nil, "a cell is longer than 1,024 bytes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tc.in), user.RoleUser, tc.domains)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(got.Rows) == 0 {
				t.Fatalf("no rows parsed, so there is no reason to check")
			}
			last := got.Rows[len(got.Rows)-1]
			if last.Reason != tc.want {
				t.Errorf("Reason = %q, want %q", last.Reason, tc.want)
			}
		})
	}
}

// Byte order marks before the first content are dropped in one pass, however
// they are spread over lines. Cutting them out one line at a time copied the file
// once a line, which for a 1 MiB file of them is about 100 GiB, so the bytes
// allocated are what tell the two apart.
func TestSeparator_LeadingBOMLinesAreDroppedInOnePass(t *testing.T) {
	const line = "\uFEFF\n"
	for name, lead := range map[string]string{
		"a mark a line":         "\n" + strings.Repeat(line, (MaxFileBytes-100)/len(line)),
		"one run of marks":      "\n" + strings.Repeat("\uFEFF", (MaxFileBytes-100)/3) + "\n",
		"marks and blank lines": strings.Repeat("\n\uFEFF\uFEFF\n \t\n\uFEFF \n", 20000),
		"marks before spaces":   strings.Repeat("\uFEFF \n\uFEFF\t\n", 40000),
	} {
		t.Run(name, func(t *testing.T) {
			in := []byte(lead + "a@example.com;Ann\n")
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			got := dropLeadingBOMs(in)
			runtime.ReadMemStats(&after)
			if spent := after.TotalAlloc - before.TotalAlloc; spent > 4*uint64(len(in)) {
				t.Fatalf("allocated %d bytes for a %d byte file", spent, len(in))
			}
			if bytes.Count(got, []byte("\n")) != bytes.Count(in, []byte("\n")) {
				t.Fatal("a line was lost, so rows would change their numbers")
			}
			parsed, err := Parse(bytes.NewReader(in), user.RoleUser, nil)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if len(parsed.Rows) != 1 || parsed.Rows[0].Result != ResultCreated || parsed.Delimiter != ';' ||
				parsed.Rows[0].Line != bytes.Count([]byte(lead), []byte("\n"))+1 {
				t.Fatalf("parsed = %+v", parsed)
			}
		})
	}
}

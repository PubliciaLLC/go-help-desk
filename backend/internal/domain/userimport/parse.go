// Package userimport reads a CSV file of accounts to create and reports, row by
// row, what would happen to each. It is pure: no database, no HTTP, no
// password. Whether an address already has an account is decided later, by
// the caller, against the database.
package userimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Limits on one file. The HTTP layer applies the same byte cap to the body.
const (
	MaxFileBytes        = 256 << 10
	MaxRows             = 1000
	MaxDisplayNameRunes = 200
)

// ErrInvalidFile marks a refusal of the whole file. Nothing in a refused file
// is read as a row.
var ErrInvalidFile = errors.New("invalid file")

// Result is what would happen to a row. The caller adds "exists" after it has
// looked the address up.
type Result string

const (
	ResultCreated Result = "created"
	ResultError   Result = "error"
)

// ReasonCode says why a row is refused. The values are the import's wire
// vocabulary.
type ReasonCode string

const (
	ReasonColumns             ReasonCode = "columns"
	ReasonRoleAdmin           ReasonCode = "role_admin"
	ReasonRoleUnknown         ReasonCode = "role_unknown"
	ReasonInvalidEmail        ReasonCode = "invalid_email"
	ReasonDuplicate           ReasonCode = "duplicate"
	ReasonDomainNotAllowed    ReasonCode = "domain_not_allowed"
	ReasonDisplayNameRequired ReasonCode = "display_name_required"
	ReasonDisplayNameInvalid  ReasonCode = "display_name_invalid"
	ReasonDisplayNameTooLong  ReasonCode = "display_name_too_long"
)

// Row is one data line of the file.
type Row struct {
	Line        int       // the line the row starts on; stable across previews
	Email       string    // lower-cased once it is a valid address, otherwise as typed
	DisplayName string    // trimmed
	Role        user.Role // resolved; empty when the role itself is refused
	Result      Result
	Code        ReasonCode // empty when Result is ResultCreated
	Reason      string     // the text shown beside Code
}

// Parsed is a file that passed its file-level checks.
type Parsed struct {
	Delimiter rune
	Header    bool
	Rows      []Row
}

// Parse reads a file. A blank role takes defaultRole, which must be requester
// or staff: an administrator is never imported. An empty allowedDomains list
// admits any domain. A file-level problem returns an error wrapping
// ErrInvalidFile and no rows.
func Parse(r io.Reader, defaultRole user.Role, allowedDomains []string) (Parsed, error) {
	if defaultRole != user.RoleUser && defaultRole != user.RoleStaff {
		return Parsed{}, fmt.Errorf("default role must be requester or staff, not %q", defaultRole)
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return Parsed{}, fmt.Errorf("reading file: %w", err)
	}
	if len(data) > MaxFileBytes {
		return Parsed{}, fileErr("the file is larger than 256 KiB")
	}
	data, err = plainText(data)
	if err != nil {
		return Parsed{}, err
	}
	delim := delimiter(data)
	recs, err := records(data, delim)
	if err != nil {
		return Parsed{}, err
	}
	lay, err := layoutOf(recs)
	if err != nil {
		return Parsed{}, err
	}
	body := recs
	if lay.header {
		body = recs[1:]
	}
	if len(body) > MaxRows {
		return Parsed{}, fileErr("the file has more than 1,000 rows; split it")
	}
	return Parsed{Delimiter: delim, Header: lay.header, Rows: rowsOf(body, lay, defaultRole, allowedDomains)}, nil
}

func fileErr(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidFile, reason)
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// plainText refuses UTF-16 and anything that is not UTF-8 text, and strips a
// UTF-8 byte order mark. The UTF-16 check comes first: its bytes hold NULs.
func plainText(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return nil, fileErr("the file is UTF-16; save the file as UTF-8")
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, fileErr("the file is not UTF-8 text")
	}
	return data, nil
}

// delimiter reads the first non-blank line, outside double quotes. A semicolon
// with no comma there means semicolons; anything else means commas.
func delimiter(data []byte) rune {
	var commas, semis int
	inQuotes := false
	for _, c := range firstContentLine(data) {
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if inQuotes {
			continue
		}
		switch c {
		case ',':
			commas++
		case ';':
			semis++
		}
	}
	if semis > 0 && commas == 0 {
		return ';'
	}
	return ','
}

func firstContentLine(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			return line
		}
	}
	return ""
}

// record is one non-blank line of the file: its cells, trimmed, and the line
// it starts on.
type record struct {
	line  int
	cells []string
}

// records reads every non-blank record. A malformed quote is a file-level
// refusal that names the line.
func records(data []byte, delim rune) ([]record, error) {
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	var out []record
	for {
		cells, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, fileErr(fmt.Sprintf("not valid CSV at line %d: %v", pe.Line, pe.Err))
			}
			return nil, fmt.Errorf("reading CSV: %w", err)
		}
		line, _ := cr.FieldPos(0)
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if blank(cells) {
			continue
		}
		out = append(out, record{line: line, cells: cells})
	}
}

func blank(cells []string) bool {
	for _, c := range cells {
		if c != "" {
			return false
		}
	}
	return true
}

// layout says which cell holds each field, and how many cells a row may have.
// A column index of -1 means the file has no such column.
type layout struct {
	header             bool
	email, name, role  int
	minCells, maxCells int
}

func headerless() layout {
	return layout{email: 0, name: 1, role: 2, minCells: 2, maxCells: 3}
}

// headerNames maps a normalised header cell to the field it names.
var headerNames = map[string]string{
	"email":         "email",
	"e_mail":        "email",
	"email_address": "email",
	"display_name":  "display_name",
	"name":          "display_name",
	"full_name":     "display_name",
	"role":          "role",
}

// normal makes a header cell comparable: lower case, and each run of spaces,
// hyphens or underscores becomes one underscore.
func normal(s string) string {
	var b strings.Builder
	sep := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if r == ' ' || r == '-' || r == '_' {
			if !sep {
				b.WriteByte('_')
			}
			sep = true
			continue
		}
		sep = false
		b.WriteRune(r)
	}
	return b.String()
}

// layoutOf decides whether the first record is a header. A header is a first
// record whose every non-blank cell is a known name, in any order. Without one,
// the order is email, display name, optional role.
func layoutOf(recs []record) (layout, error) {
	if len(recs) == 0 {
		return headerless(), nil
	}
	first := recs[0].cells
	for _, c := range first {
		if normal(c) == "password" {
			return layout{}, fileErr("passwords are not imported; every account gets a generated password or none")
		}
	}
	for _, c := range first {
		if c == "" {
			continue
		}
		if _, ok := headerNames[normal(c)]; !ok {
			return headerless(), nil
		}
	}
	lay := layout{header: true, email: -1, name: -1, role: -1, maxCells: len(first)}
	seen := map[string]bool{}
	for i, c := range first {
		if c == "" {
			continue
		}
		key := headerNames[normal(c)]
		if seen[key] {
			return layout{}, fileErr(fmt.Sprintf("column %q appears twice", c))
		}
		seen[key] = true
		switch key {
		case "email":
			lay.email = i
		case "display_name":
			lay.name = i
		case "role":
			lay.role = i
		}
	}
	if lay.email < 0 {
		return layout{}, fileErr("the file has no email column")
	}
	if lay.name < 0 {
		return layout{}, fileErr("the file has no display name column")
	}
	return lay, nil
}

// rowsOf checks each data record in order. A row that would be created claims
// its address, and a later row with the same address (in any capitals) is
// refused as a duplicate. A refused row claims nothing.
func rowsOf(body []record, lay layout, def user.Role, domains []string) []Row {
	var rows []Row
	claimed := map[string]int{} // address -> line of the first row that would create it
	for _, rec := range body {
		row := check(rec, lay, def, domains)
		if row.Result == ResultCreated {
			if first, ok := claimed[row.Email]; ok {
				row = refuse(row, ReasonDuplicate, fmt.Sprintf("the same address as line %d", first))
			} else {
				claimed[row.Email] = row.Line
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// check applies the row rules in the order the import reports them: columns,
// role, address, domain list, display name.
func check(rec record, lay layout, def user.Role, domains []string) Row {
	cells := rec.cells
	row := Row{Line: rec.line, Email: cell(cells, lay.email), DisplayName: cell(cells, lay.name)}
	if len(cells) < lay.minCells || len(cells) > lay.maxCells {
		return refuse(row, ReasonColumns, "expected email, display name and optionally role")
	}
	role, code, why := roleOf(cell(cells, lay.role), def)
	if code != "" {
		return refuse(row, code, why)
	}
	row.Role = role
	addr, err := user.ValidateEmail(row.Email)
	if err != nil {
		return refuse(row, ReasonInvalidEmail, detail(err))
	}
	row.Email = addr
	if !user.IsEmailDomainAllowed(addr, domains) {
		return refuse(row, ReasonDomainNotAllowed, "the email domain is not on the list of allowed domains")
	}
	if code, why := checkName(row.DisplayName); code != "" {
		return refuse(row, code, why)
	}
	row.Result = ResultCreated
	return row
}

// roleOf resolves a trimmed role cell. A blank cell takes the default.
func roleOf(raw string, def user.Role) (user.Role, ReasonCode, string) {
	switch strings.ToLower(raw) {
	case "":
		return def, "", ""
	case "requester", "user":
		return user.RoleUser, "", ""
	case "staff":
		return user.RoleStaff, "", ""
	case "admin", "administrator":
		return "", ReasonRoleAdmin, "administrators are created one at a time"
	}
	return "", ReasonRoleUnknown, fmt.Sprintf("unknown role '%s' (use requester or staff)", raw)
}

// checkName applies the New user form's display-name rules, then the import's
// length limit. A NUL or invalid UTF-8 never gets this far: plainText refuses
// the whole file first, so ReasonDisplayNameInvalid is a second line of defence.
func checkName(name string) (ReasonCode, string) {
	if name == "" {
		return ReasonDisplayNameRequired, "display name is required"
	}
	if _, err := user.ValidateDisplayName(name); err != nil {
		return ReasonDisplayNameInvalid, detail(err)
	}
	if utf8.RuneCountInString(name) > MaxDisplayNameRunes {
		return ReasonDisplayNameTooLong, fmt.Sprintf("display name is longer than %d characters", MaxDisplayNameRunes)
	}
	return "", ""
}

func refuse(r Row, code ReasonCode, why string) Row {
	r.Result = ResultError
	r.Code = code
	r.Reason = why
	return r
}

func cell(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return cells[i]
}

// detail is a user validation message without its class prefix.
func detail(err error) string {
	return strings.TrimPrefix(err.Error(), user.ErrValidation.Error()+": ")
}

// Package userimport reads a CSV file of accounts to create and reports, row by
// row, what would happen to each. It is pure: no database, no HTTP, no
// password. Whether an address already has an account is decided later, by
// the caller, against the database.
//
// Duplicate addresses: a row that would be created claims its address (in any
// capitals), and a later row with that address is refused as a duplicate. A
// refused row claims nothing. This replaces "first occurrence wins": a first
// row that is refused for another reason does not block a later valid one.
//
// Whole-file refusals: a NUL byte or invalid UTF-8 refuses the file, as does a
// UTF-16 byte order mark. Nothing reaches the row rules, so
// ReasonDisplayNameInvalid cannot come out of Parse; it stays in the
// vocabulary as a second line of defence for callers of ValidateRow.
//
// A row's Reason is a fixed message (with a line number for a duplicate): it
// never repeats the address, name or role that was typed. Email and DisplayName hold what was typed, up to the stored-copy rules
// (64 runes for a refused row; the full value for a created one). A value typed
// into column one or two, a password in the email column say, is therefore
// shown to the administrator who uploaded the file: that is inherent in a
// preview. An unsplit line that holds a delimiter stores no value. A password,
// secret or token named in a first row with no valid address refuses the file.
//
// Line endings: a bare carriage return outside quotes ends a row. A file with
// those and with line feeds outside quotes is refused; line feeds inside quotes
// are data.
//
// A delimiter is read from the first record that has something in it, so a row
// of empty cells does not decide it. An Excel sep=, or sep=; line names the
// delimiter. sep=;;; is not a sep line: it is data, and its row is refused.
package userimport

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Limits on one file and one cell. The HTTP layer applies the same byte cap to
// the body. There is no limit on rows.
const (
	MaxFileBytes        = 1 << 20
	MaxDisplayNameRunes = 200
	MaxCellBytes        = 1024
)

// storeRunes is the most kept of a cell in a stored copy for display.
const storeRunes = 64

const fieldTooLongReason = "a cell is longer than 1,024 bytes"

// ErrInvalidFile marks a refusal of the whole file. Nothing in a refused file
// is read as a row.
var ErrInvalidFile = errors.New("invalid file")

// ErrBadDefaultRole marks a default role other than requester or staff. It is
// a caller error, not a file error.
var ErrBadDefaultRole = errors.New("bad default role")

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
	ReasonFieldTooLong        ReasonCode = "field_too_long"
	ReasonRoleAdmin           ReasonCode = "role_admin"
	ReasonRoleUnknown         ReasonCode = "role_unknown"
	ReasonInvalidEmail        ReasonCode = "invalid_email"
	ReasonDuplicate           ReasonCode = "duplicate"
	ReasonDomainNotAllowed    ReasonCode = "domain_not_allowed"
	ReasonDisplayNameRequired ReasonCode = "display_name_required"
	ReasonDisplayNameInvalid  ReasonCode = "display_name_invalid"
	ReasonDisplayNameTooLong  ReasonCode = "display_name_too_long"
	ReasonBadDefaultRole      ReasonCode = "bad_default_role"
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

// Parsed is a file that passed its file-level checks. Rows is never nil.
type Parsed struct {
	Delimiter rune
	Header    bool
	Rows      []Row
}

// Parse reads a file. A blank role takes defaultRole, which must be requester
// or staff: an administrator is never imported. An empty allowedDomains list
// admits any domain. A file-level problem returns an error wrapping
// ErrInvalidFile and no rows; a bad default role returns one wrapping
// ErrBadDefaultRole.
func Parse(r io.Reader, defaultRole user.Role, allowedDomains []string) (Parsed, error) {
	if err := checkDefault(defaultRole); err != nil {
		return noRows(err)
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return noRows(fmt.Errorf("reading file: %w", err))
	}
	if len(data) > MaxFileBytes {
		return noRows(fileErr("the file is larger than 1 MiB"))
	}
	data, err = plainText(data)
	if err != nil {
		return noRows(err)
	}
	delim, text := separator(data)
	recs, err := records(text, delim)
	if err != nil {
		return noRows(err)
	}
	lay, err := layoutOf(recs)
	if err != nil {
		return noRows(err)
	}
	body := recs
	if lay.header {
		body = recs[1:]
	}
	if len(body) == 0 {
		return noRows(fileErr("the file has no rows"))
	}
	return Parsed{Delimiter: delim, Header: lay.header, Rows: rowsOf(body, lay, defaultRole, allowedDomains)}, nil
}

// ValidateRow applies the row rules to one row's values. Parse calls it for
// every row, and preview and confirm both parse the file, so they answer the
// same way. roleText is the role as typed; blank takes defaultRole. A
// defaultRole other than requester or staff refuses the row (ReasonBadDefaultRole),
// so no row comes out created with any other role. The returned Row has no Line.
func ValidateRow(email, displayName, roleText string, defaultRole user.Role, allowedDomains []string) Row {
	row := Row{Email: strings.TrimSpace(email), DisplayName: strings.TrimSpace(displayName)}
	if checkDefault(defaultRole) != nil {
		return refuse(row, ReasonBadDefaultRole, "the default role must be requester or staff")
	}
	roleText = strings.TrimSpace(roleText)
	if len(row.Email) > MaxCellBytes || len(row.DisplayName) > MaxCellBytes || len(roleText) > MaxCellBytes {
		row.Email, row.DisplayName = clip(row.Email, storeRunes), clip(row.DisplayName, storeRunes)
		return refuse(row, ReasonFieldTooLong, fieldTooLongReason)
	}
	role, code, why := roleOf(roleText, defaultRole)
	if code != "" {
		return refuse(row, code, why)
	}
	row.Role = role
	addr, err := user.ValidateEmail(row.Email)
	if err != nil {
		return refuse(row, ReasonInvalidEmail, invalidEmailReason(row.Email))
	}
	row.Email = addr
	if !user.IsEmailDomainAllowed(addr, allowedDomains) {
		return refuse(row, ReasonDomainNotAllowed, "the email domain is not on the list of allowed domains")
	}
	if code, why := checkName(row.DisplayName); code != "" {
		return refuse(row, code, why)
	}
	row.Result = ResultCreated
	return row
}

func noRows(err error) (Parsed, error) {
	return Parsed{Rows: []Row{}}, err
}

func checkDefault(def user.Role) error {
	if def != user.RoleUser && def != user.RoleStaff {
		return fmt.Errorf("%w: requester or staff only", ErrBadDefaultRole)
	}
	return nil
}

func fileErr(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidFile, reason)
}

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// plainText refuses UTF-16 and anything that is not UTF-8 text. It strips every
// leading UTF-8 byte order mark and makes the line endings one kind. The UTF-16
// check comes first: its bytes hold NULs.
func plainText(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, []byte{0xFF, 0xFE}) || bytes.HasPrefix(data, []byte{0xFE, 0xFF}) {
		return nil, fileErr("the file is UTF-16; save the file as UTF-8")
	}
	for bytes.HasPrefix(data, utf8BOM) {
		data = data[len(utf8BOM):]
	}
	data, err := lineEndings(data)
	if err != nil {
		return nil, err
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, fileErr("the file is not UTF-8 text")
	}
	return data, nil
}

// lineEndings converts a bare carriage return outside quotes (one not followed
// by a line feed) into a line feed. A file with those and with line feeds
// outside quotes mixes two kinds of ending and is refused. Line feeds and
// carriage returns inside quotes are data and are left alone.
func lineEndings(data []byte) ([]byte, error) {
	bare, lf := 0, 0
	inQuotes := false
	for i, c := range data {
		switch {
		case c == '"':
			inQuotes = !inQuotes
		case inQuotes:
		case c == '\n':
			lf++
		case c == '\r' && !followedByLF(data, i):
			bare++
		}
	}
	if bare == 0 {
		return data, nil
	}
	if lf > 0 {
		return nil, fileErr("the file mixes line endings; save it with one kind of line ending")
	}
	out := make([]byte, len(data))
	inQuotes = false
	for i, c := range data {
		switch {
		case c == '"':
			inQuotes = !inQuotes
		case !inQuotes && c == '\r' && !followedByLF(data, i):
			c = '\n'
		}
		out[i] = c
	}
	return out, nil
}

func followedByLF(data []byte, i int) bool {
	return i+1 < len(data) && data[i+1] == '\n'
}

// separator returns the delimiter and the text to read. An Excel sep=, or
// sep=; first line names the delimiter; that line is cut down to nothing, not
// removed, so the lines after it keep their numbers. Only those two spellings
// are sep= lines: sep=;;; is data, and its row is refused. Otherwise the
// delimiter is detected.
func separator(data []byte) (rune, []byte) {
	data = dropLeadingBOMs(data)
	if start, end, ok := firstLine(data); ok {
		switch strings.ToLower(strings.TrimSpace(string(data[start:end]))) {
		case "sep=,":
			return ',', cut(data, start, end)
		case "sep=;":
			return ';', cut(data, start, end)
		}
	}
	return detect(data), data
}

// dropLeadingBOMs removes the byte order marks that start a line, up to the
// first line with something else on it. A mark there is a mark, wherever the
// blank lines before it are; the line feeds stay, so lines keep their numbers.
// One pass and at most one copy: a file can hold a mark on every line, and
// copying it once a mark, or once a line, is quadratic.
func dropLeadingBOMs(data []byte) []byte {
	var out []byte // nil until there is a mark to leave out
	kept := 0      // data before this is in out, or was a mark
	for at := 0; at < len(data); {
		end := len(data)
		if i := bytes.IndexByte(data[at:], '\n'); i >= 0 {
			end = at + i + 1
		}
		text := at
		for bytes.HasPrefix(data[text:end], utf8BOM) {
			text += len(utf8BOM)
		}
		if text > at {
			if out == nil {
				out = make([]byte, 0, len(data))
			}
			out = append(out, data[kept:at]...)
			kept = text
		}
		if len(bytes.TrimSpace(data[text:end])) > 0 {
			break
		}
		at = end
	}
	if out == nil {
		return data
	}
	return append(out, data[kept:]...)
}

// cut removes data[start:end], keeping everything else, including the line
// feed that ends the line.
func cut(data []byte, start, end int) []byte {
	out := append([]byte{}, data[:start]...)
	return append(out, data[end:]...)
}

// firstLine returns the bounds of the first line with something on it, without
// its line feed.
func firstLine(data []byte) (int, int, bool) {
	for start := 0; start < len(data); {
		end, next := len(data), len(data)
		if i := bytes.IndexByte(data[start:], '\n'); i >= 0 {
			end = start + i
			next = end + 1
		}
		if len(bytes.TrimSpace(data[start:end])) > 0 {
			return start, end, true
		}
		start = next
	}
	return 0, 0, false
}

// firstRecord returns the first record that has something besides delimiters
// in it, as CSV reads it: from its first line to the line feed that is not
// inside quotes.
func firstRecord(data []byte) string {
	for {
		start, _, ok := firstLine(data)
		if !ok {
			return ""
		}
		end := recordEnd(data, start)
		rec := string(data[start:end])
		if strings.Trim(rec, ", ;\t\r") != "" {
			return rec
		}
		if end >= len(data) {
			return ""
		}
		data = data[end+1:]
	}
}

// recordEnd is the index of the line feed that ends the record starting at
// start, or the length of data if there is none.
func recordEnd(data []byte, start int) int {
	inQuotes := false
	for k := start; k < len(data); k++ {
		switch c := data[k]; {
		case c == '"':
			inQuotes = !inQuotes
		case c == '\n' && !inQuotes:
			return k
		}
	}
	return len(data)
}

// unquoted reports where d first occurs in rec outside double quotes, and how
// many times it does.
func unquoted(rec string, d byte) (first, count int) {
	first = -1
	inQuotes := false
	for i := 0; i < len(rec); i++ {
		c := rec[i]
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && c == d {
			if first < 0 {
				first = i
			}
			count++
		}
	}
	return first, count
}

// detect picks the delimiter of the first record. Only one of comma and
// semicolon outside quotes: that one. Both: the one whose first cell is a valid
// address, if exactly one is. Otherwise, a comma.
func detect(data []byte) rune {
	rec := firstRecord(data)
	var cands []byte
	for _, d := range []byte{',', ';'} {
		if _, n := unquoted(rec, d); n > 0 {
			cands = append(cands, d)
		}
	}
	if len(cands) == 1 {
		return rune(cands[0])
	}
	if len(cands) == 2 {
		var valid []byte
		for _, d := range cands {
			first, _ := unquoted(rec, d)
			cell := strings.Trim(strings.TrimSpace(rec[:first]), `"`)
			if _, err := user.ValidateEmail(cell); err == nil {
				valid = append(valid, d)
			}
		}
		if len(valid) == 1 {
			return rune(valid[0])
		}
	}
	return ','
}

// record is one non-blank record of the file: its cells, trimmed, and the line
// it starts on.
type record struct {
	line  int
	cells []string
}

// records reads every non-blank record. A malformed quote is a file-level
// refusal naming the line the record starts on.
func records(text []byte, delim rune) ([]record, error) {
	cr := csv.NewReader(bytes.NewReader(text))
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
				line := pe.StartLine
				if line == 0 {
					line = pe.Line
				}
				return nil, fileErr(fmt.Sprintf("not valid CSV at line %d: %v", line, pe.Err))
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

// blank reports a record with nothing in it. A record of separators only is
// blank whichever delimiter the file uses: ",," is blank in a semicolon file too.
func blank(cells []string) bool {
	return strings.Trim(strings.Join(cells, ""), ", ;\t\r") == ""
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

// secretSubstrings name a credential column when they appear anywhere in a
// cell, in any case.
var secretSubstrings = []string{"pass", "pwd", "secret", "token", "credential"}

// secretWords name a credential column only as a whole word: "pw" and "pin" are
// too short to look for inside other words.
var secretWords = []string{"pw", "pin"}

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

// namesSecret reports whether a cell names a credential column.
func namesSecret(cell string) bool {
	lower := strings.ToLower(cell)
	for _, s := range secretSubstrings {
		if strings.Contains(lower, s) {
			return true
		}
	}
	words := strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for _, w := range words {
		for _, s := range secretWords {
			if w == s {
				return true
			}
		}
	}
	return false
}

// anyAddress reports whether one of the cells is a valid address.
func anyAddress(cells []string) bool {
	for _, c := range cells {
		if _, err := user.ValidateEmail(c); err == nil {
			return true
		}
	}
	return false
}

// layoutOf decides whether the first record is a header. A header is a first
// record whose every non-blank cell is a known name, in any order. Without one,
// the order is email, display name, optional role. A first record with no valid
// address in it looks like a header, so a credential name there refuses the
// file; a first record with an address is data and its cells are not names.
func layoutOf(recs []record) (layout, error) {
	if len(recs) == 0 {
		return headerless(), nil
	}
	first := recs[0].cells
	if !anyAddress(first) {
		for _, c := range first {
			if namesSecret(c) {
				return layout{}, fileErr("the first row has no valid address and looks like a header with a password column; passwords are never imported")
			}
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
	firstCell := map[string]string{}
	for i, c := range first {
		if c == "" {
			continue
		}
		key := headerNames[normal(c)]
		if prev, dup := firstCell[key]; dup {
			return layout{}, fileErr(fmt.Sprintf("columns %q and %q are the same field", clip(prev, storeRunes), clip(c, storeRunes)))
		}
		firstCell[key] = c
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
// its address, and a later row with the same address is refused as a duplicate.
// A refused row claims nothing.
func rowsOf(body []record, lay layout, def user.Role, domains []string) []Row {
	rows := make([]Row, 0, len(body))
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

// check applies the file's column layout to one record, then the row rules. A
// cell over MaxCellBytes is checked first, whatever column it is in, so no
// unbounded value is stored.
func check(rec record, lay layout, def user.Role, domains []string) Row {
	cells := rec.cells
	emailCell, nameCell := cell(cells, lay.email), cell(cells, lay.name)
	for _, c := range cells {
		if len(c) > MaxCellBytes {
			return refuse(Row{Line: rec.line, Email: clip(emailCell, storeRunes), DisplayName: clip(nameCell, storeRunes)},
				ReasonFieldTooLong, fieldTooLongReason)
		}
	}
	if len(cells) < lay.minCells || len(cells) > lay.maxCells {
		row := Row{Line: rec.line, Email: emailCell, DisplayName: nameCell}
		if len(cells) == 1 && strings.ContainsAny(cells[0], ",;\t|") {
			// An unsplit line: the file's real delimiter may have put a password
			// in it. Store no part of it.
			row.Email, row.DisplayName = "", ""
		}
		return refuse(row, ReasonColumns, "expected email, display name and optionally role")
	}
	row := ValidateRow(emailCell, nameCell, cell(cells, lay.role), def, domains)
	row.Line = rec.line
	return row
}

// roleOf resolves a trimmed role cell. A blank cell takes the default. A refusal
// never names the value.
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
	return "", ReasonRoleUnknown, "unknown role (use requester or staff)"
}

// checkName applies the New user form's display-name rules, then the import's
// length limit.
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

// invalidEmailReason says why without repeating what was typed.
func invalidEmailReason(email string) string {
	if email == "" {
		return "email is required"
	}
	return "not an email address"
}

// refuse marks a row refused. The stored copies are clipped, so a refused row
// never carries a whole cell.
func refuse(r Row, code ReasonCode, why string) Row {
	r.Email = clip(r.Email, storeRunes)
	r.DisplayName = clip(r.DisplayName, storeRunes)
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

// clip keeps at most n runes of s, with control characters replaced, so a value
// can be stored or quoted without carrying its bulk or its layout.
func clip(s string, n int) string {
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count == n {
			break
		}
		if unicode.IsControl(r) {
			r = '�'
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// detail is a user validation message without its class prefix.
func detail(err error) string {
	return strings.TrimPrefix(err.Error(), user.ErrValidation.Error()+": ")
}

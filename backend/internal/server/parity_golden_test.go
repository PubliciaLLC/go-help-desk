package server_test

import (
	"encoding/json"
	goflag "flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The golden file and what goes in it (DESIGN H5.2): one row for every route or
// tool, caller and profile, naming the class of the answer and the keys of the
// body. The classifier, the key extractor and the file's reader and writer are
// here and need no database; parity_harness_pure_test.go holds them to what the
// contract says.

// updateParity is the regenerate switch (DESIGN H5.4):
//
//	TEST_DATABASE_URL=... go test ./internal/server -run 'TestParity' -update-parity
var updateParity = goflag.Bool("update-parity", false, "rewrite the parity goldens from what the server answers")

// parityRow is one line of a golden. Route is a RouteCaps key (or, in mcp.golden,
// a tool with its variant), Caller a caller id, Profile "base" or a profile name,
// Class what parityClassify says, Keys what parityKeys says.
type parityRow struct {
	Route, Caller, Profile, Class, Keys string
}

// line is the row as the file spells it: five fields, tab-separated.
func (r parityRow) line() string {
	return strings.Join([]string{r.Route, r.Caller, r.Profile, r.Class, r.Keys}, "\t")
}

// id is what makes two rows the same row: the cell of the matrix, not its answer.
func (r parityRow) id() string {
	return strings.Join([]string{r.Route, r.Caller, r.Profile}, "\t")
}

// parityClassify is the class of a REST answer, in the spelling of H5.2 as R.16
// amends it: 2xx, 3xx, 400:<code>, 401:<code>, 403:<code>, 404:<code>, 405:<code>, 409:<code>, 413,
// 415, 422:<code>, 429, 5xx. 404 carries its code because the router's
// no_such_route and a named-but-absent not_found mean different things. ok is
// false for an answer the contract has no class for (a status it does not list,
// or a refusal whose body is not the error envelope): the class then ends in
// "?" and the matrix fails on it rather than record a guess.
//
// 401 carries its code (R.16, the ruling R.15 recommended): the router's
// unauthorized and a sign-in route's own invalid_credentials, invalid_mfa_code
// or invalid_client are two answers, and a regression from one to the other must
// show in the golden's diff. parityStatusClass gives the plain "401" the leak
// guard reads.
//
// 3xx is not in H5.2's list; it is here because the OIDC and SAML login routes
// and GET /auth/verify-email may redirect (R.15 says whether they do).
func parityClassify(status int, body []byte) (class string, ok bool) {
	switch {
	case status >= 200 && status < 300:
		return "2xx", true
	case status >= 300 && status < 400:
		return "3xx", true
	case status >= 500 && status < 600:
		return "5xx", true
	}
	switch status {
	case 413, 415, 429:
		return strconv.Itoa(status), true
	case 400, 401, 403, 404, 405, 409, 422:
		if code := parityErrorCode(body); code != "" {
			return strconv.Itoa(status) + ":" + code, true
		}
	}
	return strconv.Itoa(status) + ":?", false
}

// parityErrorCode is the code of the API's error envelope, "" for a body that is
// not one.
func parityErrorCode(body []byte) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	return e.Error.Code
}

var parityUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// parityKeys is the keys of a body, to depth two: "-" for no body, "bytes" for
// one that is not JSON, otherwise every key path of a JSON object or list, sorted
// and joined by commas. Depth counts the names on the path, not the brackets of a
// list: a list of objects gives "[].id" and an object holding one gives
// "rows[].id". The untrusted_text wrapper is a leaf (MCP's answer wraps every
// string as {"untrusted_text": ...}) and is spelt with a tilde after its name
// ("subject~"), so that a string that loses its wrapper is a different row of the
// golden and not the same one (R.21, M30); a key that is an id is spelt "<id>", so
// a map keyed by ids is the same row on every run.
func parityKeys(contentType string, body []byte) string {
	if len(body) == 0 {
		return "-"
	}
	if !strings.HasPrefix(contentType, "application/json") {
		return "bytes"
	}
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return "bytes"
	}
	set := map[string]struct{}{}
	parityCollect(v, "", 0, set)
	if len(set) == 0 {
		return "-"
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// parityWrapped is whether an object is the untrusted-text wrapper and nothing else.
func parityWrapped(x map[string]any) bool {
	_, wrapped := x["untrusted_text"]
	return wrapped && len(x) == 1
}

func parityCollect(v any, path string, named int, set map[string]struct{}) {
	switch x := v.(type) {
	case map[string]any:
		if parityWrapped(x) {
			return
		}
		for k, val := range x {
			if parityUUID.MatchString(k) {
				k = "<id>"
			}
			p := k
			if path != "" {
				p = path + "." + k
			}
			if inner, ok := val.(map[string]any); ok && parityWrapped(inner) {
				set[p+"~"] = struct{}{}
				continue
			}
			set[p] = struct{}{}
			if named+1 < 2 {
				parityCollect(val, p, named+1, set)
			}
		}
	case []any:
		objects := false
		for _, el := range x {
			if obj, ok := el.(map[string]any); ok {
				objects = true
				if parityWrapped(obj) {
					set[path+"[]~"] = struct{}{} // a list of wrapped strings
					continue
				}
				parityCollect(el, path+"[]", named, set)
			}
		}
		if !objects && path == "" {
			set["[]"] = struct{}{}
		}
	}
}

// writeParityGolden writes rows to path sorted, one a line, atomically: the rows
// go to a temporary file beside it and are renamed over it, so an interrupted
// regenerate leaves the old golden and never half of a new one. A row that
// cannot be read back (a tab, a newline or nothing in a field) is refused before
// the file is touched.
func writeParityGolden(path string, rows []parityRow) error {
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		for _, f := range []string{r.Route, r.Caller, r.Profile, r.Class, r.Keys} {
			if f == "" || strings.ContainsAny(f, "\t\n\r") {
				return fmt.Errorf("parity row %q: field %q cannot be written to a golden", r.line(), f)
			}
		}
		lines = append(lines, r.line())
	}
	sort.Strings(lines)
	for i := 1; i < len(lines); i++ {
		if parityRowID(lines[i]) == parityRowID(lines[i-1]) {
			return fmt.Errorf("parity golden: two rows for %q", strings.ReplaceAll(parityRowID(lines[i]), "\t", " / "))
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".parity-*.tmp")
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	defer os.Remove(tmp.Name()) // a no-op once the rename has moved it
	if _, err := tmp.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		tmp.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	// CreateTemp makes a file only its owner reads; a golden is read by whoever runs
	// the tests (a container's uid on a bind mount), and git stores it 0644 anyway.
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// parityRowID is the first three fields of a golden line.
func parityRowID(line string) string {
	f := strings.SplitN(line, "\t", 4)
	if len(f) < 3 {
		return line
	}
	return strings.Join(f[:3], "\t")
}

// readParityGolden reads a golden. It refuses a line that is not five fields, a
// row that appears twice and a file that is not sorted: the file is generated, so
// anything else was edited by hand.
func readParityGolden(path string) ([]parityRow, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []parityRow
	prev := ""
	for i, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			return nil, fmt.Errorf("%s:%d: want 5 tab-separated fields, have %d", path, i+1, len(f))
		}
		if i > 0 && line <= prev {
			return nil, fmt.Errorf("%s:%d: rows are not sorted, or %q is there twice", path, i+1, parityRowID(line))
		}
		if i > 0 && parityRowID(line) == parityRowID(prev) {
			return nil, fmt.Errorf("%s:%d: two rows for %q", path, i+1, parityRowID(line))
		}
		prev = line
		rows = append(rows, parityRow{f[0], f[1], f[2], f[3], f[4]})
	}
	return rows, nil
}

// diffParityRows is what changed from want to got, one line a change, in a
// stable order: a row that answers differently, a row that is new, a row that is
// gone. It is what a failing golden check prints and what the PR lists.
func diffParityRows(want, got []parityRow) []string {
	w := map[string]parityRow{}
	for _, r := range want {
		w[r.id()] = r
	}
	g := map[string]parityRow{}
	for _, r := range got {
		g[r.id()] = r
	}
	var out []string
	for id, r := range g {
		old, ok := w[id]
		switch {
		case !ok:
			out = append(out, "+ "+r.line())
		case old != r:
			out = append(out, "~ "+strings.ReplaceAll(id, "\t", " ")+": "+old.Class+" ["+old.Keys+"] -> "+r.Class+" ["+r.Keys+"]")
		}
	}
	for id, r := range w {
		if _, ok := g[id]; !ok {
			out = append(out, "- "+r.line())
		}
	}
	sort.Strings(out)
	return out
}

// parityStatusClass is the class with a 401's code taken off: "401:unauthorized"
// is "401", every other class (an unclassifiable 401:? too) is itself. The leak guard and the Exceptions speak
// H5.2's plain 401 (an Exception's Answer is "401", and a Yes cell tells the
// router's unauthorized from a sign-in route's own answer by the code it is given
// separately).
func parityStatusClass(class string) string {
	if strings.HasPrefix(class, "401:") && !strings.HasSuffix(class, "?") {
		return "401"
	}
	return class
}

// parityJoinLines is the lines of a diff, sorted, one a line: what a failing
// golden check prints (REST and MCP).
func parityJoinLines(ss []string) string {
	sort.Strings(ss)
	return strings.Join(ss, "\n") + "\n"
}

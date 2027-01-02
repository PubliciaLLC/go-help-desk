package server_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

func TestImportTiming(t *testing.T) {
	if os.Getenv("GHD_IMPORT_TIMING") == "" {
		t.Skip("timing run only")
	}
	files := []struct {
		name string
		row  func(i int) string
	}{
		{"ordinary", func(i int) string {
			return fmt.Sprintf("firstname.lastname%d@example.com,Firstname Lastname %d,user\n", i, i)
		}},
		{"shortest-valid", func(i int) string { return strconv.FormatInt(int64(i), 36) + "@a,n\n" }},
		{"shortest-invalid", func(int) string { return "a\n" }},
	}
	for _, f := range files {
		for run := 1; run <= 2; run++ {
			t.Run(fmt.Sprintf("%s-%d", f.name, run), func(t *testing.T) {
				h, cleanup := newHarnessMode(t, testutil.NewIsolatedDB, 0, "", emailOn, true, true, nil)
				defer cleanup()
				s := adminSession(t, h)
				var b strings.Builder
				rows := 0
				for {
					next := f.row(rows)
					if b.Len()+len(next) > 1<<20 {
						break
					}
					b.WriteString(next)
					rows++
				}
				b.WriteString(strings.Repeat("\n", 1<<20-b.Len()))
				file := b.String()

				// The timeouts cmd/server sets (secretsgate.go).
				srv := httptest.NewUnstartedServer(h.srv)
				srv.Config.ReadTimeout = 15 * time.Second
				srv.Config.WriteTimeout = 30 * time.Second
				srv.Start()
				defer srv.Close()
				post := func(what, url string) {
					req, err := http.NewRequest(http.MethodPost, srv.URL+url, strings.NewReader(file))
					if err != nil {
						t.Fatal(err)
					}
					req.Header.Set("Content-Type", "text/csv")
					for _, c := range s.jar {
						req.AddCookie(c)
					}
					start := time.Now()
					res, err := srv.Client().Do(req)
					if err != nil {
						t.Logf("TIMING %s rows=%d %s: NO ANSWER after %v: %v", f.name, rows, what, time.Since(start), err)
						return
					}
					defer res.Body.Close()
					body, err := io.ReadAll(res.Body)
					head := string(body)
					if i := strings.LastIndex(head, `"counts"`); i >= 0 {
						head = head[i:]
					}
					if len(head) > 200 {
						head = head[:200]
					}
					t.Logf("TIMING %s rows=%d %s: status=%d %v response=%d bytes err=%v %s", f.name, rows, what, res.StatusCode, time.Since(start), len(body), err, strings.TrimSpace(head))
				}
				post("preview", previewURL)
				post("confirm", importURL+"?password_mode=choose&notify=true")
				var n int
				if err := h.sqlDB.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				t.Logf("TIMING %s users after confirm=%d", f.name, n)
				post("confirm-again", importURL+"?password_mode=choose&notify=true")
			})
		}
	}
}

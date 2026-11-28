package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// GET /admin/settings/policy is the table's two columns the settings pages need:
// which keys ask for a fresh proof, and which the server keeps. Read from the
// table, sorted, and arrays even when empty. The route itself is WP-R's; this
// calls the handler, which needs nothing from the Server.
func TestSettingsPolicy_MatchesTable(t *testing.T) {
	rr := httptest.NewRecorder()
	(&Server{}).handleGetSettingsPolicy(rr, httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings/policy", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	var got struct {
		StepUp     []string `json:"step_up"`
		ServerKept []string `json:"server_kept"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.StepUp, admin.StepUpKeys()) {
		t.Errorf("step_up = %v, want %v", got.StepUp, admin.StepUpKeys())
	}
	if !slices.Equal(got.ServerKept, admin.ServerKeptKeys()) {
		t.Errorf("server_kept = %v, want %v", got.ServerKept, admin.ServerKeptKeys())
	}
	if !slices.IsSorted(got.StepUp) || !slices.IsSorted(got.ServerKept) {
		t.Error("the lists are not sorted")
	}
	if len(got.StepUp) != 21 || len(got.ServerKept) != 3 {
		t.Errorf("%d step-up and %d server-kept keys, want 21 and 3", len(got.StepUp), len(got.ServerKept))
	}
}

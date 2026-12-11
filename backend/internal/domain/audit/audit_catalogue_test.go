package audit

import "testing"

// Archiving, restoring or deleting a group, category, type or item (1.3.0)
// writes the node's name or path. Both keys are shown, so the Audit Log can say
// which node an entry is about; a bare "name" stays hidden (other writers keep
// their text there).
func TestRedact_CatalogueNodeKeysAreShown(t *testing.T) {
	before := map[string]any{"cti_path": "Hardware › Laptop", "group_name": "Service Desk", "active": true, "name": "hidden"}
	got, _ := Redact(before, nil)
	if got["cti_path"] != "Hardware › Laptop" {
		t.Errorf("cti_path: got %v", got["cti_path"])
	}
	if got["group_name"] != "Service Desk" {
		t.Errorf("group_name: got %v", got["group_name"])
	}
	if _, ok := got["name"]; ok {
		t.Errorf("a bare name is still hidden")
	}
	for _, k := range []string{"cti_path", "group_name"} {
		if isSensitive(k) {
			t.Errorf("%q matches the secret-name deny-list", k)
		}
	}
}

package auth

import (
	"bytes"
	"encoding/gob"
	"testing"

	"github.com/google/uuid"
)

// A session saved before ProvedWith existed has no such field in its gob
// payload. It must decode as "", which Restricted reads as legacy trusted at
// load (case 7), not as a restriction.
func TestSessionData_OldPayloadDecodesWithEmptyProvedWith(t *testing.T) {
	type before struct {
		UserID         uuid.UUID
		MFAPassed      bool
		FactorVerified bool
		Epoch          int64
	}
	gob.Register(SessionData{}) // idempotent for the same type
	old := before{UserID: uuid.New(), MFAPassed: true, FactorVerified: true, Epoch: 3}

	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(old); err != nil {
		t.Fatal(err)
	}
	var got SessionData
	if err := gob.NewDecoder(&buf).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.ProvedWith != "" || got.CleanupOnly {
		t.Errorf("old payload decoded ProvedWith=%q CleanupOnly=%v, want \"\" and false", got.ProvedWith, got.CleanupOnly)
	}
	if got.UserID != old.UserID || got.Epoch != 3 || !got.FactorVerified {
		t.Errorf("old payload lost fields: %+v", got)
	}
}

// The new field round-trips through gob.
func TestSessionData_ProvedWithRoundTrips(t *testing.T) {
	gob.Register(SessionData{})
	in := SessionData{UserID: uuid.New(), MFAPassed: true, ProvedWith: "passkey:" + uuid.NewString()}
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(in); err != nil {
		t.Fatal(err)
	}
	var out SessionData
	if err := gob.NewDecoder(&buf).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.ProvedWith != in.ProvedWith {
		t.Errorf("ProvedWith = %q, want %q", out.ProvedWith, in.ProvedWith)
	}
}

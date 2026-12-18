package auth

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/google/uuid"
)

// The windows are constants, not settings (DESIGN, Fresh proof).
func TestStepUpWindows(t *testing.T) {
	if RecentAuthWindow != 15*time.Minute {
		t.Errorf("RecentAuthWindow = %v, want 15m", RecentAuthWindow)
	}
	if SSOFreshProofWindow != 5*time.Minute {
		t.Errorf("SSOFreshProofWindow = %v, want 5m", SSOFreshProofWindow)
	}
}

// A session saved before ProvedAt existed has no such field in its gob
// payload; it must decode as zero, which the middleware refuses (fail closed).
func TestSessionData_OldPayloadDecodesWithZeroProvedAt(t *testing.T) {
	type before struct {
		UserID    uuid.UUID
		MFAPassed bool
	}
	gob.Register(SessionData{}) // idempotent for the same type
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(before{UserID: uuid.New(), MFAPassed: true}); err != nil {
		t.Fatal(err)
	}
	var got SessionData
	if err := gob.NewDecoder(&buf).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !got.ProvedAt.IsZero() || got.ReauthRequested {
		t.Errorf("an old payload decoded as %+v, want zero ProvedAt and no reauth flag", got)
	}
}

func TestSSOProvedAt(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		asserted time.Time
		want     time.Time
	}{
		{"absent is zero: no fresh proof (a silent sign-in must not mint one)", time.Time{}, time.Time{}},
		{"the provider's time", now.Add(-3 * time.Minute), now.Add(-3 * time.Minute)},
		{"an old provider session keeps its age", now.Add(-48 * time.Hour), now.Add(-48 * time.Hour)},
		{"never later than now", now.Add(10 * time.Minute), now},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SSOProvedAt(tc.asserted, now); !got.Equal(tc.want) {
				t.Errorf("SSOProvedAt = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSSOFresh(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"absent is not proof", time.Time{}, false},
		{"just now", now, true},
		{"4m59", now.Add(-4*time.Minute - 59*time.Second), true},
		{"5m01", now.Add(-5*time.Minute - time.Second), false},
		{"yesterday", now.Add(-24 * time.Hour), false},
		{"a few seconds ahead is clock skew", now.Add(30 * time.Second), true},
		{"an hour ahead is not a proof", now.Add(time.Hour), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SSOFresh(tc.at, now); got != tc.want {
				t.Errorf("SSOFresh(%v) = %v, want %v", tc.at, got, tc.want)
			}
		})
	}
}

func TestOIDCClaims_AuthenticatedAt(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Time
	}{
		{`{"sub":"x","auth_time":1700000000}`, time.Unix(1700000000, 0)},
		{`{"sub":"x"}`, time.Time{}},
		{`{"sub":"x","auth_time":0}`, time.Time{}},
		// RFC 7519 NumericDate may be any JSON number; go-oidc itself accepts
		// them. A sign-in must never fail because of auth_time.
		{`{"sub":"x","auth_time":1.7e9}`, time.Unix(1700000000, 0)},
		{`{"sub":"x","auth_time":1700000000.5}`, time.Unix(1700000000, 0)},
		{`{"sub":"x","auth_time":"1700000000"}`, time.Time{}},
		{`{"sub":"x","auth_time":"yesterday"}`, time.Time{}},
		{`{"sub":"x","auth_time":null}`, time.Time{}},
		{`{"sub":"x","auth_time":true}`, time.Time{}},
		{`{"sub":"x","auth_time":[1700000000]}`, time.Time{}},
		{`{"sub":"x","auth_time":-5}`, time.Time{}},
	}
	for _, tc := range cases {
		var c OIDCClaims
		if err := json.Unmarshal([]byte(tc.raw), &c); err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if got := c.AuthenticatedAt(); !got.Equal(tc.want) {
			t.Errorf("%s: AuthenticatedAt = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// The AuthnInstant of the assertion travels to /saml/complete in the signed
// hand-over token, under a name an identity provider's own attribute cannot
// take over.
func TestHandoverCodec_CarriesTheAuthnInstant(t *testing.T) {
	at := time.Date(2026, 11, 27, 11, 55, 0, 0, time.UTC)
	later := at.Add(time.Minute)
	attr := func(name, val string) saml.AttributeStatement {
		return saml.AttributeStatement{Attributes: []saml.Attribute{{Name: name, Values: []saml.AttributeValue{{Value: val}}}}}
	}
	cases := []struct {
		name string
		a    *saml.Assertion
		want time.Time
	}{
		{"one statement", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{{AuthnInstant: at}}}, at},
		{"the oldest of several", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{{AuthnInstant: later}, {AuthnInstant: at}}}, at},
		{"none", &saml.Assertion{}, time.Time{}},
		{"zero time is none", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{{}}}, time.Time{}},
		{"an attribute of the same name is not believed",
			&saml.Assertion{AttributeStatements: []saml.AttributeStatement{attr(SAMLAuthnInstantAttr, "2099-01-01T00:00:00Z")}}, time.Time{}},
		{"and is replaced by the real one",
			&saml.Assertion{
				AttributeStatements: []saml.AttributeStatement{attr(SAMLAuthnInstantAttr, "2099-01-01T00:00:00Z")},
				AuthnStatements:     []saml.AuthnStatement{{AuthnInstant: at}},
			}, at},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess, err := HandoverCodec{}.New(tc.a)
			if err != nil {
				t.Fatal(err)
			}
			claims := sess.(samlsp.JWTSessionClaims)
			if got := SAMLAuthnInstant(claims.Attributes); !got.Equal(tc.want) {
				t.Errorf("SAMLAuthnInstant = %v, want %v", got, tc.want)
			}
		})
	}
}

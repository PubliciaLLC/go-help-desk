package auth

import (
	"testing"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
)

func TestHandoverCodec_MarksAReauthentication(t *testing.T) {
	answering := func(ids ...string) *saml.Assertion {
		a := &saml.Assertion{Subject: &saml.Subject{}}
		for _, id := range ids {
			a.Subject.SubjectConfirmations = append(a.Subject.SubjectConfirmations,
				saml.SubjectConfirmation{SubjectConfirmationData: &saml.SubjectConfirmationData{InResponseTo: id}})
		}
		return a
	}
	claimed := answering("plain")
	claimed.AttributeStatements = []saml.AttributeStatement{{Attributes: []saml.Attribute{
		{Name: samlReauthAttr, Values: []saml.AttributeValue{{Value: "1"}}}}}}
	for _, tc := range []struct {
		name string
		a    *saml.Assertion
		want bool
	}{
		{"answers the forced request", answering("forced"), true},
		{"answers another request", answering("plain"), false},
		{"one of two confirmations answers another", answering("forced", "plain"), false},
		{"no confirmation", answering(), false},
		{"no subject", &saml.Assertion{}, false},
		{"the provider's own attribute of that name", claimed, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess, err := HandoverCodec{ReauthRequestIDs: []string{"forced"}}.New(tc.a)
			if err != nil {
				t.Fatal(err)
			}
			if got := SAMLReauth(sess.(samlsp.JWTSessionClaims).Attributes); got != tc.want {
				t.Errorf("SAMLReauth = %v, want %v", got, tc.want)
			}
		})
	}
}

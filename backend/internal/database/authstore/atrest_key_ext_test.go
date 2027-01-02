package authstore_test

import "github.com/publiciallc/go-help-desk/backend/internal/atrest"

// testAtRestKey is the key the webhook tests seal signing secrets with.
func testAtRestKey() *atrest.Key {
	k, err := atrest.DeriveKey("authstore-test-session-secret-of-32-bytes")
	if err != nil {
		panic(err)
	}
	return k
}

package main

import "github.com/publiciallc/go-help-desk/backend/internal/atrest"

// testAtRestKey is the key the CLI tests seal TOTP secrets under, as the server
// seals them under SESSION_SECRET.
func testAtRestKey() *atrest.Key {
	k, err := atrest.DeriveKey("0123456789abcdef0123456789abcdef-cli-tests-at-rest")
	if err != nil {
		panic(err)
	}
	return k
}

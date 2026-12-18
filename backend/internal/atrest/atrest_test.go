package atrest

import (
	"bytes"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"
)

const testSecret = "0123456789abcdef0123456789abcdef" // 32 bytes

func mustKey(t *testing.T, secret string) *Key {
	t.Helper()
	k, err := DeriveKey(secret)
	if err != nil {
		t.Fatalf("DeriveKey: %v", err)
	}
	return k
}

func TestDeriveKey_GoldenValues(t *testing.T) {
	// Pinned: a label edit must fail here, not orphan every stored secret.
	const wantKey = "6246af408c73e14b8b1e3a3ea4252e1cd820c55c174ea96088b3ca78f4c260bc"
	const wantID = "2bf9aa9597b8a596"

	key, id, err := deriveBytes(testSecret)
	if err != nil {
		t.Fatalf("deriveBytes: %v", err)
	}
	if got := hex.EncodeToString(key); got != wantKey {
		t.Errorf("key bytes = %s, want %s", got, wantKey)
	}
	if got := hex.EncodeToString(id); got != wantID {
		t.Errorf("key id bytes = %s, want %s", got, wantID)
	}
	if got := mustKey(t, testSecret).ID(); got != wantID {
		t.Errorf("Key.ID() = %q, want %q", got, wantID)
	}
}

func TestDeriveKey_RejectsShortSecret(t *testing.T) {
	cases := []struct {
		name    string
		secret  string
		wantErr bool
	}{
		{name: "31 bytes refused", secret: strings.Repeat("a", 31), wantErr: true},
		{name: "32 bytes accepted", secret: strings.Repeat("a", 32), wantErr: false},
		{name: "empty refused", secret: "", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DeriveKey(tc.secret)
			if (err != nil) != tc.wantErr {
				t.Fatalf("DeriveKey error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestDeriveKey_IndependentOfSessionKeys(t *testing.T) {
	// Same HKDF call shape as internal/domain/auth DeriveSessionKeys, with the
	// session labels copied here so this package does not import the domain.
	hashKey, err := hkdf.Key(sha256.New, []byte(testSecret), nil, "ghd session hmac v1", 32)
	if err != nil {
		t.Fatal(err)
	}
	blockKey, err := hkdf.Key(sha256.New, []byte(testSecret), nil, "ghd session encrypt v1", 32)
	if err != nil {
		t.Fatal(err)
	}
	key, _, err := deriveBytes(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(key, hashKey) {
		t.Error("at-rest key equals the session HMAC key")
	}
	if bytes.Equal(key, blockKey) {
		t.Error("at-rest key equals the session encryption key")
	}
}

func TestSeal_RoundTrip(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----\n"
	cases := []struct {
		name  string
		plain string
	}{
		{name: "ascii", plain: "hunter2"},
		{name: "pem", plain: pem},
		{name: "multibyte", plain: "pässwörd-日本語-🔐"},
		{name: "64 KiB", plain: strings.Repeat("x", 64*1024)},
	}
	k := mustKey(t, testSecret)
	const loc = "settings/oidc_client_secret"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sealed, err := k.Seal(loc, tc.plain)
			if err != nil {
				t.Fatalf("Seal: %v", err)
			}
			got, err := k.Open(loc, sealed)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			if got != tc.plain {
				t.Errorf("round trip mismatch: got %d bytes, want %d", len(got), len(tc.plain))
			}
		})
	}
}

func TestSeal_EmptyStaysEmpty(t *testing.T) {
	k := mustKey(t, testSecret)
	sealed, err := k.Seal("settings/oidc_client_secret", "")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if sealed != "" {
		t.Errorf("Seal(\"\") = %q, want empty", sealed)
	}
}

func TestSeal_TwiceDiffers(t *testing.T) {
	k := mustKey(t, testSecret)
	a, err := k.Seal("settings/x", "same")
	if err != nil {
		t.Fatal(err)
	}
	b, err := k.Seal("settings/x", "same")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("two seals of the same plaintext are identical (nonce reuse)")
	}
}

func TestSeal_EnvelopeShape(t *testing.T) {
	re := regexp.MustCompile(`^enc:v1:[0-9a-f]{16}:[A-Za-z0-9_-]+$`)
	k := mustKey(t, testSecret)
	sealed, err := k.Seal("settings/x", "value")
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString(sealed) {
		t.Errorf("envelope %q does not match %s", sealed, re)
	}
	if !IsSealed(sealed) {
		t.Errorf("IsSealed(%q) = false", sealed)
	}
	if id, ok := KeyIDOf(sealed); !ok || id != k.ID() {
		t.Errorf("KeyIDOf = (%q, %v), want (%q, true)", id, ok, k.ID())
	}
	if _, ok := KeyIDOf("plain"); ok {
		t.Error("KeyIDOf(plain) reported a key id")
	}
}

// sealedPayload returns the base64url payload of an envelope.
func sealedPayload(t *testing.T, sealed string) []byte {
	t.Helper()
	parts := strings.SplitN(sealed, ":", 4)
	if len(parts) != 4 {
		t.Fatalf("envelope %q has %d parts", sealed, len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		t.Fatalf("decoding payload: %v", err)
	}
	return raw
}

func TestOpen_TamperEveryByteFails(t *testing.T) {
	k := mustKey(t, testSecret)
	const loc = "settings/x"
	sealed, err := k.Seal(loc, "tamper me")
	if err != nil {
		t.Fatal(err)
	}
	raw := sealedPayload(t, sealed)
	header := sealed[:strings.LastIndex(sealed, ":")+1]

	for i := range raw {
		mut := bytes.Clone(raw)
		mut[i] ^= 0x01
		edited := header + base64.RawURLEncoding.EncodeToString(mut)
		got, err := k.Open(loc, edited)
		if err == nil {
			t.Fatalf("byte %d flipped: Open succeeded with %q", i, got)
		}
	}
}

func TestOpen_HeaderTamperFails(t *testing.T) {
	k := mustKey(t, testSecret)
	const loc = "settings/x"
	sealed, err := k.Seal(loc, "header")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(sealed, ":", 4)
	otherID := "0000000000000000"
	if parts[2] == otherID {
		otherID = "ffffffffffffffff"
	}
	cases := []struct {
		name   string
		edited string
	}{
		{name: "version edited", edited: "enc:v9:" + parts[2] + ":" + parts[3]},
		{name: "key id edited", edited: "enc:v1:" + otherID + ":" + parts[3]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := k.Open(loc, tc.edited); err == nil {
				t.Fatalf("Open succeeded with %q", got)
			}
		})
	}
}

func TestOpen_WrongKeyIsErrOtherKey(t *testing.T) {
	a := mustKey(t, testSecret)
	b := mustKey(t, strings.Repeat("z", 32))
	sealed, err := a.Seal("settings/x", "mine")
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Open("settings/x", sealed)
	if !errors.Is(err, ErrOtherKey) {
		t.Fatalf("Open with wrong key: err = %v, want ErrOtherKey", err)
	}
}

func TestOpen_OtherLocationFails(t *testing.T) {
	k := mustKey(t, testSecret)
	sealed, err := k.Seal("settings/oidc_client_secret", "swap me")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k.Open("settings/saml_key_pem", sealed); err == nil {
		t.Fatalf("row swap opened as %q", got)
	}
}

func TestOpen_PlaintextIsErrNotSealed(t *testing.T) {
	k := mustKey(t, testSecret)
	_, err := k.Open("settings/x", "legacy plaintext")
	if !errors.Is(err, ErrNotSealed) {
		t.Fatalf("err = %v, want ErrNotSealed", err)
	}
}

func TestReveal_PlaintextPassesThrough(t *testing.T) {
	k := mustKey(t, testSecret)
	got, err := Reveal(k, "settings/x", "legacy")
	if err != nil {
		t.Fatalf("Reveal plaintext: %v", err)
	}
	if got != "legacy" {
		t.Errorf("Reveal = %q, want %q", got, "legacy")
	}
	got, err = Reveal(nil, "settings/x", "")
	if err != nil || got != "" {
		t.Errorf("Reveal empty with nil key = (%q, %v), want empty and nil", got, err)
	}
}

func TestReveal_NilKeySealedIsUnreadable(t *testing.T) {
	sealed, err := mustKey(t, testSecret).Seal("settings/x", "v")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Reveal(nil, "settings/x", sealed)
	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v, want ErrUnreadable", err)
	}
}

func TestReveal_OpensSealed(t *testing.T) {
	k := mustKey(t, testSecret)
	sealed, err := k.Seal("settings/x", "opened")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Reveal(k, "settings/x", sealed)
	if err != nil || got != "opened" {
		t.Fatalf("Reveal = (%q, %v), want (opened, nil)", got, err)
	}
}

func TestErrors_NeverContainValueOrPlaintext(t *testing.T) {
	const plain = "PLAINTEXT-MARKER-7c1e"
	a := mustKey(t, testSecret)
	b := mustKey(t, strings.Repeat("z", 32))
	sealed, err := a.Seal("settings/x", plain)
	if err != nil {
		t.Fatal(err)
	}
	keyHex := hex.EncodeToString(mustKeyBytes(t, testSecret))

	var errs []error
	_, err = b.Open("settings/x", sealed)
	errs = append(errs, err)
	_, err = a.Open("settings/y", sealed)
	errs = append(errs, err)
	_, err = a.Open("settings/x", "enc:v1:"+a.ID()+":!!!notbase64")
	errs = append(errs, err)
	_, err = Reveal(nil, "settings/x", sealed)
	errs = append(errs, err)

	for _, e := range errs {
		if e == nil {
			t.Fatal("expected an error")
		}
		msg := e.Error()
		for _, secret := range []string{plain, keyHex, sealed} {
			if strings.Contains(msg, secret) {
				t.Errorf("error %q leaks a secret value", msg)
			}
		}
	}
}

// mustKeyBytes returns the raw AES key for leak checks.
func mustKeyBytes(t *testing.T, secret string) []byte {
	t.Helper()
	key, _, err := deriveBytes(secret)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

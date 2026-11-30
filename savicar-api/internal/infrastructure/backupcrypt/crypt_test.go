package backupcrypt

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func roundTrip(t *testing.T, size int) {
	t.Helper()
	key := TenantKey("master", "oficina-a")
	plain := make([]byte, size)
	rand.Read(plain)

	var enc bytes.Buffer
	if err := Encrypt(&enc, bytes.NewReader(plain), key); err != nil {
		t.Fatalf("size %d encrypt: %v", size, err)
	}
	var out bytes.Buffer
	if err := Decrypt(&out, bytes.NewReader(enc.Bytes()), key); err != nil {
		t.Fatalf("size %d decrypt: %v", size, err)
	}
	if !bytes.Equal(out.Bytes(), plain) {
		t.Fatalf("size %d: plaintext differs", size)
	}
}

func TestRoundTripSizes(t *testing.T) {
	for _, n := range []int{0, 1, 100, chunkSize - 1, chunkSize, chunkSize + 1, 3 * chunkSize, 3*chunkSize + 17} {
		roundTrip(t, n)
	}
}

func TestTamperTruncateWrongKey(t *testing.T) {
	key := TenantKey("master", "oficina-a")
	plain := make([]byte, 3*chunkSize+5)
	rand.Read(plain)
	var enc bytes.Buffer
	if err := Encrypt(&enc, bytes.NewReader(plain), key); err != nil {
		t.Fatal(err)
	}
	good := enc.Bytes()

	flip := append([]byte(nil), good...)
	flip[len(flip)/2] ^= 1
	if Decrypt(&bytes.Buffer{}, bytes.NewReader(flip), key) == nil {
		t.Error("bit flip not detected")
	}

	// Cutting whole chunks off the end must fail (last-chunk flag).
	cut := good[:headerLen+(chunkSize+16)*2]
	if Decrypt(&bytes.Buffer{}, bytes.NewReader(cut), key) == nil {
		t.Error("truncation at a chunk boundary not detected")
	}
	if Decrypt(&bytes.Buffer{}, bytes.NewReader(good[:len(good)-3]), key) == nil {
		t.Error("truncated tail not detected")
	}

	other := TenantKey("master", "oficina-b")
	if Decrypt(&bytes.Buffer{}, bytes.NewReader(good), other) == nil {
		t.Error("wrong key accepted")
	}
}

func TestDerivationStable(t *testing.T) {
	if TenantToken("m", "a") == TenantToken("m", "b") {
		t.Error("tokens must differ per tenant")
	}
	if bytes.Equal(TenantKey("m", "a"), TenantKey("m", "b")) {
		t.Error("keys must differ per tenant")
	}
	if TenantToken("m", "a") != TenantToken("m", "a") {
		t.Error("token not deterministic")
	}
	k, err := ParseKey("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if err != nil || len(k) != 32 {
		t.Errorf("ParseKey: %v %d", err, len(k))
	}
}

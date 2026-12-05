package cryptoutil

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	c, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := c.Encrypt("sk-test-1234567890")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(blob, []byte("sk-test")) {
		t.Fatal("plaintext leaked into ciphertext")
	}
	got, err := c.Decrypt(blob)
	if err != nil {
		t.Fatal(err)
	}
	if got != "sk-test-1234567890" {
		t.Fatalf("got %q", got)
	}
	blob[len(blob)-1] ^= 0xff
	if _, err := c.Decrypt(blob); err == nil {
		t.Fatal("tampered ciphertext decrypted")
	}
}

func TestKeySize(t *testing.T) {
	for _, n := range []int{0, 16, 24, 31, 33} {
		if _, err := New(make([]byte, n)); err == nil {
			t.Fatalf("accepted key size %d", n)
		}
	}
}

// Package principals implements server-side login for stored principals.
package principals

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
)

// GenerateTOTP returns a 6-digit RFC 6238 TOTP for the given base32 secret.
// The implementation uses HMAC-SHA1, a 30-second step, and the standard
// 6-digit dynamic truncation. Validation callers normally accept the current
// step plus/minus one step; this generator emits a code for exactly one step.
func GenerateTOTP(secret string, at time.Time) (string, error) {
	key, err := decodeBase32Secret(secret)
	if err != nil {
		return "", err
	}
	if len(key) == 0 {
		return "", errors.New("totp: empty secret")
	}
	counter := uint64(at.UTC().Unix() / 30)
	return totpCode(key, counter), nil
}

func decodeBase32Secret(secret string) ([]byte, error) {
	s := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r', '-':
			return -1
		}
		return r
	}, secret)
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return nil, errors.New("totp: empty secret")
	}
	if rem := len(s) % 8; rem != 0 {
		s += strings.Repeat("=", 8-rem)
	}
	key, err := base32.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("totp: invalid base32 secret: %w", err)
	}
	return key, nil
}

// ValidateTOTP accepts the current 30-second step and one step either side.
func ValidateTOTP(secret, code string, at time.Time) bool {
	key, err := decodeBase32Secret(secret)
	if err != nil || len(key) == 0 || len(code) != 6 {
		return false
	}
	counter := at.UTC().Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		c := counter + delta
		if c < 0 {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpCode(key, uint64(c))), []byte(code)) == 1 {
			return true
		}
	}
	return false
}

func totpCode(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	code %= 1000000
	return fmt.Sprintf("%06d", code)
}

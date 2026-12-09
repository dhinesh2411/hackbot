package principals

import (
	"testing"
	"time"
)

func TestTOTPCodeGeneration(t *testing.T) {
	// RFC 6238 seed is the ASCII string "12345678901234567890"; its base32
	// representation is GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ.
	const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	vectors := []struct {
		unix int64
		want string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, v := range vectors {
		code, err := GenerateTOTP(rfcSecret, time.Unix(v.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if code != v.want {
			t.Fatalf("T=%d code = %q, want %s", v.unix, code, v.want)
		}
	}
	// Spaces, lowercase, and missing base32 padding are accepted.
	code, err := GenerateTOTP("gezd gnbv gy3t qojq gezd gnbv gy3t qojq", time.Unix(59, 0))
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" {
		t.Fatalf("normalized T=59 code = %q, want 287082", code)
	}
	if _, err := GenerateTOTP("not-a-base32-secret!", time.Unix(59, 0)); err == nil {
		t.Fatal("invalid secret accepted")
	}
	if !ValidateTOTP(rfcSecret, "287082", time.Unix(89, 0)) {
		t.Fatal("adjacent +1 TOTP window rejected")
	}
	if ValidateTOTP(rfcSecret, "287082", time.Unix(149, 0)) {
		t.Fatal("out-of-window TOTP accepted")
	}
}

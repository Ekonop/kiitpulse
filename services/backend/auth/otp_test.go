package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newOTP(t *testing.T) *OTPStore {
	t.Helper()
	mr := miniredis.RunT(t)
	return NewOTPStore(redis.NewClient(&redis.Options{Addr: mr.Addr()}), "0123456789abcdef0123456789abcdef")
}

func TestOTPVerifyConsumesCode(t *testing.T) {
	s := newOTP(t)
	ctx := context.Background()
	code, err := s.Request(ctx, "241551058@kiit.ac.in")
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 6 {
		t.Fatalf("code %q not 6 digits", code)
	}
	if err := s.Verify(ctx, "241551058@kiit.ac.in", code); err != nil {
		t.Fatalf("verify: %v", err)
	}
	// Replay must fail: the code is single-use.
	if err := s.Verify(ctx, "241551058@kiit.ac.in", code); !errors.Is(err, ErrOTPInvalid) {
		t.Fatalf("replay err = %v, want ErrOTPInvalid", err)
	}
}

func TestOTPWrongCodeAndCooldown(t *testing.T) {
	s := newOTP(t)
	ctx := context.Background()
	code, err := s.Request(ctx, "241551058@kiit.ac.in")
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	if err := s.Verify(ctx, "241551058@kiit.ac.in", wrong); !errors.Is(err, ErrOTPInvalid) {
		t.Fatalf("wrong code err = %v", err)
	}
	if _, err := s.Request(ctx, "241551058@kiit.ac.in"); !errors.Is(err, ErrOTPTooMany) {
		t.Fatalf("resend err = %v, want ErrOTPTooMany", err)
	}
}

func TestOTPBruteForceBurnsCode(t *testing.T) {
	s := newOTP(t)
	ctx := context.Background()
	code, err := s.Request(ctx, "241551058@kiit.ac.in")
	if err != nil {
		t.Fatal(err)
	}
	wrong := "000000"
	if wrong == code {
		wrong = "111111"
	}
	for i := 0; i < OTPMaxAttempt+1; i++ {
		_ = s.Verify(ctx, "241551058@kiit.ac.in", wrong)
	}
	if err := s.Verify(ctx, "241551058@kiit.ac.in", code); !errors.Is(err, ErrOTPInvalid) {
		t.Fatalf("correct code after brute force err = %v, want burned", err)
	}
}

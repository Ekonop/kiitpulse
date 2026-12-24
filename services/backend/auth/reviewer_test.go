package auth

import (
	"context"
	"errors"
	"testing"
)

func TestReviewerAccessValidation(t *testing.T) {
	// Both unset: disabled, no error. This is the production default.
	r, err := NewReviewerAccess("", "")
	if err != nil || r.Enabled() {
		t.Fatalf("unset reviewer = %+v, %v; want disabled", r, err)
	}
	// Exactly one set must fail loudly, never half-open.
	for _, pair := range [][2]string{
		{"999999999@kiit.ac.in", ""},
		{"", "482913"},
	} {
		if _, err := NewReviewerAccess(pair[0], pair[1]); err == nil {
			t.Errorf("half-configured reviewer %v accepted", pair)
		}
	}
	// Non-campus / non-roll identities and weak codes are refused.
	for _, pair := range [][2]string{
		{"reviewer@gmail.com", "482913"},
		{"vansh@kiit.ac.in", "482913"},
		{"999999999@kiit.ac.in", "12345"},
		{"999999999@kiit.ac.in", "1234567"},
		{"999999999@kiit.ac.in", "abcdef"},
		{"999999999@kiit.ac.in", "000000"},
		{"999999999@kiit.ac.in", "123456"},
	} {
		if _, err := NewReviewerAccess(pair[0], pair[1]); err == nil {
			t.Errorf("invalid reviewer config %v accepted", pair)
		}
	}
	r, err = NewReviewerAccess(" 999999999@KIIT.AC.IN ", "482913")
	if err != nil || !r.Enabled() || r.Email != "999999999@kiit.ac.in" {
		t.Fatalf("valid reviewer = %+v, %v", r, err)
	}
	if !r.IsReviewer("999999999@kiit.ac.in") || r.IsReviewer("241551058@kiit.ac.in") {
		t.Error("IsReviewer must match the exact identity only")
	}
	if !r.MatchesCode("482913") || r.MatchesCode("482914") {
		t.Error("MatchesCode must accept only the exact code")
	}
}

func TestReviewerCodeAttemptBudget(t *testing.T) {
	s := newOTP(t)
	ctx := context.Background()
	r, err := NewReviewerAccess("999999999@kiit.ac.in", "482913")
	if err != nil {
		t.Fatal(err)
	}
	// Wrong codes burn the budget; then even the right code is refused
	// for the rest of the window, like a burned OTP.
	for i := 0; i < OTPMaxAttempt; i++ {
		if err := s.VerifyReviewerCode(ctx, r, "111111"); !errors.Is(err, ErrOTPInvalid) {
			t.Fatalf("wrong attempt %d err = %v", i, err)
		}
	}
	if err := s.VerifyReviewerCode(ctx, r, "482913"); !errors.Is(err, ErrOTPInvalid) {
		t.Fatalf("correct code after budget exhausted err = %v, want locked out", err)
	}
	// Disabled reviewer access verifies nothing.
	if err := s.VerifyReviewerCode(ctx, ReviewerAccess{}, "482913"); !errors.Is(err, ErrOTPInvalid) {
		t.Fatalf("disabled reviewer err = %v", err)
	}
}

func TestReviewerResendCooldown(t *testing.T) {
	s := newOTP(t)
	ctx := context.Background()
	if err := s.ClaimResendCooldown(ctx, "999999999@kiit.ac.in"); err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimResendCooldown(ctx, "999999999@kiit.ac.in"); !errors.Is(err, ErrOTPTooMany) {
		t.Fatalf("second claim err = %v, want ErrOTPTooMany", err)
	}
}

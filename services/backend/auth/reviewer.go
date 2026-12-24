package auth

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"strings"
)

// ReviewerAccess is the Play-review sign-in path.
//
// Google Play reviewers cannot receive mail at a @kiit.ac.in mailbox, so
// without this the app is unreviewable: the gate screen would ask for a code
// nobody outside KIIT can ever read. The fix is one reserved roll-number
// identity whose code is set by the operator in the environment and handed
// to Play in the App Access notes — not a backdoor for arbitrary accounts.
//
// Safety properties, all enforced here and in the router:
//   - Off by default. Both env vars must be set; one alone is a startup
//     error, never a half-open path.
//   - The reviewer identity is a normal roll@kiit.ac.in student. It gets no
//     moderator rights unless its roll is also in KIITPULSE_MODERATOR_ROLLS
//     (do not put it there).
//   - Only the exact reviewer email accepts the reviewer code. Every other
//     account still needs a mailed one-time code, and the reviewer email
//     itself accepts nothing else.
//   - Comparison is constant-time, attempts are rate-limited in Redis like
//     normal OTP attempts, and every use is audit-logged by the router.
//   - Rotate or unset the code after review. While set, anyone who learns
//     it can sign in as the reviewer roll.
type ReviewerAccess struct {
	Email string
	code  string
}

// NewReviewerAccess validates the reviewer configuration. Empty email and
// empty code means disabled (zero value). Exactly one set is an error so a
// typo cannot silently leave a path half-configured.
func NewReviewerAccess(email, code string) (ReviewerAccess, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	code = strings.TrimSpace(code)
	if email == "" && code == "" {
		return ReviewerAccess{}, nil
	}
	if email == "" || code == "" {
		return ReviewerAccess{}, errors.New(
			"KIITPULSE_REVIEWER_EMAIL and KIITPULSE_REVIEWER_OTP must be set together")
	}
	if _, err := StudentFromEmail(email); err != nil {
		return ReviewerAccess{}, fmt.Errorf(
			"KIITPULSE_REVIEWER_EMAIL must be a reserved roll@kiit.ac.in address: %w", err)
	}
	if len(code) != 6 || !isDigits(code) {
		return ReviewerAccess{}, errors.New(
			"KIITPULSE_REVIEWER_OTP must be exactly 6 digits (the app's code field)")
	}
	if code == "000000" || code == "123456" {
		return ReviewerAccess{}, errors.New(
			"KIITPULSE_REVIEWER_OTP must not be a guessable sequence; pick a random 6-digit code")
	}
	return ReviewerAccess{Email: email, code: code}, nil
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Enabled reports whether reviewer access is configured.
func (r ReviewerAccess) Enabled() bool { return r.Email != "" && r.code != "" }

// IsReviewer reports whether email is the exact reviewer identity.
// Comparison is constant-time so the endpoint does not leak how much of a
// guessed address matched.
func (r ReviewerAccess) IsReviewer(email string) bool {
	if !r.Enabled() {
		return false
	}
	clean := strings.ToLower(strings.TrimSpace(email))
	return hmac.Equal([]byte(clean), []byte(r.Email))
}

// MatchesCode constant-time-compares a presented code.
func (r ReviewerAccess) MatchesCode(code string) bool {
	if !r.Enabled() {
		return false
	}
	return hmac.Equal([]byte(strings.TrimSpace(code)), []byte(r.code))
}

// Reviewer attempt limiting lives in Redis next to the OTP keys, with the
// same budget as a normal code: OTPMaxAttempt tries per OTPTTL window.
// A static code without a budget would be brute-forceable in hours; with
// five tries per ten minutes it is not.
func reviewerAttemptsKey(email string) string {
	return "kiit:otp:reviewer-attempts:" + email
}

// ClaimResendCooldown enforces the same 60s resend wait as OTP.Request.
// The reviewer path sends no mail, but answering instantly and differently
// would let anyone probe whether an address is the reviewer identity.
func (s *OTPStore) ClaimResendCooldown(ctx context.Context, email string) error {
	ok, err := s.rdb.SetNX(ctx, otpCooldownKey(email), "1", OTPResendWait).Result()
	if err != nil {
		return err
	}
	if !ok {
		return ErrOTPTooMany
	}
	return nil
}

// VerifyReviewerCode checks the reviewer code under the attempt budget.
// Success clears the budget; exhausting it locks the reviewer path for the
// rest of the window, correct code included — same burn semantics as a
// normal OTP.
func (s *OTPStore) VerifyReviewerCode(ctx context.Context, r ReviewerAccess, code string) error {
	if !r.Enabled() {
		return ErrOTPInvalid
	}
	attempts, err := s.rdb.Incr(ctx, reviewerAttemptsKey(r.Email)).Result()
	if err != nil {
		return err
	}
	if attempts == 1 {
		_ = s.rdb.Expire(ctx, reviewerAttemptsKey(r.Email), OTPTTL).Err()
	}
	if attempts > OTPMaxAttempt {
		return ErrOTPInvalid
	}
	if !r.MatchesCode(code) {
		return ErrOTPInvalid
	}
	_ = s.rdb.Del(ctx, reviewerAttemptsKey(r.Email)).Err()
	return nil
}

// ReviewerLockoutWindow is how long an exhausted reviewer budget lasts;
// exported for docs/tests so the number is stated once.
const ReviewerLockoutWindow = OTPTTL

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// One-time codes are how a roll number becomes a verified identity. Before
// this, POST /auth/signin issued a session to anyone who could type a
// plausible @kiit.ac.in address, which meant any student could post as any
// other student. The code is the proof of mailbox ownership; nothing else in
// the system can substitute for it.

var (
	ErrOTPInvalid   = errors.New("otp invalid or expired")
	ErrOTPTooMany   = errors.New("otp requested too recently")
	ErrOTPNoDeliver = errors.New("otp delivery is not configured")
)

const (
	OTPTTL        = 10 * time.Minute
	OTPResendWait = 60 * time.Second
	OTPMaxAttempt = 5
)

// Mailer delivers a code. Production wires SMTP; tests and explicit dev mode
// wire a capture function. A nil Mailer means delivery is not configured and
// the API says so instead of pretending a code was sent.
type Mailer func(ctx context.Context, email, code string) error

// OTPStore keeps only a keyed hash of each code in Redis, never the code.
type OTPStore struct {
	rdb    *redis.Client
	secret string
}

func NewOTPStore(rdb *redis.Client, secret string) *OTPStore {
	return &OTPStore{rdb: rdb, secret: secret}
}

func otpKey(email string) string         { return "kiit:otp:" + email }
func otpCooldownKey(email string) string { return "kiit:otp:cooldown:" + email }
func otpAttemptsKey(email string) string { return "kiit:otp:attempts:" + email }

func (s *OTPStore) hash(email, code string) string {
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write([]byte(email + ":" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// Request generates and stores a code, enforcing a resend cooldown so the
// endpoint cannot be used to mail-bomb a student's inbox.
func (s *OTPStore) Request(ctx context.Context, email string) (string, error) {
	ok, err := s.rdb.SetNX(ctx, otpCooldownKey(email), "1", OTPResendWait).Result()
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrOTPTooMany
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	pipe := s.rdb.Pipeline()
	pipe.Set(ctx, otpKey(email), s.hash(email, code), OTPTTL)
	pipe.Del(ctx, otpAttemptsKey(email))
	if _, err := pipe.Exec(ctx); err != nil {
		return "", err
	}
	return code, nil
}

// Verify checks a code once. Success consumes it; five failures burn it, so
// a 6-digit code cannot be brute-forced inside its 10-minute life.
func (s *OTPStore) Verify(ctx context.Context, email, code string) error {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return ErrOTPInvalid
	}
	attempts, err := s.rdb.Incr(ctx, otpAttemptsKey(email)).Result()
	if err != nil {
		return err
	}
	if attempts == 1 {
		_ = s.rdb.Expire(ctx, otpAttemptsKey(email), OTPTTL).Err()
	}
	if attempts > OTPMaxAttempt {
		_ = s.rdb.Del(ctx, otpKey(email)).Err()
		return ErrOTPInvalid
	}
	stored, err := s.rdb.Get(ctx, otpKey(email)).Result()
	if errors.Is(err, redis.Nil) {
		return ErrOTPInvalid
	}
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(stored), []byte(s.hash(email, code))) {
		return ErrOTPInvalid
	}
	_ = s.rdb.Del(ctx, otpKey(email), otpAttemptsKey(email)).Err()
	return nil
}

// SMTPMailer builds a Mailer from SMTP settings. Empty host means no mailer.
func SMTPMailer(host, port, user, pass, from string) Mailer {
	if strings.TrimSpace(host) == "" {
		return nil
	}
	if port == "" {
		port = "587"
	}
	if from == "" {
		from = user
	}
	return func(ctx context.Context, email, code string) error {
		addr := net.JoinHostPort(host, port)
		msg := []byte("From: " + from + "\r\n" +
			"To: " + email + "\r\n" +
			"Subject: Your KIITPulse sign-in code\r\n" +
			"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
			"Your KIITPulse sign-in code is " + code + ".\r\n" +
			"It expires in 10 minutes. If you did not request it, ignore this email.\r\n")
		var a smtp.Auth
		if user != "" {
			a = smtp.PlainAuth("", user, pass, host)
		}
		// smtp.SendMail has no context; the code TTL bounds the damage of a
		// slow server, and the handler runs this in the request goroutine so a
		// failure is reported to the student rather than swallowed.
		_ = ctx
		return smtp.SendMail(addr, a, from, []string{email}, msg)
	}
}

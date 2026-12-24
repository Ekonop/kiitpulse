package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/kiitpulse/backend/auth"
	"github.com/kiitpulse/backend/chat"
	"github.com/kiitpulse/backend/radar"
	"github.com/kiitpulse/backend/stage"
	"github.com/kiitpulse/backend/voice"
)

// newReviewerRouter builds a production-shaped router: no dev auth, a
// capturing mailer, and reviewer access as configured by the caller.
func newReviewerRouter(t *testing.T, reviewer auth.ReviewerAccess) (http.Handler, *[]string) {
	t.Helper()
	svc, err := auth.NewService("0123456789abcdef0123456789abcdef", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	log := slog.New(slog.NewTextHandler(io_discard{}, nil))
	mailed := &[]string{}
	mailer := func(_ context.Context, email, code string) error {
		*mailed = append(*mailed, email+":"+code)
		return nil
	}
	return NewRouter(Deps{
		Log:         log,
		Auth:        svc,
		Radar:       radar.NewStore(rdb),
		Hub:         chat.NewHub(log),
		Redis:       rdb,
		AllowOrigin: "*",
		OTP:         auth.NewOTPStore(rdb, "0123456789abcdef0123456789abcdef"),
		Mailer:      mailer,
		Reviewer:    reviewer,
		Stage:       stage.New(),
	}), mailed
}

func postJSON(t *testing.T, r http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

const reviewerEmail = "999999999@kiit.ac.in"
const reviewerCode = "482913"

func mustReviewer(t *testing.T) auth.ReviewerAccess {
	t.Helper()
	r, err := auth.NewReviewerAccess(reviewerEmail, reviewerCode)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The bypass must be inert when the env vars are unset: the would-be
// reviewer address is just another student who needs a mailed code.
func TestReviewerPathInertWhenUnset(t *testing.T) {
	r, _ := newReviewerRouter(t, auth.ReviewerAccess{})
	w := postJSON(t, r, "/auth/signin",
		`{"email":"`+reviewerEmail+`","code":"`+reviewerCode+`"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 with reviewer access unset", w.Code)
	}
}

func TestReviewerSignInExactEmailAndCode(t *testing.T) {
	r, mailed := newReviewerRouter(t, mustReviewer(t))

	// Requesting a code sends no mail and reveals nothing.
	w := postJSON(t, r, "/auth/otp/request", `{"email":"`+reviewerEmail+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("otp request status = %d, body=%s", w.Code, w.Body.String())
	}
	if len(*mailed) != 0 {
		t.Fatalf("reviewer request mailed %v; no mailbox exists", *mailed)
	}
	var resp map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if _, leaked := resp["dev_code"]; leaked {
		t.Fatal("reviewer code leaked in the response")
	}
	// Same resend cooldown as normal OTP.
	w = postJSON(t, r, "/auth/otp/request", `{"email":"`+reviewerEmail+`"}`)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("resend status = %d, want 429", w.Code)
	}

	// Wrong code rejected.
	w = postJSON(t, r, "/auth/signin",
		`{"email":"`+reviewerEmail+`","code":"111111"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong code status = %d, want 401", w.Code)
	}
	// Exact code signs in as the reserved roll.
	w = postJSON(t, r, "/auth/signin",
		`{"email":"`+reviewerEmail+`","code":"`+reviewerCode+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("reviewer signin status = %d, body=%s", w.Code, w.Body.String())
	}
	var session struct {
		RollNumber string `json:"roll_number"`
		Token      string `json:"token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &session)
	if session.RollNumber != "999999999" || session.Token == "" {
		t.Fatalf("session = %+v", session)
	}
}

// The reviewer code must not work for any other account, and normal
// mailed-OTP sign-in must keep working while reviewer access is on.
func TestReviewerCodeDoesNotHelpNormalUsers(t *testing.T) {
	r, mailed := newReviewerRouter(t, mustReviewer(t))

	w := postJSON(t, r, "/auth/signin",
		`{"email":"241551058@kiit.ac.in","code":"`+reviewerCode+`"}`)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("reviewer code for normal user status = %d, want 401", w.Code)
	}

	// Normal flow unaffected: request mails a code, that code signs in.
	w = postJSON(t, r, "/auth/otp/request", `{"email":"241551058@kiit.ac.in"}`)
	if w.Code != http.StatusOK || len(*mailed) != 1 {
		t.Fatalf("normal otp request status = %d mailed=%v", w.Code, *mailed)
	}
	code := strings.Split((*mailed)[0], ":")[1]
	w = postJSON(t, r, "/auth/signin",
		`{"email":"241551058@kiit.ac.in","code":"`+code+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("normal signin status = %d, body=%s", w.Code, w.Body.String())
	}
}

// ---- voice gate ----------------------------------------------------------

func newGateRouter(t *testing.T, cfg voice.Config) (http.Handler, *auth.Service) {
	t.Helper()
	svc, _ := auth.NewService("0123456789abcdef0123456789abcdef", time.Hour)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	log := slog.New(slog.NewTextHandler(io_discard{}, nil))
	return NewRouter(Deps{
		Log:         log,
		Auth:        svc,
		Radar:       radar.NewStore(rdb),
		Hub:         chat.NewHub(log),
		Redis:       rdb,
		AllowOrigin: "*",
		Voice:       cfg,
		Stage:       stage.New(),
		Moderators:  map[string]bool{"241551058": true},
	}), svc
}

func TestConfigReportsVoiceGate(t *testing.T) {
	cases := []struct {
		name string
		cfg  voice.Config
		want bool
	}{
		{"nothing configured", voice.Config{}, false},
		{"keys but gate off", voice.Config{URL: "wss://v.example.test", APIKey: "k", APISecret: "s"}, false},
		{"gate on but no keys", voice.Config{Enabled: true}, false},
		{"gate on and configured", voice.Config{URL: "wss://v.example.test", APIKey: "k", APISecret: "s", Enabled: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newGateRouter(t, tc.cfg)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/config", nil))
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d", w.Code)
			}
			var body map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if body["voice_enabled"] != tc.want {
				t.Errorf("voice_enabled = %v, want %v", body["voice_enabled"], tc.want)
			}
		})
	}
}

// With the gate off, stage actions refuse honestly instead of building a
// roster for a stage nobody can hear — even for a moderator.
func TestVoiceActionsRefusedWhenGateOff(t *testing.T) {
	r, svc := newGateRouter(t, voice.Config{
		URL: "wss://v.example.test", APIKey: "k",
		APISecret: "secret-that-is-long-enough-to-sign", Enabled: false,
	})
	token, _, _ := svc.Issue(domainStudent("241551058"))
	for _, tc := range []struct{ path, body string }{
		{"/voice/stage/t1/join", `{}`},
		{"/voice/hand-raise", `{"topic_id":"t1","raised":true}`},
		{"/voice/stage/t1/speakers", `{"roll":"241551058"}`},
	} {
		req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s status = %d, want 503 with voice gate off", tc.path, w.Code)
		}
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if body["code"] != "VOICE_DISABLED" {
			t.Errorf("%s code = %v, want VOICE_DISABLED", tc.path, body["code"])
		}
	}
}

// Package api wires the services into a Gin router.
package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"

	"github.com/kiitpulse/backend/auth"
	"github.com/kiitpulse/backend/campus"
	"github.com/kiitpulse/backend/chat"
	"github.com/kiitpulse/backend/domain"
	"github.com/kiitpulse/backend/moderation"
	"github.com/kiitpulse/backend/passport"
	"github.com/kiitpulse/backend/radar"
	"github.com/kiitpulse/backend/stage"
	"github.com/kiitpulse/backend/voice"
)

// CtxStudent is the Gin context key holding the authenticated student.
const CtxStudent = "pulse.student"

// Deps are everything the router needs.
type Deps struct {
	Log   *slog.Logger
	Auth  *auth.Service
	Radar *radar.Store
	Hub   *chat.Hub
	Redis *redis.Client
	// AllowOrigin is the single CORS origin allowed, or "*" for dev.
	AllowOrigin string
	// Voice is the LiveKit configuration. Zero value means voice is off.
	Voice voice.Config
	// WebRoot, when set, is a directory of built web assets served at /.
	//
	// One origin for app and API means no CORS preflight, and the WebSocket URL
	// the browser derives is the same host it loaded from - which is what makes
	// a single tunnel usable.
	WebRoot string
	// Stage tracks speaker grants per topic.
	Stage *stage.Registry
	// Passport awards badges from observed activity.
	Passport *passport.Tracker
	// OTP verifies mailbox ownership before a session is issued. Required
	// for sign-in; when nil, sign-in is refused rather than unverified.
	OTP *auth.OTPStore
	// Mailer delivers OTP codes. Nil + DevAuth false = sign-in unavailable
	// (503), never silently unverified.
	Mailer auth.Mailer
	// DevAuth returns the OTP in the response for local development only.
	// Set from KIITPULSE_AUTH_DEV_MODE; must never be on in production.
	DevAuth bool
	// Moderation is the report/block store. Built from Redis when nil.
	Moderation *moderation.Store
	// Moderators are rolls allowed to grant speaker slots and review
	// reports, from KIITPULSE_MODERATOR_ROLLS.
	Moderators map[string]bool
	// Reviewer is the env-gated Play-review sign-in path. Zero value =
	// disabled; see auth.ReviewerAccess for the safety properties.
	Reviewer auth.ReviewerAccess
}

// serveWeb serves the built Flutter app at / and keeps unknown paths on the
// app rather than 404ing, so a deep link still boots the client.
func serveWeb(r *gin.Engine, root string) {
	fs := http.Dir(root)

	// c.FileFromFS goes through http.FileServer, which answers a request for "/"
	// with a relative redirect to "./" and never serves the file. Writing the
	// bytes directly keeps "/" on the app shell.
	index := filepath.Join(root, "index.html")
	r.GET("/", func(c *gin.Context) { c.File(index) })

	// Flutter's loader asks for a fixed set of files under these prefixes.
	r.StaticFS("/assets", http.Dir(root+"/assets"))

	// Anything not claimed by an API route is a static file if it exists, else
	// the app shell. The API is registered first, so this cannot shadow it.
	r.NoRoute(func(c *gin.Context) {
		clean := strings.TrimPrefix(path.Clean(c.Request.URL.Path), "/")
		if clean != "" {
			if f, err := fs.Open(clean); err == nil {
				_ = f.Close()
				c.FileFromFS(clean, fs)
				return
			}
		}
		c.File(index)
	})
}

// NewRouter builds the HTTP surface.
//
// Route layout follows what the Flutter client's LiveGateway expects. Every
// authenticated route sits behind RequireSession, which is the only place a
// token is read.
func NewRouter(d Deps) *gin.Engine {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Moderation == nil && d.Redis != nil {
		d.Moderation = moderation.NewStore(d.Redis)
	}
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(requestLogger(d.Log))
	r.Use(cors(d.AllowOrigin))

	// voiceOff answers honestly when the voice gate is closed. Roster and
	// hand-raise state for a stage nobody can hear would be theatre.
	voiceOff := func(c *gin.Context) bool {
		if d.Voice.VoiceEnabled() {
			return false
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "voice stages are not enabled on this deployment",
			"code":  "VOICE_DISABLED",
		})
		return true
	}

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"sockets": d.Hub.ClientCount(),
		})
	})

	// Server feature flags the client renders honestly. Public and
	// secret-free by design: it says whether voice stages exist on this
	// deployment, nothing about how they are configured. The client must
	// treat a failed/absent config as "voice off" (safe default).
	r.GET("/config", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"voice_enabled": d.Voice.VoiceEnabled(),
		})
	})

	if d.WebRoot != "" {
		serveWeb(r, d.WebRoot)
	}

	// ---- auth ----------------------------------------------------------
	r.GET("/ws/topics/:topicID", webSocketRoute(d))

	r.POST("/auth/otp/request", func(c *gin.Context) {
		var body struct {
			Email string `json:"email"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "expected {\"email\":\"...\"}"})
			return
		}
		student, err := auth.StudentFromEmail(body.Email)
		if err != nil {
			writeStudentError(c, err)
			return
		}
		// Play reviewer identity: no mailbox exists, so no mail is sent.
		// The response shape and resend cooldown are identical to a normal
		// request so the endpoint does not reveal which address is the
		// reviewer. The code itself comes from Play App Access notes.
		if d.Reviewer.IsReviewer(student.Email) {
			if d.OTP == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{
					"error": "sign-in codes are not configured on this deployment",
					"code":  "OTP_DELIVERY_NOT_CONFIGURED",
				})
				return
			}
			if err := d.OTP.ClaimResendCooldown(c.Request.Context(), student.Email); err != nil {
				if errors.Is(err, auth.ErrOTPTooMany) {
					c.JSON(http.StatusTooManyRequests, gin.H{
						"error": "a code was just sent; wait a minute before asking again",
						"code":  "OTP_RESEND_TOO_SOON",
					})
					return
				}
				d.Log.Error("auth: reviewer otp request", "err", err)
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not send a sign-in code"})
				return
			}
			d.Log.Warn("auth: reviewer code requested", "email", student.Email)
			c.JSON(http.StatusOK, gin.H{"sent": true, "expires_in": int(auth.OTPTTL.Seconds())})
			return
		}
		if d.OTP == nil || (d.Mailer == nil && !d.DevAuth) {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"error": "sign-in codes are not configured on this deployment",
				"code":  "OTP_DELIVERY_NOT_CONFIGURED",
			})
			return
		}
		code, err := d.OTP.Request(c.Request.Context(), student.Email)
		if errors.Is(err, auth.ErrOTPTooMany) {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": "a code was just sent; wait a minute before asking again",
				"code":  "OTP_RESEND_TOO_SOON",
			})
			return
		}
		if err != nil {
			d.Log.Error("auth: otp request", "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not send a sign-in code"})
			return
		}
		resp := gin.H{"sent": true, "expires_in": int(auth.OTPTTL.Seconds())}
		if d.DevAuth {
			// Local development only: no mailbox exists, so the code comes
			// back in the response and the app shows it. Production must set
			// SMTP instead; main() refuses DevAuth with a public origin hint.
			d.Log.Warn("auth: DEV MODE otp issued", "email", student.Email)
			resp["dev_code"] = code
		} else if err := d.Mailer(c.Request.Context(), student.Email, code); err != nil {
			d.Log.Error("auth: otp delivery", "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not email your sign-in code"})
			return
		}
		c.JSON(http.StatusOK, resp)
	})

	r.POST("/auth/signin", func(c *gin.Context) {
		var body struct {
			Email string `json:"email"`
			Code  string `json:"code"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "expected {\"email\":\"...\",\"code\":\"123456\"}"})
			return
		}
		student, err := auth.StudentFromEmail(body.Email)
		if err != nil {
			writeStudentError(c, err)
			return
		}
		// The code is the verification. An email address alone proves
		// nothing: roll numbers are printed on ID cards.
		if d.OTP == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "sign-in is not configured on this deployment"})
			return
		}
		// The reviewer identity accepts only the operator-set reviewer
		// code, under the same attempt budget as a mailed OTP, and every
		// attempt is audit-logged. It never falls through to the mailed
		// code path: no code is ever mailed to that address.
		if d.Reviewer.IsReviewer(student.Email) {
			if err := d.OTP.VerifyReviewerCode(c.Request.Context(), d.Reviewer, body.Code); err != nil {
				d.Log.Warn("auth: reviewer sign-in rejected", "email", student.Email)
				if errors.Is(err, auth.ErrOTPInvalid) {
					c.JSON(http.StatusUnauthorized, gin.H{
						"error": "that code is wrong or expired; request a new one",
						"code":  "OTP_INVALID",
					})
					return
				}
				d.Log.Error("auth: reviewer verify", "err", err)
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not verify your code"})
				return
			}
			d.Log.Warn("auth: reviewer sign-in", "email", student.Email)
		} else if err := d.OTP.Verify(c.Request.Context(), student.Email, body.Code); err != nil {
			if errors.Is(err, auth.ErrOTPInvalid) {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error": "that code is wrong or expired; request a new one",
					"code":  "OTP_INVALID",
				})
				return
			}
			d.Log.Error("auth: otp verify", "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not verify your code"})
			return
		}
		token, expiresIn, err := d.Auth.Issue(student)
		if err != nil {
			d.Log.Error("auth: issue token", "err", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not issue session"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"email":       student.Email,
			"roll_number": student.RollNumber,
			"branch_tag":  student.BranchTag,
			"token":       token,
			"expires_in":  expiresIn,
		})
	})

	// ---- authenticated -------------------------------------------------
	authed := r.Group("/", requireSession(d))

	authed.GET("/radar/zones/:zone", func(c *gin.Context) {
		zone := campus.ParseZone(c.Param("zone"))
		if !zone.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown campus zone"})
			return
		}
		limit := int64(50)
		topics, err := d.Radar.ZoneTopics(c.Request.Context(), zone, limit)
		if err != nil {
			d.Log.Error("radar: zone topics", "zone", zone.Key(), "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "radar unavailable"})
			return
		}
		// Voice telemetry is only claimed when voice is actually enabled
		// on this deployment. With the gate off the radar must not draw
		// live-stage cards for stages nobody can join.
		if d.Voice.VoiceEnabled() && d.Stage != nil {
			for i := range topics {
				members := d.Stage.Members(topics[i].ID)
				speakers := int32(0)
				for _, m := range members {
					if m.Role == domain.StageRoleSpeaker || m.Role == domain.StageRoleModerator {
						speakers++
					}
				}
				topics[i].ActiveSpeakers = speakers
				topics[i].ActiveListeners = int32(len(members)) - speakers
				topics[i].HasActiveVoiceStage = len(members) > 0
			}
		}
		c.JSON(http.StatusOK, topics)
	})

	authed.GET("/radar/zones/:zone/population", func(c *gin.Context) {
		zone := campus.ParseZone(c.Param("zone"))
		count, err := d.Radar.ZonePopulation(c.Request.Context(), zone)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "population unavailable"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"zone": zone.Key(), "count": count})
	})

	authed.POST("/radar/topics", func(c *gin.Context) {
		var body struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			CampusZone  string `json:"campus_zone"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid topic body"})
			return
		}
		title := strings.TrimSpace(body.Title)
		desc := strings.TrimSpace(body.Description)
		if title == "" || desc == "" || len(title) > 48 || len(desc) > 180 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "title (1-48) and description (1-180) are required",
			})
			return
		}
		zone := campus.ParseZone(body.CampusZone)
		if !zone.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown campus zone"})
			return
		}

		topic := domain.TopicPulse{
			ID:            newID("t"),
			Title:         title,
			Description:   desc,
			Zone:          int32(zone),
			MessageCount:  1,
			CreatedAtUnix: time.Now().Unix(),
		}
		created, err := d.Radar.CreateTopic(c.Request.Context(), topic)
		if err != nil {
			d.Log.Error("radar: create topic", "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not create topic"})
			return
		}
		// Credit the student who opened it, and note which zone they were in.
		if d.Passport != nil {
			roll := c.MustGet(CtxStudent).(domain.Student).RollNumber
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = d.Passport.RecordTopic(ctx, roll)
				_ = d.Passport.RecordZone(ctx, roll, campus.ParseZone(body.CampusZone).Key())
			}()
		}

		c.JSON(http.StatusCreated, created)
	})

	// ---- voice ---------------------------------------------------------
	authed.POST("/voice/token", func(c *gin.Context) {
		var body struct {
			TopicID   string `json:"topic_id"`
			AsSpeaker bool   `json:"as_speaker"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.TopicID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "topic_id is required"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)

		// Publish rights are decided here, never by the client. `as_speaker` is
		// only a hint: it is ignored unless the server has already granted this
		// student a speaker slot for this topic.
		canPublish := d.Stage != nil && d.Stage.IsSpeaker(body.TopicID, student.RollNumber)
		if body.AsSpeaker && !canPublish {
			// Asking nicely does not grant it. Answer honestly rather than
			// silently degrading: the app shows "waiting for the stage".
			c.JSON(http.StatusForbidden, gin.H{
				"error": "you are not speaking on this stage yet",
				"code":  "SPEAKER_NOT_GRANTED",
			})
			return
		}

		token, room, err := voice.Mint(d.Voice, voice.TokenRequest{
			TopicID:    body.TopicID,
			Roll:       student.RollNumber,
			CanPublish: canPublish,
		})
		if errors.Is(err, voice.ErrNotConfigured) {
			c.JSON(http.StatusOK, gin.H{
				"token":   "",
				"ws_url":  "",
				"room":    voice.RoomName(body.TopicID),
				"publish": false,
				"note":    "voice stages are not enabled on this deployment",
			})
			return
		}
		if err != nil {
			d.Log.Error("voice: mint token", "err", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not mint a voice token"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"token":   token,
			"ws_url":  d.Voice.URL,
			"room":    room,
			"publish": canPublish,
		})
	})

	// Granting a speaker slot. In a full build this is moderator-only; the
	// gate is here so the boundary exists even before roles ship.
	authed.POST("/voice/stage/:topicID/speakers", func(c *gin.Context) {
		if voiceOff(c) {
			return
		}
		topicID := c.Param("topicID")
		var body struct {
			Roll string `json:"roll"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.Roll == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "roll is required"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)

		// Only a moderator (KIITPULSE_MODERATOR_ROLLS) may grant a speaker
		// slot, to anyone including themselves. The previous rule let any
		// student promote themselves, which made the hand-raise queue and
		// the publish grant decorative.
		if !d.Moderators[student.RollNumber] {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "promoting a student requires the moderator role",
				"code":  "MODERATOR_REQUIRED",
			})
			return
		}
		if d.Stage == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "stage unavailable"})
			return
		}
		d.Stage.GrantSpeaker(topicID, body.Roll)
		c.JSON(http.StatusOK, gin.H{"topic_id": topicID, "roll": body.Roll, "speaker": true})
	})

	authed.POST("/voice/hand-raise", func(c *gin.Context) {
		if voiceOff(c) {
			return
		}
		var body struct {
			TopicID string `json:"topic_id"`
			Raised  bool   `json:"raised"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.TopicID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "topic_id is required"})
			return
		}
		if d.Stage == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "stage unavailable"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)
		role := d.Stage.SetHand(body.TopicID, student.RollNumber, body.Raised)
		c.JSON(http.StatusOK, gin.H{
			"topic_id": body.TopicID,
			"raised":   role == domain.StageRoleHandRaised,
			"role":     role,
		})
	})

	// Joining a stage is what makes someone appear on the roster and what the
	// radar scores as a voice join. Without this the stage had no members and
	// the 3.5x voice weight in the velocity formula was never triggered.
	authed.POST("/voice/stage/:topicID/join", func(c *gin.Context) {
		if voiceOff(c) {
			return
		}
		topicID := c.Param("topicID")
		if d.Stage == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "stage unavailable"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)
		d.Stage.Join(topicID, student.RollNumber)

		if d.Passport != nil {
			go func(roll string) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = d.Passport.RecordVoiceJoin(ctx, roll)
			}(student.RollNumber)
		}

		// Score the join. Fire-and-forget: a radar hiccup must not stop someone
		// entering a room.
		if topic, err := d.Radar.Topic(c.Request.Context(), topicID); err == nil {
			go func(zone campus.Zone) {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = d.Radar.RecordEvent(ctx, zone, topicID, radar.EventVoiceJoin)
			}(campus.Zone(topic.Zone))
		}

		c.JSON(http.StatusOK, gin.H{
			"topic_id": topicID,
			"role":     d.Stage.Role(topicID, student.RollNumber),
			"members":  d.Stage.Members(topicID),
		})
	})

	authed.POST("/voice/stage/:topicID/leave", func(c *gin.Context) {
		topicID := c.Param("topicID")
		student := c.MustGet(CtxStudent).(domain.Student)
		if d.Stage != nil {
			d.Stage.Leave(topicID, student.RollNumber)
		}
		c.JSON(http.StatusOK, gin.H{"topic_id": topicID, "left": true})
	})

	authed.GET("/voice/stage/:topicID", func(c *gin.Context) {
		topicID := c.Param("topicID")
		var members []domain.StageMember
		if d.Stage != nil {
			members = d.Stage.Members(topicID)
		}
		if members == nil {
			members = []domain.StageMember{}
		}
		c.JSON(http.StatusOK, gin.H{
			"topic_id":      topicID,
			"members":       members,
			"count":         len(members),
			"voice_enabled": d.Voice.VoiceEnabled(),
		})
	})

	// ---- reactions -----------------------------------------------------
	// Reactions feed the radar at 0.25 of a message each. They are counted, not
	// stored per-user: an ephemeral campus pulse does not need a permanent
	// record of who tapped fire on a 24-hour topic.
	authed.POST("/topics/:topicID/react", func(c *gin.Context) {
		topicID := c.Param("topicID")
		var body struct {
			Kind domain.ReactionKind `json:"kind"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid reaction body"})
			return
		}
		if !body.Kind.Valid() {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "kind must be one of fire, agree, ask",
				"code":  "UNKNOWN_REACTION",
			})
			return
		}

		topic, err := d.Radar.Topic(c.Request.Context(), topicID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "no such topic"})
			return
		}

		if err := d.Radar.RecordEvent(c.Request.Context(), campus.Zone(topic.Zone),
			topicID, radar.EventReaction); err != nil {
			d.Log.Error("record reaction", "topic", topicID, "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not record reaction"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"topic_id": topicID, "kind": body.Kind})
	})

	// ---- chat history --------------------------------------------------
	authed.GET("/topics/:topicID/messages", func(c *gin.Context) {
		// History is a capped Redis list that expires with the topic, so an
		// ephemeral room really is ephemeral. Decoded here rather than passed
		// through raw so a corrupt entry is skipped instead of corrupting the
		// whole response.
		topicID := c.Param("topicID")
		limit := 50
		if q := c.Query("limit"); q != "" {
			if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		messages, err := d.Radar.RecentMessages(c.Request.Context(), topicID, limit)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "history unavailable"})
			return
		}
		// Auto-hidden (reported by 3+ students) and blocked senders never
		// reach the reader, including on a fresh history load.
		if d.Moderation != nil {
			student := c.MustGet(CtxStudent).(domain.Student)
			hidden, herr := d.Moderation.HiddenMessages(c.Request.Context(), topicID)
			blocked, berr := d.Moderation.Blocked(c.Request.Context(), student.RollNumber)
			if herr == nil && berr == nil {
				blockedSet := make(map[string]bool, len(blocked))
				for _, roll := range blocked {
					blockedSet[roll] = true
				}
				kept := messages[:0]
				for _, m := range messages {
					if hidden[m.ID] || blockedSet[m.SenderRoll] {
						continue
					}
					kept = append(kept, m)
				}
				messages = kept
			}
		}
		if messages == nil {
			messages = []domain.EphemeralMessage{}
		}
		c.JSON(http.StatusOK, messages)
	})

	// ---- moderation ----------------------------------------------------
	authed.POST("/moderation/report", func(c *gin.Context) {
		var body struct {
			TopicID      string `json:"topic_id"`
			MessageID    string `json:"message_id"`
			ReportedRoll string `json:"reported_roll"`
			Reason       string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || d.Moderation == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid report body"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)
		count, hidden, err := d.Moderation.Report(c.Request.Context(), moderation.Report{
			ReporterRoll: student.RollNumber,
			ReportedRoll: body.ReportedRoll,
			TopicID:      body.TopicID,
			MessageID:    body.MessageID,
			Reason:       body.Reason,
		})
		if errors.Is(err, moderation.ErrInvalid) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "topic_id, message_id, reported_roll and a reason are required"})
			return
		}
		if err != nil {
			d.Log.Error("moderation: report", "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not record your report"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"reported": true, "reports": count, "hidden": hidden})
	})

	authed.POST("/moderation/block", func(c *gin.Context) {
		var body struct {
			Roll string `json:"roll"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || d.Moderation == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "roll is required"})
			return
		}
		student := c.MustGet(CtxStudent).(domain.Student)
		if err := d.Moderation.Block(c.Request.Context(), student.RollNumber, body.Roll); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot block that roll"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"blocked": body.Roll})
	})

	authed.DELETE("/moderation/block/:roll", func(c *gin.Context) {
		student := c.MustGet(CtxStudent).(domain.Student)
		if d.Moderation == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "moderation unavailable"})
			return
		}
		_ = d.Moderation.Unblock(c.Request.Context(), student.RollNumber, c.Param("roll"))
		c.JSON(http.StatusOK, gin.H{"unblocked": c.Param("roll")})
	})

	authed.GET("/moderation/blocks", func(c *gin.Context) {
		student := c.MustGet(CtxStudent).(domain.Student)
		if d.Moderation == nil {
			c.JSON(http.StatusOK, gin.H{"blocked": []string{}})
			return
		}
		blocked, err := d.Moderation.Blocked(c.Request.Context(), student.RollNumber)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not load your block list"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"blocked": blocked})
	})

	// Account deletion (Play requirement for apps with accounts). There is
	// no permanent account record: identity is the mailbox, activity
	// counters expire in 7 days, messages in 24h. Deleting removes what
	// exists now: activity, passport zones, block list and zone presence.
	authed.DELETE("/account", func(c *gin.Context) {
		student := c.MustGet(CtxStudent).(domain.Student)
		ctx := c.Request.Context()
		if d.Redis != nil {
			keys := []string{"kiit:student:" + student.RollNumber, "kiit:student:" + student.RollNumber + ":zones"}
			for _, zone := range campus.AllPhysicalZones() {
				_ = d.Redis.SRem(ctx, "kiit:zone:"+zone.Key()+":presence", student.RollNumber).Err()
			}
			_ = d.Redis.Del(ctx, keys...).Err()
		}
		if d.Moderation != nil {
			_ = d.Moderation.DeleteStudentData(ctx, student.RollNumber)
		}
		c.JSON(http.StatusOK, gin.H{"deleted": true})
	})

	// ---- passport ------------------------------------------------------
	authed.GET("/passport/:roll", func(c *gin.Context) {
		student := c.MustGet(CtxStudent).(domain.Student)
		// A student may only read their own passport.
		if c.Param("roll") != student.RollNumber {
			c.JSON(http.StatusForbidden, gin.H{"error": "you can only read your own passport"})
			return
		}
		if d.Passport == nil {
			c.JSON(http.StatusOK, []any{})
			return
		}

		activity, err := d.Passport.Activity(c.Request.Context(), student.RollNumber)
		if err != nil {
			d.Log.Error("passport: read activity", "roll", student.RollNumber, "err", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not read your passport"})
			return
		}

		badges := passport.Award(activity)
		passport.SortByIssued(badges)
		c.JSON(http.StatusOK, badges)
	})

	return r
}

func writeStudentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, auth.ErrNotCampus):
		c.JSON(http.StatusForbidden, gin.H{
			"error": "only verified @kiit.ac.in student accounts are permitted",
			"code":  "KIIT_DOMAIN_REQUIRED",
		})
	case errors.Is(err, auth.ErrInvalidRoll):
		c.JSON(http.StatusForbidden, gin.H{
			"error": "use your roll number as the email local part, e.g. 241551058@kiit.ac.in",
			"code":  "KIIT_ROLL_INVALID",
		})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "sign-in failed"})
	}
}

// requireSession validates the bearer token and stores the student on the
// context. This is the only place a token is read.
func requireSession(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(header, prefix) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
			return
		}
		student, err := d.Auth.Verify(strings.TrimPrefix(header, prefix))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "session expired or invalid",
				"code":  "UNAUTHENTICATED",
			})
			return
		}
		c.Set(CtxStudent, student)
		c.Next()
	}
}

func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		// Health checks would otherwise dominate the log.
		if c.Request.URL.Path == "/healthz" {
			return
		}
		log.Info("http",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(),
		)
	}
}

// cors allows the app origin. `*` is for local development only.
func cors(origin string) gin.HandlerFunc {
	if origin == "" {
		origin = "*"
	}
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

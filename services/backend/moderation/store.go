// Package moderation is the UGC safety floor: report, block, auto-hide.
//
// Play requires apps with user-generated content to let users report and
// block, and to act on reports. "Act" here is concrete and automatic: a
// message reported by three distinct students is hidden from history for
// everyone, and every report is kept (30 days) for a human moderator to
// review. Blocking is per-student and enforced in history server-side and in
// the live stream client-side.
package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// HideThreshold is distinct reporters, not report count, so one student
	// tapping report repeatedly cannot censor a room.
	HideThreshold = 3
	reportTTL     = 30 * 24 * time.Hour
	blockTTL      = 365 * 24 * time.Hour
)

var ErrInvalid = errors.New("moderation: invalid report")

type Store struct{ rdb *redis.Client }

func NewStore(rdb *redis.Client) *Store { return &Store{rdb: rdb} }

type Report struct {
	ReporterRoll string `json:"reporter_roll"`
	ReportedRoll string `json:"reported_roll"`
	TopicID      string `json:"topic_id"`
	MessageID    string `json:"message_id"`
	Reason       string `json:"reason"`
	AtUnix       int64  `json:"at_unix"`
}

func reportersKey(messageID string) string { return "kiit:mod:reporters:" + messageID }
func hiddenKey(topicID string) string      { return "kiit:mod:hidden:" + topicID }
func blocksKey(roll string) string         { return "kiit:mod:blocks:" + roll }

const reportLogKey = "kiit:mod:reportlog"

// Report records a report and hides the message once HideThreshold distinct
// students have reported it. Returns the distinct-reporter count and whether
// the message is now hidden.
func (s *Store) Report(ctx context.Context, r Report) (int, bool, error) {
	r.Reason = strings.TrimSpace(r.Reason)
	if r.ReporterRoll == "" || r.ReportedRoll == "" || r.TopicID == "" ||
		r.MessageID == "" || r.Reason == "" || len(r.Reason) > 280 ||
		r.ReporterRoll == r.ReportedRoll {
		return 0, false, ErrInvalid
	}
	r.AtUnix = time.Now().Unix()
	body, err := json.Marshal(r)
	if err != nil {
		return 0, false, err
	}
	pipe := s.rdb.Pipeline()
	pipe.SAdd(ctx, reportersKey(r.MessageID), r.ReporterRoll)
	pipe.Expire(ctx, reportersKey(r.MessageID), reportTTL)
	pipe.RPush(ctx, reportLogKey, body)
	pipe.LTrim(ctx, reportLogKey, -1000, -1)
	pipe.Expire(ctx, reportLogKey, reportTTL)
	count := pipe.SCard(ctx, reportersKey(r.MessageID))
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, false, err
	}
	n := int(count.Val())
	hidden := n >= HideThreshold
	if hidden {
		pipe = s.rdb.Pipeline()
		pipe.SAdd(ctx, hiddenKey(r.TopicID), r.MessageID)
		pipe.Expire(ctx, hiddenKey(r.TopicID), reportTTL)
		if _, err := pipe.Exec(ctx); err != nil {
			return n, false, err
		}
	}
	return n, hidden, nil
}

// HiddenMessages returns message ids auto-hidden in a topic.
func (s *Store) HiddenMessages(ctx context.Context, topicID string) (map[string]bool, error) {
	ids, err := s.rdb.SMembers(ctx, hiddenKey(topicID)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (s *Store) Block(ctx context.Context, roll, blocked string) error {
	if roll == "" || blocked == "" || roll == blocked {
		return ErrInvalid
	}
	pipe := s.rdb.Pipeline()
	pipe.SAdd(ctx, blocksKey(roll), blocked)
	pipe.Expire(ctx, blocksKey(roll), blockTTL)
	_, err := pipe.Exec(ctx)
	return err
}

func (s *Store) Unblock(ctx context.Context, roll, blocked string) error {
	return s.rdb.SRem(ctx, blocksKey(roll), blocked).Err()
}

func (s *Store) Blocked(ctx context.Context, roll string) ([]string, error) {
	out, err := s.rdb.SMembers(ctx, blocksKey(roll)).Result()
	if errors.Is(err, redis.Nil) {
		return []string{}, nil
	}
	if out == nil {
		out = []string{}
	}
	return out, err
}

// DeleteStudentData removes everything moderation holds about a student who
// deletes their account. Reports they filed stay in the log (a moderator may
// still need them) but their block list goes.
func (s *Store) DeleteStudentData(ctx context.Context, roll string) error {
	return s.rdb.Del(ctx, blocksKey(roll)).Err()
}

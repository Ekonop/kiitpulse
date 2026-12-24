package moderation

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestReportAutoHidesAtThreshold(t *testing.T) {
	mr := miniredis.RunT(t)
	s := NewStore(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()
	report := func(reporter string) (int, bool) {
		n, hidden, err := s.Report(ctx, Report{
			ReporterRoll: reporter, ReportedRoll: "999", TopicID: "t1",
			MessageID: "m1", Reason: "harassment",
		})
		if err != nil {
			t.Fatal(err)
		}
		return n, hidden
	}
	if n, hidden := report("111"); n != 1 || hidden {
		t.Fatalf("first report n=%d hidden=%v", n, hidden)
	}
	// Same reporter again must not move the count.
	if n, hidden := report("111"); n != 1 || hidden {
		t.Fatalf("duplicate report n=%d hidden=%v", n, hidden)
	}
	report("222")
	if n, hidden := report("333"); n != 3 || !hidden {
		t.Fatalf("threshold report n=%d hidden=%v", n, hidden)
	}
	hidden, err := s.HiddenMessages(ctx, "t1")
	if err != nil || !hidden["m1"] {
		t.Fatalf("hidden set = %v err=%v", hidden, err)
	}
}

func TestBlockList(t *testing.T) {
	mr := miniredis.RunT(t)
	s := NewStore(redis.NewClient(&redis.Options{Addr: mr.Addr()}))
	ctx := context.Background()
	if err := s.Block(ctx, "111", "222"); err != nil {
		t.Fatal(err)
	}
	blocked, err := s.Blocked(ctx, "111")
	if err != nil || len(blocked) != 1 || blocked[0] != "222" {
		t.Fatalf("blocked = %v err=%v", blocked, err)
	}
	if err := s.Block(ctx, "111", "111"); err == nil {
		t.Fatal("self-block must fail")
	}
	if err := s.Unblock(ctx, "111", "222"); err != nil {
		t.Fatal(err)
	}
	blocked, _ = s.Blocked(ctx, "111")
	if len(blocked) != 0 {
		t.Fatalf("after unblock = %v", blocked)
	}
}

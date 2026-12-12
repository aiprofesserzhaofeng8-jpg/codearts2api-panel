package jobs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
)

func TestClaimJobsShutdown(t *testing.T) {
	store, rewards, _ := rewardFixture(t)
	for _, id := range []string{"a", "b", "c", "disabled"} {
		store.UpsertAccount(&accounts.Account{ID: id, Enabled: id != "disabled"})
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	j := NewClaimJobs(ctx, rewards)
	started := make(chan time.Duration, 3)
	var calls atomic.Int32
	job := j.Start(RewardOperations{
		Native: func(ctx context.Context, _ *accounts.Account) (string, error) {
			calls.Add(1)
			deadline, _ := ctx.Deadline()
			started <- time.Until(deadline)
			<-ctx.Done()
			return "", ctx.Err()
		},
		DescribeError: func(err error) string { return err.Error() },
	})
	select {
	case d := <-started:
		if d < 59*time.Second || d > 60*time.Second {
			t.Fatalf("account deadline %s", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first claim did not start")
	}
	stop()
	select {
	case <-job.finished:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not exit")
	}
	got := j.Current()
	if got.Status != "canceled" || got.Total != 3 || got.Done != 3 || got.Succeeded != 0 || calls.Load() != 1 {
		t.Fatalf("unexpected shutdown: %+v", got)
	}
	for _, row := range got.Results[1:] {
		if row["ok"] != false || row["message"] != "已取消" || store.Account(row["id"].(string)).LastClaimErr != "" {
			t.Fatalf("unstarted: %+v", row)
		}
	}
}

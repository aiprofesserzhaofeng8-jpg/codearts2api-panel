package jobs

import (
	"context"
	"crypto/rand"
	"sync/atomic"
	"time"
)

// ClaimJob is an immutable snapshot. The single writer only appends beyond
// published prefixes and never edits a completed result.
type ClaimJob struct {
	ID        string           `json:"job_id"`
	Status    string           `json:"status"`
	Total     int              `json:"total"`
	Done      int              `json:"done"`
	Succeeded int              `json:"succeeded"`
	Results   []map[string]any `json:"results"`
	finished  chan struct{}
}

type ClaimJobs struct {
	ctx     context.Context
	rewards *Rewards
	current atomic.Pointer[ClaimJob]
}

func NewClaimJobs(ctx context.Context, rewards *Rewards) *ClaimJobs {
	return &ClaimJobs{ctx: ctx, rewards: rewards}
}

func (j *ClaimJobs) Current() *ClaimJob { return j.current.Load() }

func (j *ClaimJobs) Start(ops RewardOperations) *ClaimJob {
	old := j.Current()
	if old != nil && old.Status == "running" {
		return old
	}
	targets := batchTargets(j.rewards.store.Accounts(), ops)
	job := &ClaimJob{
		ID: rand.Text(), Status: "running", Total: len(targets),
		Results: []map[string]any{}, finished: make(chan struct{}),
	}
	if !j.current.CompareAndSwap(old, job) {
		return j.Current()
	}
	today := time.Now().Format("2006-01-02")
	go func() {
		defer close(job.finished)
		publish := func(rows []map[string]any, succeeded int) {
			next := *job
			next.Done, next.Succeeded, next.Results = len(rows), succeeded, rows
			if next.Done == next.Total {
				next.Status = "completed"
				if j.ctx.Err() != nil {
					next.Status = "canceled"
				}
			}
			j.current.Store(&next)
		}
		if len(targets) == 0 {
			publish(job.Results, 0)
			return
		}
		j.rewards.batch(j.ctx, targets, today, ops, publish)
	}()
	return job
}

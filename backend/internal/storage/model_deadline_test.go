package storage

import (
	"testing"
	"time"
)

func TestModelDeadlineAtSchedulingBoundary(t *testing.T) {
	for _, deadline := range []int64{1060, 1061} {
		s := testPool(t, 2)
		now := int64(1000)
		s.pool.now = func() time.Time { return time.Unix(now, 0) }
		s.MarkModelFailure("0", "shared", "limited", 5, deadline, true)
		take := func(model string, onlyA bool, want string) {
			t.Helper()
			var exclude map[string]bool
			if onlyA {
				exclude = map[string]bool{"1": true}
			}
			account, release := s.AcquireAccountForModel("", model, exclude)
			defer release()
			id := ""
			if account != nil {
				id = account.ID
			}
			if id != want {
				t.Fatalf("t=%d model=%s onlyA=%t got=%q want=%q", now, model, onlyA, id, want)
			}
		}
		now = 1005
		take("shared", true, "")
		take("other", true, "0")
		now = deadline - 1
		take("shared", false, "1")
		take("shared", true, "")
		now = deadline
		take("shared", true, "0")
	}
}

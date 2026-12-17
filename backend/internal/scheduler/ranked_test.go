package scheduler

import "testing"

func TestSelectRanked(t *testing.T) {
	// Draw every ticket exactly once so even a small change in weights is visible.
	for _, strategy := range []string{"least_inflight", "round_robin"} {
		pool := []Ranked{{Priority: 8, Weight: 100}, {Priority: 1, Weight: 100}, {Priority: 2, Weight: 1}, {Priority: 2, Weight: 3}, {Priority: 2, Weight: 2, InFlight: 1}}
		want := []int{2, 3, 3, 3}
		if strategy == "round_robin" {
			want = append(want, 4, 4)
		}
		for roll, expected := range want {
			got, next := SelectRanked(len(pool), 4, strategy, func(i int) (Ranked, bool) {
				return pool[i], i != 0
			}, func(total int) int {
				if total != len(want) {
					t.Fatalf("total = %d", total)
				}
				return roll
			})
			if got != expected || next != (got+1)%len(pool) {
				t.Fatal(strategy, roll, got, next)
			}
		}
	}
	for _, strategy := range []string{"least_inflight", "round_robin", "sequential_exhaust"} {
		for _, cursor := range []int{0, 1, 2} {
			for _, empty := range []bool{true, false} {
				f := func(i int) (bool, int) { return !empty && i != 0, i % 2 }
				expected, next := Select(3, cursor, strategy, f)
				got, ni := SelectRanked(3, cursor, strategy, func(i int) (Ranked, bool) {
					eligible, load := f(i)
					return Ranked{InFlight: load, Weight: 1}, eligible
				}, func(int) int { t.Fatal("equal weights must not draw"); return 0 })
				if got != expected || ni != next {
					t.Fatal(strategy, cursor, empty, got, ni)
				}
			}
		}
	}
}

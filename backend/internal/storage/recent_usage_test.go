package storage

import "testing"

func TestRecentUsageReadOnlyTail(t *testing.T) {
	s := &Store{st: &State{}}
	s.st.Logs = []LogEntry{{Status: 200}, {Status: 502}}
	if got := s.RecentUsage(1); len(got) != 1 || got[0].Status != 502 || s.st.UsageHistoryInitialized {
		t.Fatalf("legacy scrape changed history or missed newest log: %v", got)
	}
	s.ClearLogs()
	if len(s.RecentUsage(0)) != 0 {
		t.Fatal("zero limit returned data")
	}
	window := s.RecentUsage(1000)
	if len(window) != 2 || window[0].Status != 200 || window[1].Status != 502 {
		t.Fatal("lost usage after log cleanup")
	}
	window[1].Status = 400
	if s.RecentUsage(1)[0].Status != 502 {
		t.Fatal("caller modified stored entry")
	}
}

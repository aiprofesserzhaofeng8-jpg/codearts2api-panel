package usage

import "testing"

func TestPassiveHealthReferenceWindow(t *testing.T) {
	ms := func(v int64) *int64 { return &v }
	a := func(n int, platform string, status int) RequestAttempt {
		return RequestAttempt{Number: n, Model: platform + "/cn/shared", Status: status}
	}
	records := []LogEntry{
		{Time: 10, RequestKind: "inference", GroupID: "G1", Stream: true, Status: 200, Attempts: 1, LatencyMS: 300, FirstTokenMS: ms(100), AttemptDetails: []RequestAttempt{a(1, "A", 200)}},
		{Time: 11, RequestKind: "summary", GroupID: "G1", Stream: true, Status: 200, Attempts: 2, LatencyMS: 900, FirstTokenMS: ms(400), AttemptDetails: []RequestAttempt{a(1, "A", 429), a(2, "B", 200)}},
		{Time: 12, RequestKind: "inference", GroupID: "G2", Status: 502, Attempts: 1, LatencyMS: 1200, AttemptDetails: []RequestAttempt{a(1, "A", 502)}},
		{Time: 13, RequestKind: "inference", GroupID: "G2", Status: 200, Attempts: 1, LatencyMS: 500, AttemptDetails: []RequestAttempt{a(1, "B", 200)}},
		{Time: 14, RequestKind: "inference", Status: 503, LatencyMS: 20},
		{Time: 15, RequestKind: "inference", Status: 400, ClientRejected: true},
	}
	for _, kind := range []string{"growth", "search", "probe", ""} {
		records = append(records, LogEntry{Time: 12, RequestKind: kind, Status: 200})
	}
	r := PassiveHealth(records, HealthQuery{To: 16})
	if r.Final != (HealthCounts{5, 3}) || r.First != (HealthCounts{4, 2}) || r.Attempts != 5 || r.Recovered != 1 || r.ClientRejected != 1 {
		t.Fatalf("logical requests %+v", r)
	}
	if r.FirstToken.Count != 2 || *r.FirstToken.P50 != 100 || *r.FirstToken.P95 != 400 || r.Latency.Count != 5 || *r.Latency.P50 != 500 || *r.Latency.P95 != 1200 {
		t.Fatal("timing", r)
	}
	if len(r.Sources) != 2 || r.Sources[0].First != (HealthCounts{3, 1}) || r.Sources[0].Attempts != (HealthCounts{3, 1}) || r.Sources[1].First != (HealthCounts{1, 1}) || r.Sources[1].Attempts != (HealthCounts{2, 2}) {
		t.Fatal(r.Sources)
	}
	g1 := PassiveHealth(records, HealthQuery{To: 16, Group: "G1"})
	if g1.Final != (HealthCounts{2, 2}) || g1.First != (HealthCounts{2, 1}) || g1.Attempts != 3 {
		t.Fatal(g1)
	}
	empty := PassiveHealth(records, HealthQuery{From: 20, To: 30})
	if empty.Final.Known != 0 || empty.Latency.P50 != nil || empty.FirstToken.P95 != nil {
		t.Fatal(empty)
	}
}

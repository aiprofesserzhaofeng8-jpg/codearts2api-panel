package usage

// RecentHealth attributes a settled request to its final provider, even if
// earlier attempts used another platform. Searches have a separate denominator.
type RecentHealth struct {
	Requests, Searches HealthCounts
	FirstToken         HealthDistribution
	AccountNameChanges int
}

func RecentByProvider(records []LogEntry, label func(string) string) map[string]*RecentHealth {
	result := make(map[string]*RecentHealth)
	times := make(map[string][]int64)
	for i := range records {
		e := &records[i]
		if e.ClientRejected || (e.RequestKind != "inference" && e.RequestKind != "summary" && e.RequestKind != "search") {
			continue
		}
		name := label(e.Provider)
		h := result[name]
		if h == nil {
			h = &RecentHealth{}
			result[name] = h
		}
		ok := e.succeeded()
		if e.RequestKind == "search" {
			h.Searches.observe(ok)
			continue
		}
		h.Requests.observe(ok)
		if ok && e.Stream && e.FirstTokenMS != nil && *e.FirstTokenMS >= 0 {
			times[name] = append(times[name], *e.FirstTokenMS)
		}
		// Account is a display name, not a stable ID. Do not infer switches
		// from the retry count, or across missing attempts.
		for j := 1; j < len(e.AttemptDetails); j++ {
			a, b := &e.AttemptDetails[j-1], &e.AttemptDetails[j]
			if a.Number > 0 && b.Number == a.Number+1 && a.Account != "" && b.Account != "" && a.Account != b.Account {
				h.AccountNameChanges++
			}
		}
	}
	for name, ms := range times {
		result[name].FirstToken = distribution(ms)
	}
	return result
}

// Passive health is computed from settled logical requests. Attempts describe
// individual sources and must not increase the request denominator.
package usage

import (
	"slices"
	"strings"
)

type HealthQuery struct {
	From, To                         int64
	Group, Provider, Model, Protocol string
}
type HealthCounts struct {
	Known     int `json:"known"`
	Succeeded int `json:"succeeded"`
}
type HealthDistribution struct {
	Count int    `json:"count"`
	P50   *int64 `json:"p50_ms"`
	P95   *int64 `json:"p95_ms"`
}
type SourceHealth struct {
	Provider string       `json:"provider"`
	Model    string       `json:"model"`
	First    HealthCounts `json:"first"`
	Attempts HealthCounts `json:"attempts"`
}
type HealthReport struct {
	From           int64              `json:"from"`
	To             int64              `json:"to"`
	ActualFrom     int64              `json:"actual_from"`
	Truncated      bool               `json:"truncated"`
	Final          HealthCounts       `json:"final"`
	First          HealthCounts       `json:"first"`
	Attempts       int                `json:"attempts"`
	Recovered      int                `json:"recovered"`
	ClientRejected int                `json:"client_rejected"`
	FirstToken     HealthDistribution `json:"first_token"`
	Latency        HealthDistribution `json:"latency"`
	Sources        []SourceHealth     `json:"sources"`
}

func distribution(ms []int64) HealthDistribution {
	n := len(ms)
	if n == 0 {
		return HealthDistribution{}
	}
	slices.Sort(ms)
	return HealthDistribution{n, &ms[(50*n+99)/100-1], &ms[(95*n+99)/100-1]}
}
func (c *HealthCounts) observe(ok bool) {
	c.Known++
	if ok {
		c.Succeeded++
	}
}

func (e *LogEntry) succeeded() bool {
	return e.Status >= 200 && e.Status < 300 && e.Err == ""
}

func PassiveHealth(records []LogEntry, q HealthQuery) HealthReport {
	out := HealthReport{From: q.From, To: q.To, ActualFrom: q.From, Sources: []SourceHealth{}}
	sources := map[[2]string]*SourceHealth{}
	var ttft, latency []int64
	var oldest int64
	for _, e := range records {
		if oldest == 0 || e.Time < oldest {
			oldest = e.Time
		}
		if e.Time < q.From || e.Time > q.To || (e.RequestKind != "inference" && e.RequestKind != "summary") {
			continue
		}
		if q.Group != "" && !(q.Group == "@unknown" && e.GroupID == "") && e.GroupID != q.Group {
			continue
		}
		if q.Protocol != "" && q.Protocol != e.Protocol {
			continue
		}
		if e.ClientRejected {
			out.ClientRejected++
			continue
		}
		ok := e.succeeded()
		out.Final.observe(ok)
		out.Attempts += e.Attempts
		if ok && e.Attempts > 1 {
			out.Recovered++
		}
		if e.LatencyMS >= 0 {
			latency = append(latency, e.LatencyMS)
		}
		if ok && e.Stream && e.FirstTokenMS != nil {
			ttft = append(ttft, *e.FirstTokenMS)
		}
		for _, a := range e.AttemptDetails {
			success := a.Status >= 200 && a.Status < 300 && a.ErrorKind == ""
			if a.Number == 1 && a.Status != 0 {
				out.First.observe(success)
			}
			platform := e.Provider
			if prefix, _, namespaced := strings.Cut(a.Model, "/"); namespaced {
				platform = prefix
			} else if a.Model != e.Model {
				platform = "codearts"
			}
			if q.Provider != "" && q.Provider != platform || q.Model != "" && a.Model != q.Model {
				continue
			}
			key := [2]string{platform, a.Model}
			src := sources[key]
			if src == nil {
				src = &SourceHealth{Provider: platform, Model: a.Model}
				sources[key] = src
			}
			if a.Status != 0 {
				src.Attempts.observe(success)
				if a.Number == 1 {
					src.First.observe(success)
				}
			}
		}
	}
	if len(records) >= MaxUsageRecords && q.From < oldest {
		out.Truncated = true
		out.ActualFrom = oldest
	}
	out.FirstToken = distribution(ttft)
	out.Latency = distribution(latency)
	for _, src := range sources {
		out.Sources = append(out.Sources, *src)
	}
	slices.SortFunc(out.Sources, func(a, b SourceHealth) int {
		if v := strings.Compare(a.Provider, b.Provider); v != 0 {
			return v
		}
		return strings.Compare(a.Model, b.Model)
	})
	return out
}

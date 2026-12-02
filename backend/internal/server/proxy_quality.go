package server

import (
	"codearts2api/internal/config"
	"codearts2api/internal/egress"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

type qualityItem struct {
	Target  string `json:"target"`
	Status  string `json:"status"`
	HTTP    int    `json:"http_status,omitempty"`
	Latency int64  `json:"latency_ms"`
	Message string `json:"message,omitempty"`
}
type proxyQuality struct {
	Score int           `json:"score"`
	Grade string        `json:"grade"`
	At    int64         `json:"checked_at"`
	Items []qualityItem `json:"items"`
}
type qualityTarget struct {
	name, url string
	ok        []int
}

var qualityTargets = []qualityTarget{
	{"OpenAI", "https://api.openai.com/v1/models", []int{401}},
	{"Anthropic", "https://api.anthropic.com/v1/messages", []int{400, 401, 404, 405}},
	{"Gemini", "https://generativelanguage.googleapis.com/$discovery/rest?version=v1beta", []int{200}},
	{"Grok", "https://api.x.ai/v1/models", []int{401}},
}

func checkQualityTarget(ctx context.Context, target qualityTarget) qualityItem {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	item := qualityItem{Target: target.name, Status: "fail"}
	req, err := http.NewRequestWithContext(ctx, "GET", target.url, nil)
	if err != nil {
		return item
	}
	req.Header.Set("Accept", "application/json,text/html,*/*")
	resp, err := egress.Do(probeClient, req)
	item.Latency = time.Since(start).Milliseconds()
	if err != nil {
		return item
	}
	defer resp.Body.Close()
	item.HTTP = resp.StatusCode
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return item
	}
	switch {
	case resp.Header.Get("cf-mitigated") == "challenge" || strings.Contains(strings.ToLower(string(raw)), "/cdn-cgi/challenge-platform/"):
		item.Status = "challenge"
	case slices.Contains(target.ok, item.HTTP):
		item.Status = "pass"
	case item.HTTP == 429:
		item.Status = "warn"
	}
	return item
}

var probeClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Server) checkProxyQuality(ctx context.Context, p config.EgressProxy) proxyTest {
	base := s.probeProxy(ctx, p)
	q := proxyQuality{Score: 100, At: base.At}
	base.Quality = &q
	item := qualityItem{Target: "IP", Latency: base.Latency, Status: "pass", Message: base.IP}
	if base.Error != "" {
		item.Status = "fail"
		item.Message = base.Error
	}
	q.Items = append(q.Items, item)
	if base.Error == "" {
		ctx = s.Egress.Bind(ctx, "probe", p.ID, &p)
		for _, target := range qualityTargets {
			if ctx.Err() != nil {
				break
			}
			q.Items = append(q.Items, checkQualityTarget(ctx, target))
		}
	}
	for _, v := range q.Items {
		switch v.Status {
		case "warn":
			q.Score -= 10
		case "fail":
			q.Score -= 22
		case "challenge":
			q.Score -= 30
		}
	}
	q.Score = max(0, q.Score)
	switch {
	case q.Score >= 90:
		q.Grade = "A"
	case q.Score >= 75:
		q.Grade = "B"
	case q.Score >= 60:
		q.Grade = "C"
	case q.Score >= 40:
		q.Grade = "D"
	default:
		q.Grade = "F"
	}
	return base
}

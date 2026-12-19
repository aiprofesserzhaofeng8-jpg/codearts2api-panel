package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/access"
	"codearts2api/internal/chatwire"
	"codearts2api/internal/config"
	"codearts2api/internal/provider"
	"codearts2api/internal/providerhttp"
	"codearts2api/internal/storage"
)

// The only destination is a second httptest server. Keep the gateway, channel
// setup, per-account transport pool, Chat wire codec and durable Store real.
type loadChannel struct {
	*localChannel
	upstream *httptest.Server
}

func (c *loadChannel) Stream(ctx context.Context, raw json.RawMessage, r provider.Request, emit func([]byte) error) error {
	var account struct {
		ID string `json:"channel_id"`
	}
	if json.Unmarshal(raw, &account) != nil || account.ID == "" || r.Model != "org/foo" {
		return fmt.Errorf("unexpected load-test route")
	}
	body, err := chatwire.EncodeQualified(r, "fixture")
	if err != nil {
		return err
	}
	h := http.Header{"X-Fixture-Source": {account.ID}}
	resp, err := providerhttp.Do(ctx, c.upstream.Client(), "fixture", http.MethodPost, c.upstream.URL+"/chat/completions", h, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return providerhttp.FailureResponse("fixture", resp)
	}
	return chatwire.Decode(ctx, resp.Body, "fixture", emit)
}

type loadMeter struct {
	active, peak, calls atomic.Int64
}

func (m *loadMeter) enter() func() {
	m.calls.Add(1)
	n := m.active.Add(1)
	for p := m.peak.Load(); n > p && !m.peak.CompareAndSwap(p, n); p = m.peak.Load() {
	}
	return func() { m.active.Add(-1) }
}

type loadReply struct {
	first, interval time.Duration
	parts           int
	text            string
}

type loadRig struct {
	s       *Server
	panel   *httptest.Server
	keys    []string
	all     loadMeter
	sources map[string]*loadMeter
	primary string
	hold    atomic.Bool
	limited atomic.Bool
	reply   loadReply
}

func (g *loadRig) serveModel(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get("X-Fixture-Source")
	meter := g.sources[id]
	var input chatRequest
	if meter == nil || json.NewDecoder(r.Body).Decode(&input) != nil || !input.Stream || input.Model != "org/foo" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	defer g.all.enter()()
	defer meter.enter()()
	if id == g.primary && g.limited.Load() {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for i := range g.reply.parts {
		wait := g.reply.interval
		if i == 0 {
			wait = g.reply.first
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(wait):
		}
		if _, err := fmt.Fprintf(w, "data: {\"id\":\"fixture\",\"model\":\"org/foo\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%q}}]}\n\n", g.reply.text); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		if g.hold.Load() {
			<-r.Context().Done()
			return
		}
	}
	_, _ = io.WriteString(w, `data: {"id":"fixture","model":"org/foo","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`+"\n\ndata: [DONE]\n\n")
}

func newLoadRig(t *testing.T, sources, slots, users int, reply loadReply) *loadRig {
	t.Helper()
	s, local := channelServer(t)
	g := &loadRig{s: s, reply: reply, sources: make(map[string]*loadMeter)}
	upstream := httptest.NewServer(http.HandlerFunc(g.serveModel))
	t.Cleanup(upstream.Close)
	s.Providers = provider.NewRegistry()
	if err := s.Providers.Register(&loadChannel{local, upstream}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.UpdateSettings(func(c *storage.Settings) {
		c.Pool.MaxInFlight = slots
		c.MaxRetries = 2
	}); err != nil {
		t.Fatal(err)
	}
	extra := make([]string, sources-1)
	for i := range extra {
		extra[i] = fmt.Sprintf("synthetic-%d", i)
	}
	members, _ := json.Marshal(extra)
	body := fmt.Sprintf(`%s,"additional_keys":%s,"revision":%d,"new_group":"load","mappings":[{"model":"org/foo","public":"load-chat"}]}`,
		strings.TrimSuffix(createChannel, "}"), members, s.Store.UnifiedSnapshot().Revision)
	w := userHTTP(s, adminTestCookie(s, "admin-fixture"), "POST", channelsPath, body)
	var result struct {
		IDs []string `json:"account_ids"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.IDs) != sources {
		t.Fatal("load channel setup", w.Code)
	}
	g.primary = result.IDs[0]
	for _, id := range result.IDs {
		g.sources[id] = &loadMeter{}
	}
	groups := s.Store.CanonicalGroups()
	group := groups[len(groups)-1]
	for i := range users {
		u := createTestUser(t, s, fmt.Sprintf("client-%d", i), group.ID)
		k, err := s.Store.AddUserKeyAndSave(u.ID, "synthetic")
		if err != nil {
			t.Fatal(err)
		}
		g.keys = append(g.keys, k.Key)
	}
	g.panel = httptest.NewServer(s.Handler())
	t.Cleanup(g.panel.Close)
	client := g.panel.Client()
	client.Timeout = 2 * time.Minute
	client.Transport.(*http.Transport).MaxIdleConnsPerHost = sources * slots
	return g
}

type loadSample struct {
	status               int
	first, done, elapsed time.Duration
	err                  error
}

func (g *loadRig) post(ctx context.Context, key string, stream bool) (*http.Response, error) {
	body := fmt.Sprintf(`{"model":"load-chat","stream":%t,"messages":[{"role":"user","content":"test"}]}`, stream)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.panel.URL+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	return g.panel.Client().Do(req)
}

func (g *loadRig) request(ctx context.Context, key string, stream bool, pause time.Duration) (sample loadSample) {
	start := time.Now()
	defer func() { sample.elapsed = time.Since(start) }()
	resp, err := g.post(ctx, key, stream)
	if err != nil {
		sample.err = err
		return
	}
	defer func() { _ = resp.Body.Close() }()
	sample.status = resp.StatusCode
	if resp.StatusCode != 200 {
		_, sample.err = io.Copy(io.Discard, resp.Body)
		return
	}
	if !stream {
		raw, err := io.ReadAll(resp.Body)
		if err != nil || !acceptanceCompletionOK(raw, strings.Repeat(g.reply.text, g.reply.parts)) {
			sample.err = fmt.Errorf("invalid aggregate: %v", err)
		}
		return
	}
	// First nonempty content, not HTTP headers, role frames or keepalives.
	scan := bufio.NewScanner(resp.Body)
	parts, stops, done := 0, 0, 0
	for scan.Scan() {
		payload, ok := strings.CutPrefix(scan.Text(), "data: ")
		if !ok {
			continue
		}
		if payload == "[DONE]" {
			sample.done = time.Since(start)
			done++
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta  struct{ Content string }
				Finish string `json:"finish_reason"`
			}
			Error json.RawMessage
		}
		if done != 0 || json.Unmarshal([]byte(payload), &chunk) != nil || chunk.Error != nil || len(chunk.Choices) != 1 {
			sample.err = fmt.Errorf("invalid SSE frame")
			return
		}
		ch := chunk.Choices[0]
		if ch.Delta.Content != "" {
			if ch.Delta.Content != g.reply.text || stops != 0 {
				sample.err = fmt.Errorf("unexpected SSE content")
				return
			}
			if parts == 0 {
				sample.first = time.Since(start)
			}
			parts++
			if pause > 0 {
				time.Sleep(pause)
			}
		}
		if ch.Finish == "stop" {
			stops++
		}
	}
	if scan.Err() != nil || parts != g.reply.parts || stops != 1 || done != 1 {
		sample.err = fmt.Errorf("incomplete SSE: parts=%d stops=%d done=%d read=%v", parts, stops, done, scan.Err())
	}
	return
}

// Collect the whole wave, including failures, before checking results. No
// caller retries or queue that could hide a failed request or lower fan-out.
func loadWave(n int, run func(int) loadSample) []loadSample {
	samples := make([]loadSample, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	var ready sync.WaitGroup
	ready.Add(n)
	for i := range samples {
		wg.Go(func() { ready.Done(); <-start; samples[i] = run(i) })
	}
	ready.Wait()
	close(start)
	wg.Wait()
	return samples
}

func checkLoad(t *testing.T, samples []loadSample, want int) {
	t.Helper()
	codes := map[int]int{}
	var firstErr error
	for _, x := range samples {
		codes[x.status]++
		if x.err != nil && firstErr == nil {
			firstErr = x.err
		}
	}
	if firstErr != nil || len(samples) == 0 || codes[want] != len(samples) {
		t.Fatalf("wanted HTTP %d; statuses=%v first error=%v", want, codes, firstErr)
	}
}

func loadPercentile(values []time.Duration, percent int) float64 {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return float64(values[(len(values)*percent+99)/100-1]) / float64(time.Millisecond)
}

func (g *loadRig) checkIdle(t *testing.T) {
	t.Helper()
	if g.all.active.Load() != 0 {
		t.Fatal("upstream still active")
	}
	for _, a := range g.s.Store.PoolSnapshot() {
		if a.InFlight != 0 {
			t.Fatal("account slot not released")
		}
	}
	for _, u := range g.s.Store.Users() {
		if u.InFlight != 0 {
			t.Fatal("user slot not released")
		}
	}
}

func (g *loadRig) checkTotals(t *testing.T, n int64) {
	t.Helper()
	g.checkIdle(t)
	stats := g.s.Store.Stats()
	if stats.TotalRequests != n || stats.UsageRequests != n || stats.InputTokens != 5*n || stats.OutputTokens != 2*n || stats.FailedRequests != 0 {
		t.Fatalf("expected %d settled completions, got %+v", n, stats)
	}
	var charged int64
	for _, u := range g.s.Store.Users() {
		charged += u.BudgetUsage.Requests
	}
	if charged != n {
		t.Fatalf("user requests %d, want %d", charged, n)
	}
}

// Hold actual SSE connections past the first event. User and provider capacity
// are independent: neither rejection should start a provider attempt.
func TestChannelLoadSaturationAndDisconnect(t *testing.T) {
	g := newLoadRig(t, 2, 2, 3, loadReply{parts: 2, text: "piece"})
	u := g.s.Store.Users()[0]
	limit := 2
	if _, err := g.s.Store.SaveUser(access.UserUpdate{ID: u.ID, Username: u.Username, GroupID: u.GroupID, MaxConcurrency: &limit}, ""); err != nil {
		t.Fatal(err)
	}
	second, err := g.s.Store.AddUserKeyAndSave(u.ID, "other")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	g.hold.Store(true)
	hold := func(key string) {
		t.Helper()
		resp, err := g.post(ctx, key, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		scan := bufio.NewScanner(resp.Body)
		if resp.StatusCode != 200 || !scan.Scan() || !strings.Contains(scan.Text(), `"content":"piece"`) {
			t.Fatalf("expected first content before disconnect: HTTP %d", resp.StatusCode)
		}
	}
	hold(g.keys[0])
	hold(second.Key)
	checkLoad(t, loadWave(24, func(i int) loadSample {
		return g.request(ctx, g.keys[0], i%2 == 0, 0)
	}), 429)
	hold(g.keys[1])
	hold(g.keys[1])
	checkLoad(t, loadWave(24, func(i int) loadSample {
		return g.request(ctx, g.keys[2], i%2 == 0, 0)
	}), 503)
	if g.all.calls.Load() != 4 || g.all.active.Load() != 4 {
		t.Fatal("rejected requests reached model or displaced a stream")
	}
	start := time.Now()
	cancel()
	// Wait for both ends: client cancellation can precede upstream cancellation
	// and the gateway's durable request accounting.
	for {
		busy := g.all.active.Load() != 0
		for _, user := range g.s.Store.Users() {
			busy = busy || user.InFlight != 0
		}
		if !busy {
			break
		}
		if time.Since(start) > 5*time.Second {
			t.Fatal("disconnect did not drain")
		}
		time.Sleep(time.Millisecond)
	}
	g.checkIdle(t)
	t.Logf("24 user rejections, 24 capacity rejections, 4 disconnects; drained in %v", time.Since(start))
	g.hold.Store(false)
	checkLoad(t, loadWave(4, func(i int) loadSample {
		return g.request(t.Context(), g.keys[i/2], i%2 == 0, 0)
	}), 200)
	g.checkIdle(t)
	if g.all.calls.Load() != 8 || g.s.Store.Stats().UsageRequests != 4 {
		t.Fatal("unexpected attempt or usage after recovery")
	}
	if g.s.Store.Users()[2].BudgetUsage.Requests != 0 {
		t.Fatal("capacity rejects charged to user")
	}
}

func TestChannelLoadConcurrentFailover(t *testing.T) {
	g := newLoadRig(t, 3, 32, 6, loadReply{first: 20 * time.Millisecond, parts: 2, text: "piece"})
	if err := g.s.Store.SetChannelRouting(g.primary, config.RoutePreference{Weight: 1}, config.RoutePreference{Priority: 10, Weight: 1}); err != nil {
		t.Fatal(err)
	}
	// All first attempts on the preferred channel get a real HTTP 429.
	// Once the first error is known, subsequent requests must skip that channel.
	g.limited.Store(true)
	send := func(i int) loadSample {
		return g.request(t.Context(), g.keys[i%6], i%2 == 0, 0)
	}
	checkLoad(t, loadWave(24, send), 200)
	limited := g.sources[g.primary].calls.Load()
	if limited < 1 || limited > 24 {
		t.Fatalf("unexpected primary attempts %d", limited)
	}
	g.limited.Store(false)
	checkLoad(t, loadWave(24, send), 200)
	if g.sources[g.primary].calls.Load() != limited {
		t.Fatal("ignored primary cooldown")
	}
	g.checkRoutes(t, 48+limited, 32)
	g.checkTotals(t, 48)
	for _, u := range g.s.Store.Users() {
		if u.BudgetUsage.Requests != 8 {
			t.Fatalf("wrong per-user count %d", u.BudgetUsage.Requests)
		}
	}
	t.Logf("primary 429=%d, completed=48, second wave primary=0", limited)

	// A second group has no right to use either healthy backup.
	model := g.s.Store.UnifiedSnapshot().Models[0]
	group, err := g.s.Store.SaveUnifiedGroup(storage.AccountGroup{
		Name: "primary-only", AccountIDs: []string{g.primary},
		UnifiedModels: []access.UnifiedGrant{{ModelID: model.ID, Visible: true, Callable: true, SourceMode: "selected",
			SourceIDs: []string{provider.ModelID(provider.Custom, g.primary, "org/foo")}}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	key, err := g.s.Store.AddKeyInGroupAndSave("primary-only", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkLoad(t, loadWave(12, func(i int) loadSample {
		return g.request(t.Context(), key.Key, i%2 == 0, 0)
	}), 429)
	if g.all.calls.Load() != 48+limited {
		t.Fatal("restricted group reached an upstream")
	}
	g.checkIdle(t)
}

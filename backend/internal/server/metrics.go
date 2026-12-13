package server

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"codearts2api/internal/provider"
	"codearts2api/internal/usage"
)

const metricsWindow = 1000

// handleMetrics 以 Prometheus 文本格式暴露运行指标。
//
// 指标只在采集时由现有的统计、用量快照、账号池和模型清单即时计算，
// 不在请求转发路径新增计数器。
//
// 路由使用 withAdminAuth，与管理接口共用管理员会话。
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	stats := s.Store.Stats()
	accounts := s.Store.Accounts()

	ready, okCount, errCount, disabled := 0, 0, 0, 0
	for _, a := range accounts {
		switch {
		case !a.Enabled:
			disabled++
		case a.Status == "ok":
			okCount++
		default:
			errCount++
		}
	}
	for _, state := range s.Store.PoolSnapshot() {
		if state.State == "ready" {
			ready++
		}
	}

	uptime := int64(0)
	if stats.StartedAt > 0 {
		uptime = int64(time.Since(time.Unix(stats.StartedAt, 0)).Seconds())
		if uptime < 0 {
			uptime = 0
		}
	}

	var b strings.Builder
	writeMetric(&b, "codearts2api_summary_requests_total", "counter", "摘要请求数", stats.SummaryRequests)
	writeMetric(&b, "codearts2api_summary_failures_total", "counter", "摘要失败数", stats.SummaryFailures)
	writeMetric(&b, "codearts2api_summary_retries_total", "counter", "摘要截断重试数", stats.SummaryRetries)
	writeMetric(&b, "codearts2api_truncated_requests_total", "counter", "最终输出截断数", stats.TruncatedRequests)
	writeMetric(&b, "codearts2api_requests_total", "counter", "累计请求数", stats.TotalRequests)
	writeMetric(&b, "codearts2api_requests_failed_total", "counter", "累计失败请求数", stats.FailedRequests)
	writeMetric(&b, "codearts2api_output_chars_total", "counter", "累计输出字符数", stats.TotalCharsOut)
	writeMetric(&b, "codearts2api_accounts_ready", "gauge", "账号级可调度数（启用、未暂停/冷却且有空闲并发；不含模型与分组限制）", int64(ready))
	writeMetric(&b, "codearts2api_models", "gauge", "当前可用模型数", int64(len(s.Reg.List(nil))))
	writeMetric(&b, "codearts2api_uptime_seconds", "gauge", "进程运行时长（秒）", uptime)

	b.WriteString("# HELP codearts2api_accounts 账号数（按状态）\n")
	b.WriteString("# TYPE codearts2api_accounts gauge\n")
	for _, kv := range []struct {
		status string
		n      int
	}{
		{"ok", okCount},
		{"error", errCount},
		{"disabled", disabled},
	} {
		fmt.Fprintf(&b, "codearts2api_accounts{status=%q} %d\n", metricLabel(kv.status), kv.n)
	}

	writeRecentMetrics(&b, s.Store.RecentUsage(metricsWindow))

	h := w.Header()
	h.Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(b.String()))
}

// Only fixed adapter and search provider IDs may become time series labels.
func metricProvider(name string) string {
	switch name {
	case provider.CodeArts, provider.WorkBuddy, provider.Trae, provider.Qoder, provider.Kiro,
		provider.ChatGPT, provider.Claude, provider.TeleAgent, provider.MobileClaw, provider.DeepSeek,
		provider.Zhipu, provider.Kimi, provider.MiniMax, provider.Gemini, provider.Antigravity,
		provider.Grok, provider.OpenCode, provider.CommandCode, provider.Cline, provider.TypeSafe,
		provider.Bedrock, provider.Vertex, provider.AWSQuick, provider.OfficeAce, provider.Raccoon,
		"brave", "tavily", "exa", "searxng":
		return name
	default:
		return "unknown"
	}
}

func writeRecentMetrics(b *strings.Builder, records []usage.LogEntry) {
	writeMetric(b, "codearts2api_recent_records", "gauge", "最近结算窗口的记录数（筛选前）", int64(len(records)))
	report := usage.RecentByProvider(records, metricProvider)
	names := slices.Sorted(maps.Keys(report))
	// Keep each metric family contiguous, with a deterministic provider order.
	gauge := func(suffix, help string, value func(*usage.RecentHealth) float64) {
		name := "codearts2api_recent_" + suffix
		fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s gauge\n", name, help, name)
		for _, platform := range names {
			if v := value(report[platform]); v >= 0 {
				fmt.Fprintf(b, "%s{provider=%q} %g\n", name, platform, v)
			}
		}
	}
	gauge("requests", "推理及摘要请求数", func(h *usage.RecentHealth) float64 {
		return float64(h.Requests.Known)
	})
	gauge("failed_requests", "最终失败的推理及摘要请求数", func(h *usage.RecentHealth) float64 {
		return float64(h.Requests.Known - h.Requests.Succeeded)
	})
	gauge("failure_ratio", "推理及摘要最终失败比例（0 到 1）", func(h *usage.RecentHealth) float64 {
		if h.Requests.Known == 0 {
			return -1
		}
		return float64(h.Requests.Known-h.Requests.Succeeded) / float64(h.Requests.Known)
	})
	gauge("first_token_samples", "成功流式请求的首字延迟样本数", func(h *usage.RecentHealth) float64 {
		return float64(h.FirstToken.Count)
	})
	gauge("first_token_p50_seconds", "成功流式请求首字延迟 P50（秒）", func(h *usage.RecentHealth) float64 {
		return metricSeconds(h.FirstToken.P50)
	})
	gauge("first_token_p95_seconds", "成功流式请求首字延迟 P95（秒）", func(h *usage.RecentHealth) float64 {
		return metricSeconds(h.FirstToken.P95)
	})
	gauge("account_name_changes", "推理和摘要请求相邻尝试间的账号展示名变化次数", func(h *usage.RecentHealth) float64 {
		return float64(h.AccountNameChanges)
	})
	gauge("search_requests", "搜索逻辑请求数", func(h *usage.RecentHealth) float64 {
		return float64(h.Searches.Known)
	})
	gauge("search_failures", "最终失败的搜索逻辑请求数", func(h *usage.RecentHealth) float64 {
		return float64(h.Searches.Known - h.Searches.Succeeded)
	})
}

func metricSeconds(ms *int64) float64 {
	if ms == nil {
		return -1
	}
	return float64(*ms) / 1000
}

// writeMetric 输出一个无标签的指标。
func writeMetric(b *strings.Builder, name, typ, help string, v int64) {
	fmt.Fprintf(b, "# HELP %s %s\n# TYPE %s %s\n%s %d\n", name, help, name, typ, name, v)
}

// metricLabel 按 Prometheus 文本格式转义标签值。
func metricLabel(s string) string {
	if !strings.ContainsAny(s, `\"`+"\n") {
		return s
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(s)
}

package server

import (
	"codearts2api/internal/config"
	"codearts2api/internal/gateway"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// Only streaming HTTP handlers attach this interval. Aggregated Responses and
// blocking Chat can use the same upstream transport without an idle watchdog.
type streamIdleKey struct{}
type idleTimeout time.Duration

func (e idleTimeout) Error() string {
	return fmt.Sprintf("上游 %g 秒无数据，已终止本次回复", time.Duration(e).Seconds())
}
func (e idleTimeout) Unwrap() error        { return context.DeadlineExceeded }
func (e idleTimeout) GatewayTimeout() bool { return true }

type idleTransport struct {
	transport gateway.StreamTransport
	interval  time.Duration
}

func withStreamIdle(ctx context.Context, t gateway.StreamTransport) gateway.StreamTransport {
	interval, _ := ctx.Value(streamIdleKey{}).(time.Duration)
	if interval <= 0 {
		return t
	}
	return idleTransport{t, interval}
}
func (t idleTransport) Stream(ctx context.Context, model string, body []byte, emit func([]byte) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// One owner of the timer channel. Go's Reset drains stale expirations.
	timer := time.NewTimer(t.interval)
	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-timer.C:
			cancel(idleTimeout(t.interval))
		case <-done:
		}
	}()
	err := t.transport.Stream(ctx, model, body, func(b []byte) error {
		timer.Reset(t.interval)
		if err := context.Cause(ctx); err != nil {
			return err
		}
		return emit(b)
	})
	timer.Stop()
	close(done)
	<-exited
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return err
}

// Only Flush after a successful frame write arms the heartbeat. Timer callbacks
// and client writes share the mutex. Close waits for a write already in flight.
type heartbeatWriter struct {
	http.ResponseWriter
	flusher       http.Flusher
	interval      time.Duration
	mu            sync.Mutex
	timer         *time.Timer
	last          time.Time
	wrote, closed bool
}

func (w *heartbeatWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.ResponseWriter.Write(b)
	if n > 0 {
		w.wrote = true
		w.last = time.Now()
	}
	return n, err
}
func (w *heartbeatWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.flusher.Flush()
	if w.wrote && w.timer == nil && !w.closed {
		w.timer = time.AfterFunc(w.interval, w.beat)
	}
}
func (w *heartbeatWriter) beat() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	wait := w.interval - time.Since(w.last)
	if wait <= 0 {
		if _, err := io.WriteString(w.ResponseWriter, ": keepalive\n\n"); err != nil {
			return
		}
		w.flusher.Flush()
		w.last = time.Now()
		wait = w.interval
	}
	w.timer.Reset(wait)
}
func (w *heartbeatWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
	}
}

func streamingResponse(w http.ResponseWriter, r *http.Request, settings config.Settings) (http.ResponseWriter, *http.Request, func()) {
	r = r.WithContext(context.WithValue(r.Context(), streamIdleKey{}, time.Duration(settings.StreamIdleTimeout)*time.Second))
	f, ok := w.(http.Flusher)
	if !ok || settings.StreamKeepalive == 0 {
		return w, r, func() {}
	}
	writer := &heartbeatWriter{ResponseWriter: w, flusher: f, interval: time.Duration(settings.StreamKeepalive) * time.Second}
	return writer, r, writer.close
}

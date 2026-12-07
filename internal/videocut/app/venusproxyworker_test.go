package app_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/ffmpegworker"
	"github.com/zhongwater123/A-NAS/internal/videocut/app"
)

// failingWorker is an FFmpeg Worker whose proxy operation answers err.
type failingWorker struct{ err error }

func (w *failingWorker) Proxy(context.Context, *os.File) (*ffmpegworker.ProxyStream, error) {
	return nil, w.err
}

// The FFmpeg Worker's answers, as the queue takes them (#928 接线): an
// original it cannot read, or a proxy over its bound, fails at once; a
// worker not reached, busy or from before the proxy operation is waited
// for a minute, uncounted, however often; a worker lost part way or
// failing counts a try.
func TestTheQueueTakesTheWorkersAnswers(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		state  string
		reason string
		tries  int
	}{
		{"unreadable", fmt.Errorf("%w: no video stream", ffmpegworker.ErrUnreadable), "failed", "unreadable", 0},
		{"too large", fmt.Errorf("%w: over the bound", ffmpegworker.ErrTooLarge), "failed", "unreadable", 0},
		{"not reached", fmt.Errorf("%w: connection refused", ffmpegworker.ErrUnavailable), "pending", "", 0},
		{"busy", ffmpegworker.ErrBusy, "pending", "", 0},
		{"older worker", fmt.Errorf(`%w: unknown operation "proxy"`, ffmpegworker.ErrInvalid), "pending", "", 0},
		{"lost part way", fmt.Errorf("%w: EOF", ffmpegworker.ErrInterrupted), "pending", "", 1},
		{"failed", fmt.Errorf("%w: killed", ffmpegworker.ErrFailed), "pending", "", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _, id := newProxyEnv(t)
			e.store.SetProxyMaker(app.WorkerProxyMaker(&failingWorker{c.err}))
			if !e.proxyOnce() {
				t.Fatal("nothing was due")
			}
			if state, reason, tries := e.proxyRow(id); state != c.state || reason != c.reason || tries != c.tries {
				t.Fatalf("got %s %q %d", state, reason, tries)
			}
			noIncoming(t, e, id)
			if c.state != "pending" {
				return
			}
			if e.proxyOnce() {
				t.Fatal("asked again at once")
			}
			if c.tries == 0 {
				// Waiting for the worker never fails the proxy.
				for range 5 {
					e.clock.advance(time.Minute)
					if !e.proxyOnce() {
						t.Fatal("not asked again after a minute")
					}
				}
				if state, _, tries := e.proxyRow(id); state != "pending" || tries != 0 {
					t.Fatalf("after waiting: %s %d", state, tries)
				}
			}
		})
	}
}

// A worker's error answers no stream at all, not a nil one in the
// interface; the stream's own end and ctx's error pass as they are.
func TestTheWorkersProxyErrorsKeepTheirShape(t *testing.T) {
	_, stream, err := app.WorkerProxyMaker(&failingWorker{ffmpegworker.ErrBusy}).Proxy(t.Context(), nil)
	if err == nil || stream != nil {
		t.Fatalf("stream %#v, %v", stream, err)
	}
	if got := app.WorkerProxyError(io.EOF); !errors.Is(got, io.EOF) || errors.Unwrap(got) != nil {
		t.Fatalf("io.EOF became %v", got)
	}
	if got := app.WorkerProxyError(context.Canceled); !errors.Is(got, context.Canceled) || errors.Unwrap(got) != nil {
		t.Fatalf("context.Canceled became %v", got)
	}
	if got := app.WorkerProxyError(fmt.Errorf("%w: mid-stream", ffmpegworker.ErrTooLarge)); !errors.Is(got, app.ErrProxyUnreadable) {
		t.Fatalf("too large mid-stream: %v", got)
	}
}

// With FFmpeg installed, the in-process worker makes a ten-second video's
// proxy through the queue: ready, kept in its place, and served.
func TestRealFFmpegMakesAProxy(t *testing.T) {
	tools, ok := ffmpegworker.LocalTools()
	if !ok {
		t.Skip("FFmpeg is not installed")
	}
	e, _, id := newProxyEnv(t)
	video := realVideo(t, tools, t.TempDir(), "a.mp4", "1280x720")
	e.lib.mu.Lock()
	e.lib.paths = map[string]string{proxyVideo: video}
	e.lib.mu.Unlock()
	e.store.SetProxyMaker(app.WorkerProxyMaker(ffmpegworker.Local{Tools: tools}))
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, reason, tries := e.proxyRow(id); state != "ready" {
		t.Fatalf("got %s %q %d", state, reason, tries)
	}
	noIncoming(t, e, id)
	served, err := e.store.VenusProxy(t.Context(), alice, id, proxyVideo, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = served.Close() }()
	info, err := os.Stat(e.store.ProxyPath(id, proxyVideo))
	if err != nil || info.Size() < 10_000 {
		t.Fatalf("kept: %v %v", info, err)
	}
	t.Logf("a ten-second 720p proxy: %d bytes", info.Size())
}

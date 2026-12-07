package app_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/videocut/app"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// proxyMaker stands in for the FFmpeg Worker's proxy operation (#933): it
// sends data, the fragmented proxy FFmpeg made in testdata unless set, in
// pieces after the original's length, and says it sent sent bytes (all it
// sent when -1). err ends it after cut bytes (all when -1).
type proxyMaker struct {
	seconds float64
	data    []byte
	sent    int64
	cut     int
	err     error
	during  func()
	made    []string
	// wait, when set, has it say so on wait and wait for ctx to end once
	// it sent the first bytes.
	wait chan struct{}
}

func newProxyMaker(t *testing.T) *proxyMaker {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "proxy.frag.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	return &proxyMaker{seconds: 2, data: data, sent: -1, cut: -1}
}

func (m *proxyMaker) Proxy(ctx context.Context, source *os.File, started func(float64) error, each func([]byte) error) (int64, error) {
	m.made = append(m.made, source.Name())
	if m.err != nil && m.cut < 0 && errors.Is(m.err, app.ErrProxyUnreadable) {
		return 0, m.err
	}
	if err := started(m.seconds); err != nil {
		return 0, err
	}
	data := m.data
	if m.cut >= 0 {
		data = data[:m.cut]
	}
	var sent int64
	for chunk := range slices.Chunk(data, 4096) {
		if err := each(chunk); err != nil {
			return sent, err
		}
		sent += int64(len(chunk))
		if m.wait != nil {
			m.wait <- struct{}{}
			<-ctx.Done()
			return sent, ctx.Err()
		}
	}
	if m.during != nil {
		m.during()
	}
	if m.err != nil {
		return sent, m.err
	}
	if m.sent >= 0 {
		return m.sent, nil
	}
	return sent, nil
}

// newProxyEnv is uploadEnv whose store makes proxies with a stand-in, and a
// project given its video a.mov.
func newProxyEnv(t *testing.T) (*uploadEnv, *proxyMaker, string) {
	t.Helper()
	e := newUploadEnv(t)
	maker := newProxyMaker(t)
	e.store.SetProxyMaker(maker)
	project := e.uploadingAs("k1", "a.mov", "b.mov")
	if _, err := e.give(project, 0); err != nil {
		t.Fatal(err)
	}
	return e, maker, project.ID
}

const proxyVideo = "asset:k1:a.mov"

func (e *uploadEnv) proxyOnce() bool {
	e.t.Helper()
	found, err := e.store.ProxyOnce(e.t.Context())
	if err != nil {
		e.t.Fatal(err)
	}
	return found
}

func (e *uploadEnv) proxyRow(id string) (string, string, int) {
	e.t.Helper()
	state, reason, tries, err := e.store.ProxyRow(e.t.Context(), id, proxyVideo)
	if err != nil {
		e.t.Fatal(err)
	}
	return state, reason, tries
}

// noIncoming checks that making proxies left nothing in .incoming.
func noIncoming(t *testing.T, e *uploadEnv, id string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(e.store.ProxiesDir(id), ".incoming"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("left in .incoming: %v", entries)
	}
}

// A video given is made into its proxy from the worker's fragments: kept
// as a plain MP4 in its place, ready, listed so and served; nothing is left
// while it was made, and nothing more is due.
func TestAVideoGivenIsMadeIntoItsProxy(t *testing.T) {
	e, maker, id := newProxyEnv(t)
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, reason, _ := e.proxyRow(id); state != "ready" || reason != "" {
		t.Fatalf("%s %s", state, reason)
	}
	if len(maker.made) != 1 {
		t.Fatalf("made %v", maker.made)
	}
	made, err := os.ReadFile(e.store.ProxyPath(id, proxyVideo))
	if err != nil {
		t.Fatal(err)
	}
	if moov, mdat := bytes.Index(made, []byte("moov")), bytes.Index(made, []byte("mdat")); moov < 0 || mdat < moov || bytes.Contains(made, []byte("moof")) {
		t.Fatalf("moov at %d, mdat at %d", moov, mdat)
	}
	noIncoming(t, e, id)
	if listed, ok := assetOf(t, e, id, proxyVideo); !ok || listed.Proxy != "ready" {
		t.Fatalf("listed %+v", listed)
	}
	file, err := e.store.VenusProxy(t.Context(), alice, id, proxyVideo, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if e.proxyOnce() {
		t.Fatal("made again")
	}
}

// The worker failing is tried again 1, then 2 minutes later, and fails the
// proxy as worker_failed the third time; a stream cut short, or one the
// worker says was longer than what came, is such a failure and never ready.
func TestAProxyTheWorkerFailsIsTriedTwiceMore(t *testing.T) {
	e, maker, id := newProxyEnv(t)
	maker.cut, maker.err = 1000, errors.New("the worker stopped")
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, _, tries := e.proxyRow(id); state != "pending" || tries != 1 {
		t.Fatalf("first: %s %d", state, tries)
	}
	noIncoming(t, e, id)
	if e.proxyOnce() {
		t.Fatal("tried again at once")
	}
	e.clock.advance(time.Minute)
	maker.cut, maker.err, maker.sent = -1, nil, int64(len(maker.data)+1)
	if !e.proxyOnce() {
		t.Fatal("not tried again after a minute")
	}
	if state, _, tries := e.proxyRow(id); state != "pending" || tries != 2 {
		t.Fatalf("second: %s %d", state, tries)
	}
	if _, err := os.Stat(e.store.ProxyPath(id, proxyVideo)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a short proxy was kept: %v", err)
	}
	e.clock.advance(time.Minute)
	if e.proxyOnce() {
		t.Fatal("tried again before two minutes")
	}
	e.clock.advance(time.Minute)
	maker.sent, maker.err = -1, errors.New("the worker failed again")
	if !e.proxyOnce() {
		t.Fatal("not tried the third time")
	}
	if state, reason, _ := e.proxyRow(id); state != "failed" || reason != "worker_failed" {
		t.Fatalf("third: %s %s", state, reason)
	}
	if _, err := e.store.VenusProxy(t.Context(), alice, id, proxyVideo, false); !errors.Is(err, domain.ErrProxyFailed) {
		t.Fatalf("served: %v", err)
	}
	noIncoming(t, e, id)
}

// An original the worker cannot read, a proxy past its bound and one that
// cannot be rewritten fail as unreadable at once.
func TestAnUnreadableProxyFailsAtOnce(t *testing.T) {
	for name, change := range map[string]func(*proxyMaker){
		"unreadable":     func(m *proxyMaker) { m.err = app.ErrProxyUnreadable },
		"no length":      func(m *proxyMaker) { m.seconds = 0 },
		"past its bound": func(m *proxyMaker) { m.seconds, m.data = 0.01, make([]byte, 3<<20) },
		"no MP4":         func(m *proxyMaker) { m.data = []byte("not an MP4 at all") },
		"nothing":        func(m *proxyMaker) { m.data = nil },
	} {
		t.Run(name, func(t *testing.T) {
			e, maker, id := newProxyEnv(t)
			change(maker)
			if !e.proxyOnce() {
				t.Fatal("nothing was due")
			}
			if state, reason, _ := e.proxyRow(id); state != "failed" || reason != "unreadable" {
				t.Fatalf("%s %s", state, reason)
			}
			noIncoming(t, e, id)
		})
	}
}

// An original in the trash waits 10 minutes, a try not counted, and is made
// once it is back; one gone from the library fails as source_gone.
func TestAProxyWaitsForItsVideoInTheTrashAndFailsForOneGone(t *testing.T) {
	e, _, id := newProxyEnv(t)
	e.lib.trash(proxyVideo)
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, _, tries := e.proxyRow(id); state != "pending" || tries != 0 {
		t.Fatalf("trashed: %s %d", state, tries)
	}
	e.clock.advance(9 * time.Minute)
	if e.proxyOnce() {
		t.Fatal("looked again too soon")
	}
	e.clock.advance(time.Minute)
	e.lib.set(func() {
		v := e.lib.videos[proxyVideo]
		v.trashed = false
		e.lib.videos[proxyVideo] = v
	})
	if !e.proxyOnce() {
		t.Fatal("not looked again")
	}
	if state, _, _ := e.proxyRow(id); state != "ready" {
		t.Fatalf("restored: %s", state)
	}

	e, _, id = newProxyEnv(t)
	e.lib.set(func() { delete(e.lib.videos, proxyVideo) })
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, reason, _ := e.proxyRow(id); state != "failed" || reason != "source_gone" {
		t.Fatalf("gone: %s %s", state, reason)
	}
}

// A project deleted while its proxy is made keeps no file of it.
func TestAProxyOfAProjectDeletedMeanwhileIsNotKept(t *testing.T) {
	e, maker, id := newProxyEnv(t)
	maker.during = func() {
		if err := e.store.DeleteVenusProject(t.Context(), alice, id); err != nil {
			t.Error(err)
		}
	}
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if _, err := os.Stat(e.store.ProxyPath(id, proxyVideo)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("kept: %v", err)
	}
}

// The service starting removes what proxies being made left; they are
// made again from the start.
func TestStartingRemovesWhatProxiesBeingMadeLeft(t *testing.T) {
	e, _, id := newProxyEnv(t)
	left := filepath.Join(e.store.ProxiesDir(id), ".incoming", proxyVideo+".frag.mp4")
	if err := os.MkdirAll(filepath.Dir(left), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.store.RestartProxies(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("left: %v", err)
	}
	if !e.proxyOnce() {
		t.Fatal("nothing was due")
	}
	if state, _, _ := e.proxyRow(id); state != "ready" {
		t.Fatalf("%s", state)
	}
}

// Proxies are made in the order their videos were given.
func TestProxiesAreMadeInTheOrderTheirVideosWereGiven(t *testing.T) {
	e, _, id := newProxyEnv(t)
	e.clock.advance(time.Second)
	if _, err := e.give(e.project(alice, id), 1); err != nil {
		t.Fatal(err)
	}
	state := func(video string) string {
		t.Helper()
		state, _, _, err := e.store.ProxyRow(t.Context(), id, video)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	if !e.proxyOnce() || state(proxyVideo) != "ready" || state("asset:k1:b.mov") != "pending" {
		t.Fatal("a.mov was not made first")
	}
	if !e.proxyOnce() || state("asset:k1:b.mov") != "ready" {
		t.Fatal("b.mov was not made next")
	}
}

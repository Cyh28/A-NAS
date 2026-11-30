package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/apiroute"
	"github.com/zhongwater123/A-NAS/internal/hoststate"
	"github.com/zhongwater123/A-NAS/internal/hoststate/fake"
	"github.com/zhongwater123/A-NAS/internal/serviceproxy"
	"github.com/zhongwater123/A-NAS/internal/webentry"
)

// The family service hears that the NAS needs an administrator from the
// Product Service only: when the host's health says so, never because a
// screen or a browser sent the header itself.
func TestDeviceRoutesTellWhenTheNASNeedsAnAdministrator(t *testing.T) {
	for _, test := range []struct {
		name   string
		reader hoststate.Observer
		want   string
	}{
		{"healthy", fake.NewHealthy(), ""},
		{"a disk warns", fake.NewWarning(), "1"},
		{"unreadable", fake.NewUnavailable(), ""},
	} {
		var heard string
		family := serviceproxy.Local(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			heard = r.Header.Get(serviceproxy.HostAttentionHeader)
		}))
		state := newStateHandler(test.reader, DataSourceSimulated, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
		route := apiroute.Route{Method: http.MethodGet, Pattern: "/api/v1/eink/next", Posture: apiroute.Device,
			Handler: func(w http.ResponseWriter, r *http.Request, _ accounts.Session) { family.ServeHTTP(w, r) }}
		guard := (&productHandler{attention: state.needsAdministrator}).guardDevice(route)
		request := httptest.NewRequest(http.MethodGet, "http://nas.local/api/v1/eink/next", nil)
		request.Header.Set("Authorization", "Bearer some-device-token")
		request.Header.Set(serviceproxy.HostAttentionHeader, "1")
		guard.ServeHTTP(httptest.NewRecorder(), request)
		if heard != test.want {
			t.Errorf("%s: the family service heard %q, want %q", test.name, heard, test.want)
		}
		// The bar says nothing of the NAS: its fetch never reads the health.
		route.Pattern = "/api/v1/eink/screen-bar.bin"
		guard = (&productHandler{attention: func(context.Context) bool { t.Error("the bar read the health"); return true }}).guardDevice(route)
		heard = "unset"
		bar := httptest.NewRequest(http.MethodGet, "http://nas.local/api/v1/eink/screen-bar.bin", nil)
		bar.Header.Set("Authorization", "Bearer some-device-token")
		guard.ServeHTTP(httptest.NewRecorder(), bar)
		if heard != "" {
			t.Errorf("%s: the bar's fetch carried %q", test.name, heard)
		}
	}
}

// One read of the host answers the screens' questions for a while.
func TestHealthIsReadAtMostOnceInAWhile(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	reads := 0
	ask := recently(30*time.Second, func() time.Time { return now }, func(context.Context) bool { reads++; return reads == 1 })
	first, second := ask(context.Background()), ask(context.Background())
	if !first || !second || reads != 1 {
		t.Fatalf("within the while: %d reads", reads)
	}
	now = now.Add(30 * time.Second)
	if ask(context.Background()) || reads != 2 {
		t.Fatalf("after the while: %d reads", reads)
	}
}

// A screen hangs in the home: a device route reached through the internet
// entry is refused before the token is looked at (ADR 0041).
func TestDeviceRoutesRefuseTheInternetEntry(t *testing.T) {
	served := false
	route := apiroute.Route{Method: http.MethodGet, Pattern: "/api/v1/eink/next", Posture: apiroute.Device,
		Handler: func(http.ResponseWriter, *http.Request, accounts.Session) { served = true }}
	guard := (&productHandler{}).guardDevice(route)
	for _, entry := range []struct {
		name    string
		handler http.Handler
		want    int
	}{
		{"internet", webentry.InternetHandler("nas.example.com", guard), http.StatusForbidden},
		{"home network", guard, http.StatusOK},
	} {
		served = false
		request := httptest.NewRequest(http.MethodGet, "http://nas.example.com/api/v1/eink/next", nil)
		request.Header.Set("Authorization", "Bearer some-device-token")
		recorder := httptest.NewRecorder()
		entry.handler.ServeHTTP(recorder, request)
		if recorder.Code != entry.want || served != (entry.want == http.StatusOK) {
			t.Errorf("%s: %d, served %v; want %d", entry.name, recorder.Code, served, entry.want)
		}
	}
}

func TestDeviceLimiter(t *testing.T) {
	now := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	limiter := &deviceLimiter{now: func() time.Time { return now }}
	for range deviceFailures - 1 {
		limiter.failed("lan 172.18.45.60")
	}
	if wait := limiter.held("lan 172.18.45.60"); wait != 0 {
		t.Fatalf("held after %d failures for %v", deviceFailures-1, wait)
	}
	limiter.failed("lan 172.18.45.60")
	if wait := limiter.held("lan 172.18.45.60"); wait != deviceWindow {
		t.Fatalf("held for %v, want %v", wait, deviceWindow)
	}
	if wait := limiter.held("lan 172.18.45.61"); wait != 0 {
		t.Fatalf("another client is held for %v", wait)
	}
	now = now.Add(deviceWindow - time.Second)
	if wait := limiter.held("lan 172.18.45.60"); wait != time.Second {
		t.Fatalf("held for %v near the window's end", wait)
	}
	now = now.Add(time.Second)
	if wait := limiter.held("lan 172.18.45.60"); wait != 0 {
		t.Fatalf("still held for %v once the window ended", wait)
	}
	// A token that works clears the count.
	for range deviceFailures - 1 {
		limiter.failed("lan 172.18.45.60")
	}
	limiter.passed("lan 172.18.45.60")
	limiter.failed("lan 172.18.45.60")
	if wait := limiter.held("lan 172.18.45.60"); wait != 0 {
		t.Fatalf("held for %v after a token worked", wait)
	}
}

package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/apiroute"
	"github.com/zhongwater123/A-NAS/internal/webentry"
)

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

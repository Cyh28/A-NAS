package systemupdateapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/httpjson"
	"github.com/zhongwater123/A-NAS/internal/systemupdate"
)

// The tests in this file each hold one check of the module that could be
// taken out on 2026-11-30 with every test still passing. They call the
// module's own handlers: through the Product Service the service in memory
// refuses a second request too, so either check alone kept that test green.

var owner = accounts.Session{User: accounts.User{ID: "user:owner", Username: "owner", Role: accounts.RoleAdmin}}

// ask sends body to the route as the Web desktop does, past the Product
// Service's session check.
func ask(t *testing.T, api *API, method, pattern, body string) *httptest.ResponseRecorder {
	t.Helper()
	for _, route := range api.Routes() {
		if route.Method != method || route.Pattern != pattern {
			continue
		}
		request := httptest.NewRequest(method, "http://127.0.0.1"+pattern, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		route.Handler(recorder, request, owner)
		return recorder
	}
	t.Fatalf("no route %s %s", method, pattern)
	return nil
}

func act(t *testing.T, api *API, action string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(actionRequest{Action: action})
	if err != nil {
		t.Fatal(err)
	}
	return ask(t, api, http.MethodPost, "/api/v1/system/update/actions", string(body))
}

func refusal(t *testing.T, recorder *httptest.ResponseRecorder) httpjson.ErrorDetail {
	t.Helper()
	var body httpjson.Error
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("%d %s: %v", recorder.Code, recorder.Body, err)
	}
	return body.Error
}

// ready is a device with version 2 downloaded and nothing running.
func ready() systemupdate.Status {
	return systemupdate.Status{
		Phase: systemupdate.PhaseReady, Current: "1", Candidate: "2", Settings: systemupdate.DefaultSettings(),
	}
}

// busyUpdater is the service a moment after its state was read: an operation
// started in between, and it refuses the request.
type busyUpdater struct{ decliningUpdater }

func (u *busyUpdater) RequestSystemUpdate(_ context.Context, request systemupdate.Request) (systemupdate.Status, error) {
	u.requests = append(u.requests, request)
	return systemupdate.Status{}, systemupdate.ErrBusy
}

func TestWithoutAnUpdaterEveryRouteSaysTheUpdateIsUnavailable(t *testing.T) {
	api := New(nil, nil, &recorder{}, slog.New(slog.DiscardHandler))
	for _, route := range api.Routes() {
		got := ask(t, api, route.Method, route.Pattern, `{"action":"check"}`)
		if problem := refusal(t, got); got.Code != http.StatusServiceUnavailable || problem.Code != "update_unavailable" {
			t.Errorf("%s %s without an updater = %d %s", route.Method, route.Pattern, got.Code, got.Body)
		}
	}
}

// The service's own requests, the timer's tick and the run after a boot, are
// not the page's to ask for. A body that cannot be read is refused with the
// same status and code, so the message is checked too.
func TestOnlyThePagesActionsArePassedOn(t *testing.T) {
	updater := &decliningUpdater{status: ready()}
	events := &recorder{}
	api := New(updater, nil, events, slog.New(slog.DiscardHandler))
	for _, action := range []string{systemupdate.RequestTick, systemupdate.RequestBoot, "remove", ""} {
		got := act(t, api, action)
		if problem := refusal(t, got); got.Code != http.StatusBadRequest || problem.Code != "invalid_request" ||
			!strings.Contains(problem.Message, "the action is check, download, install, revert or restart") {
			t.Errorf("the action %q = %d %s", action, got.Code, got.Body)
		}
	}
	if len(updater.requests) != 0 || len(events.events) != 0 {
		t.Fatalf("requests = %+v, events = %+v; want none passed on or recorded", updater.requests, events.events)
	}
}

// While the service runs, a request is refused as busy before it is passed
// on, also one the state has something for: here a check runs while version
// 2 is ready to install.
func TestARequestWhileTheServiceRunsIsBusyAndNotPassedOn(t *testing.T) {
	status := ready()
	status.Running = true
	updater := &decliningUpdater{status: status}
	events := &recorder{}
	api := New(updater, nil, events, slog.New(slog.DiscardHandler))
	for _, action := range []string{systemupdate.RequestCheck, systemupdate.RequestInstall} {
		got := act(t, api, action)
		if problem := refusal(t, got); got.Code != http.StatusConflict || problem.Code != "update_busy" {
			t.Errorf("%s while the service runs = %d %s", action, got.Code, got.Body)
		}
	}
	if len(updater.requests) != 0 || len(events.events) != 0 {
		t.Fatalf("requests = %+v, events = %+v; want none passed on or recorded", updater.requests, events.events)
	}
}

// An operation that started after the state was read makes the service
// refuse the request: that is busy as well, not an update that is
// unavailable, and nothing is written to the activity record.
func TestARequestTheServiceRefusesAsBusyIsBusy(t *testing.T) {
	updater := &busyUpdater{decliningUpdater{status: ready()}}
	events := &recorder{}
	api := New(updater, nil, events, slog.New(slog.DiscardHandler))
	got := act(t, api, systemupdate.RequestInstall)
	if problem := refusal(t, got); got.Code != http.StatusConflict || problem.Code != "update_busy" {
		t.Fatalf("an install the service refuses as busy = %d %s", got.Code, got.Body)
	}
	if len(updater.requests) != 1 || len(events.events) != 0 {
		t.Fatalf("requests = %+v, events = %+v; want the request passed on once and not recorded", updater.requests, events.events)
	}
}

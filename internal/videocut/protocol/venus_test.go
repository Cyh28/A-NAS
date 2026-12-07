package protocol

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/videocut/app"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// 跳过 the last file deletes the project and answers 204 with no body, which
// the page reads as "gone" (web/src/videocut/app/localImport.ts); a project
// answered instead would be cached as one.
func TestSkippingTheLastFileAnswers204(t *testing.T) {
	root := filepath.Join(t.TempDir(), "videocut")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := app.Open(context.Background(), root, app.Options{Grants: noGrants{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	api := New(store, testLogger())
	send := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, PathPrefix+path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(accounts.WithUser(request.Context(), accounts.User{ID: "user:alice", Username: "alice"}))
		recorder := httptest.NewRecorder()
		api.ServeHTTP(recorder, request)
		return recorder
	}
	file := `{"name":"%s","size":1000,"modifiedAt":"2026-11-20T08:00:00Z","read":true,"duration":8,"width":1920,"height":1080}`
	made := send(http.MethodPost, "/projects",
		`{"requestKey":"k","files":[`+strings.ReplaceAll(file, "%s", "a.mov")+","+strings.ReplaceAll(file, "%s", "b.mov")+`]}`)
	var project domain.VenusProject
	if made.Code != http.StatusCreated || json.Unmarshal(made.Body.Bytes(), &project) != nil || len(project.Files) != 2 {
		t.Fatalf("POST /projects = %d %s", made.Code, made.Body)
	}
	if one := send(http.MethodDelete, "/projects/"+project.ID+"/files/"+project.Files[0].ID, ""); one.Code != http.StatusOK {
		t.Fatalf("skipping one of two = %d %s", one.Code, one.Body)
	}
	last := send(http.MethodDelete, "/projects/"+project.ID+"/files/"+project.Files[1].ID, "")
	if last.Code != http.StatusNoContent || last.Body.Len() != 0 {
		t.Fatalf("skipping the last = %d %q", last.Code, last.Body)
	}
	if gone := send(http.MethodGet, "/projects/"+project.ID, ""); gone.Code != http.StatusNotFound {
		t.Fatalf("GET after skipping the last = %d", gone.Code)
	}
}

// A member past MaxVenusProjects is told so by its own code, which the
// page turns into "delete some first" (web/src/api/errorMessages.ts).
func TestTooManyProjectsHasItsOwnCode(t *testing.T) {
	recorder := httptest.NewRecorder()
	(&handler{logger: testLogger()}).fail(recorder, httptest.NewRequest(http.MethodPost, PathPrefix+"/projects", nil), domain.ErrTooManyProjects)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if recorder.Code != http.StatusUnprocessableEntity || json.Unmarshal(recorder.Body.Bytes(), &body) != nil || body.Error.Code != "too_many_projects" {
		t.Fatalf("ErrTooManyProjects = %d %s", recorder.Code, recorder.Body)
	}
}

// A member's batches of events past the burst are refused with 429
// rate_limited, each member counted apart, so a script cannot fill the data
// volume through the film page's events; the page sends them again later.
func TestEventBatchesComeAtAPace(t *testing.T) {
	root := filepath.Join(t.TempDir(), "videocut")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := app.Open(context.Background(), root, app.Options{Grants: noGrants{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	api := New(store, testLogger())
	send := func(member string) int {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, PathPrefix+"/projects/p/events", strings.NewReader(`{"requestKey":"k","events":[]}`))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(accounts.WithUser(request.Context(), accounts.User{ID: member, Username: member}))
		recorder := httptest.NewRecorder()
		api.ServeHTTP(recorder, request)
		return recorder.Code
	}
	for i := range eventBatchBurst {
		if code := send("user:alice"); code == http.StatusTooManyRequests {
			t.Fatalf("batch %d of the burst refused", i+1)
		}
	}
	if code := send("user:alice"); code != http.StatusTooManyRequests {
		t.Fatalf("a batch past the burst = %d, want 429", code)
	}
	if code := send("user:bob"); code == http.StatusTooManyRequests {
		t.Fatal("another member's batch was refused")
	}
}

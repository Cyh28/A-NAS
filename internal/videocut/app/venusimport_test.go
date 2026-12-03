package app_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/videocut/app"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
	"github.com/zhongwater123/A-NAS/internal/videocut/protocol"
)

// importEnv is a Venus store with the FFmpeg worker and allin1 standing in,
// and no compute Worker: Venus needs only allin1's structure.
type importEnv struct {
	*venusEnv
	root  string
	media *songMedia
	music *analyzer
}

func newImportEnv(t *testing.T) *importEnv {
	t.Helper()
	root := t.TempDir()
	e := &importEnv{root: root, media: &songMedia{}, music: &analyzer{}}
	if err := app.WriteDemoCatalog(filepath.Join(root, app.CatalogDir)); err != nil {
		t.Fatal(err)
	}
	c := &clock{at: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	store, err := app.Open(t.Context(), root, app.Options{Grants: newLibrary(), Media: e.media, Music: e.music, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	e.venusEnv = &venusEnv{t: t, store: store, clock: c}
	return e
}

func (e *importEnv) put(id, name string, song []byte) (domain.VenusProject, error) {
	return e.store.ImportVenusSong(e.t.Context(), "user:alice", id, name, bytes.NewReader(song))
}

func (e *importEnv) copies() int {
	entries, _ := os.ReadDir(filepath.Join(e.root, "songs"))
	n := 0
	for _, entry := range entries {
		if entry.Name() != ".incoming" {
			n++
		}
	}
	return n
}

// generateWhileReading asks to generate the project once the song starts
// streaming in, as another tab may.
type generateWhileReading struct {
	io.Reader
	ask func()
}

func (r *generateWhileReading) Read(p []byte) (int, error) {
	if r.ask != nil {
		r.ask()
		r.ask = nil
	}
	return r.Reader.Read(p)
}

// A song still streaming in when the project is asked to generate is
// refused, and its copy does not stay behind on the data volume.
func TestASongRefusedAfterItArrivedLeavesNoCopy(t *testing.T) {
	e := newImportEnv(t)
	project := e.create("user:alice", "k", localFile("a.mov", 2))
	body := &generateWhileReading{Reader: bytes.NewReader(songBytes(200, "late")), ask: func() {
		if _, err := e.store.GenerateVenus(t.Context(), "user:alice", project.ID, "g"); err != nil {
			t.Error(err)
		}
	}}
	if _, err := e.store.ImportVenusSong(t.Context(), "user:alice", project.ID, "迟到的歌.mp3", body); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("import = %v, want ErrProjectState", err)
	}
	if n := e.copies(); n != 0 {
		t.Fatalf("%d song copies stay behind", n)
	}
}

func TestAnImportedSongIsReadyOnceAllin1FoundItsVerseAndChorus(t *testing.T) {
	e := newImportEnv(t)
	project := e.create("user:alice", "k", localFile("a.mov", 2))
	imported, err := e.put(project.ID, "我的歌.mp3", songBytes(200, "mine"))
	if err != nil {
		t.Fatal(err)
	}
	song := imported.Settings.Song
	if song == nil || song.Source != "imported" || song.Title != "我的歌.mp3" || song.Status != "analysing" || *song.Duration != 200 ||
		imported.Settings.FilmDuration != nil {
		t.Fatalf("imported = %+v, length %v", song, imported.Settings.FilmDuration)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	// allin1 found a verse to 40 s and a chorus to 80 s; no compute Worker
	// is needed for Venus.
	project = e.project("user:alice", project.ID)
	if project.Settings.Song.Status != "ready" || project.Settings.FilmDuration == nil || *project.Settings.FilmDuration != 80 {
		t.Fatalf("analysed = %+v, length %v", project.Settings.Song, project.Settings.FilmDuration)
	}
	// 试听 plays its highlight as a song of the catalog's: the beat at its
	// first chorus.
	if highlight := project.Settings.Song.HighlightStart; highlight == nil || *highlight != 40 {
		t.Fatalf("highlight = %v, want 40", highlight)
	}
	audio, err := e.store.OpenVenusSong(t.Context(), "user:alice", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = audio.File.Close() }()
	if data, _ := io.ReadAll(audio.File); string(data) != "song 200 mine" || audio.ContentType != "audio/mpeg" {
		t.Fatalf("audio = %q %s", data, audio.ContentType)
	}
}

func TestASongAllin1CannotReadIsUnusableAndTheOneBeforeGoes(t *testing.T) {
	e := newImportEnv(t)
	project := e.create("user:alice", "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "first.mp3", songBytes(120, "first")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.put(project.ID, "second.wav", songBytes(120, "garbled")); err != nil {
		t.Fatal(err)
	}
	if n := e.copies(); n != 1 {
		t.Fatalf("copies = %d, want the first gone", n)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if song := e.project("user:alice", project.ID).Settings.Song; song.Status != "unusable" || song.Title != "second.wav" {
		t.Fatalf("song = %+v", song)
	}
	// Generating does not start with it: the member changes it first.
	if _, err := e.store.GenerateVenus(t.Context(), "user:alice", project.ID, "g"); !errors.Is(err, domain.ErrVenusSongUnusable) {
		t.Fatalf("generating with an unusable song: %v", err)
	}
}

func TestAnImportedSongGoesWhenNothingUsesItAnyMore(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "mine")); err != nil {
		t.Fatal(err)
	}
	// Back to a song of the catalog.
	slow := "demo-slow"
	if _, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, app.VenusSettingsChange{BuiltinSong: &slow}); err != nil {
		t.Fatal(err)
	}
	if n := e.copies(); n != 0 {
		t.Fatalf("copies = %d after choosing a song of the catalog, want none", n)
	}
	// Imported again, by this project and another: deleting one keeps it
	// for the other, deleting both lets it go.
	other := e.create(owner, "k2", localFile("b.mov", 3))
	for _, id := range []string{project.ID, other.ID} {
		if _, err := e.put(id, "mine.mp3", songBytes(120, "mine")); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.store.DeleteVenusProject(t.Context(), owner, project.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.copies(); n != 1 {
		t.Fatalf("copies = %d while another project uses it, want 1", n)
	}
	if err := e.store.DeleteVenusProject(t.Context(), owner, other.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.copies(); n != 0 {
		t.Fatalf("copies = %d after deleting both, want none", n)
	}
}

// Skipping the last file deletes the project, and its imported song goes
// with it as when the project is deleted.
func TestAnImportedSongGoesWithAProjectItsLastFileLeft(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "mine")); err != nil {
		t.Fatal(err)
	}
	if n := e.copies(); n != 1 {
		t.Fatalf("copies = %d after importing, want 1", n)
	}
	if _, dropped, err := e.store.RemoveVenusFile(t.Context(), owner, project.ID, project.Files[0].ID); err != nil || !dropped {
		t.Fatalf("RemoveVenusFile = %v, %v; want the project dropped", dropped, err)
	}
	if n := e.copies(); n != 0 {
		t.Fatalf("copies = %d after the project went, want none", n)
	}
}

func TestAnImportedSongIsRefusedWhenItCannotBeUsed(t *testing.T) {
	e := newImportEnv(t)
	project := e.create("user:alice", "k", localFile("a.mov", 2))
	for name, c := range map[string]struct {
		song []byte
		want error
	}{
		"too long":   {songBytes(9*60, "long"), domain.ErrSongLength},
		"too short":  {songBytes(20, "short"), domain.ErrSongLength},
		"not audio":  {[]byte("picture"), domain.ErrNotAudio},
		"empty file": {nil, domain.ErrNotAudio},
	} {
		if _, err := e.put(project.ID, name+".mp3", c.song); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := e.put(app.VenusSampleID, "s.mp3", songBytes(60, "s")); !errors.Is(err, domain.ErrSampleReadOnly) {
		t.Fatalf("the sample: %v", err)
	}
	if _, err := e.put(project.ID, "", songBytes(60, "s")); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("no name: %v", err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), "user:alice", project.ID, "g"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.put(project.ID, "late.mp3", songBytes(60, "late")); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("after generating: %v", err)
	}
	if n := e.copies(); n != 0 {
		t.Fatalf("copies = %d, want none kept", n)
	}
}

func TestAfterGeneratingOnlyAnUnusableSongChanges(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "garbled")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); err != nil {
		t.Fatal(err)
	}
	text := func(s string) *string { return &s }
	set := func(change app.VenusSettingsChange) error {
		_, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, change)
		return err
	}
	// Still analysing: nothing changes.
	if err := set(app.VenusSettingsChange{BuiltinSong: text("demo-slow")}); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("while analysing: %v", err)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Unusable while uploading: the snapshot's song alone, and the state stays.
	if err := set(app.VenusSettingsChange{BuiltinSong: text("demo-slow"), Style: text("people")}); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("the song with another setting: %v", err)
	}
	if _, err := e.put(project.ID, "again.mp3", songBytes(90, "again")); err != nil {
		t.Fatalf("importing another: %v", err)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := e.project(owner, project.ID)
	if got.State != domain.VenusUploading || got.Settings.Song.Title != "again.mp3" || got.Settings.Song.Status != "ready" {
		t.Fatalf("after importing another: %s %+v", got.State, got.Settings.Song)
	}
	// Usable again: the snapshot is fixed.
	if err := set(app.VenusSettingsChange{BuiltinSong: text("demo-slow")}); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("once usable: %v", err)
	}
}

func TestAnUnusableSongIsSwappedForOneOfTheCatalogWhileUploading(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "garbled")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	slow := "demo-slow"
	changed, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, app.VenusSettingsChange{BuiltinSong: &slow})
	if err != nil || changed.Settings.Song.ID != "demo-slow" || changed.Settings.FilmDuration == nil || changed.State != domain.VenusUploading {
		t.Fatalf("swapped = %v %+v", err, changed.Settings)
	}
	// Usable again, no other song comes in either.
	if _, err := e.put(project.ID, "x.mp3", songBytes(60, "garbled")); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("a usable song again: %v", err)
	}
}

func TestAnUnusableSongWaitsWhileTheUploadIsInterrupted(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "garbled")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.sweepAfter(app.VenusReportTimeout)
	if got := e.project(owner, project.ID); got.State != domain.VenusUploadInterrupted || got.Settings.Song.Status != "unusable" {
		t.Fatalf("interrupted = %s %+v", got.State, got.Settings.Song)
	}
	slow := "demo-slow"
	change := app.VenusSettingsChange{BuiltinSong: &slow}
	if _, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, change); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("a catalog song while interrupted: %v", err)
	}
	if _, err := e.put(project.ID, "x.mp3", songBytes(60, "x")); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("importing while interrupted: %v", err)
	}
	if _, err := e.store.ResumeVenus(t.Context(), owner, project.ID); err != nil {
		t.Fatal(err)
	}
	if changed, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, change); err != nil || changed.Settings.Song.ID != slow {
		t.Fatalf("uploading again = %v %+v", err, changed.Settings.Song)
	}
}

func TestGeneratingWithAnUnusableSongIsRefused(t *testing.T) {
	e := newImportEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if _, err := e.put(project.ID, "mine.mp3", songBytes(120, "garbled")); err != nil {
		t.Fatal(err)
	}
	if err := e.store.AnalyzeWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); !errors.Is(err, domain.ErrVenusSongUnusable) {
		t.Fatalf("generating = %v", err)
	}
	// The page is told song_unusable (422), as the contract says.
	request := httptest.NewRequest(http.MethodPost, protocol.PathPrefix+"/projects/"+project.ID+"/generate",
		strings.NewReader(`{"requestKey":"h"}`))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(accounts.WithUser(request.Context(), accounts.User{ID: owner, Username: "alice"}))
	recorder := httptest.NewRecorder()
	protocol.New(e.store, nil).ServeHTTP(recorder, request)
	var answer struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil || recorder.Code != http.StatusUnprocessableEntity || answer.Error.Code != "song_unusable" {
		t.Fatalf("POST .../generate = %d %s", recorder.Code, recorder.Body)
	}
	if got := e.project(owner, project.ID).State; got != domain.VenusPending {
		t.Fatalf("state = %s, want pending", got)
	}
}

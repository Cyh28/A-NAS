package app_test

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-audio/wav"

	"github.com/zhongwater123/A-NAS/internal/videocut/app"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// newCatalogEnv is a Venus store with the demo catalog installed.
func newCatalogEnv(t *testing.T) *venusEnv {
	t.Helper()
	root := t.TempDir()
	if err := app.WriteDemoCatalog(filepath.Join(root, app.CatalogDir)); err != nil {
		t.Fatal(err)
	}
	c := &clock{at: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	return &venusEnv{t: t, store: openStore(t, root, newLibrary(), c.now), clock: c}
}

func TestTheDemoCatalogIsServedWithItsSongs(t *testing.T) {
	e := newCatalogEnv(t)
	catalog, err := e.store.VenusCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Songs) != 4 || catalog.Defaults.Song != "demo-fast" || len(catalog.Styles) != 4 || len(catalog.Aspects) != 2 {
		t.Fatalf("catalog = %+v", catalog)
	}
	for i, song := range catalog.Songs {
		if song.Pinned != (i < 3) || song.Mood == "" || song.HighlightStart <= 0 {
			t.Fatalf("song %d = %+v", i, song)
		}
	}
	audio, err := e.store.OpenCatalogSong("demo-slow")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = audio.File.Close() }()
	// A WAV of the song's length.
	decoder := wav.NewDecoder(audio.File)
	length, err := decoder.Duration()
	if err != nil || audio.ContentType != "audio/wav" ||
		math.Abs(length.Seconds()-catalog.Songs[2].Duration) > 0.01 {
		t.Fatalf("audio = %v %v %s, want %v s", length, err, audio.ContentType, catalog.Songs[2].Duration)
	}
	if _, err := e.store.OpenCatalogSong("../catalog.json"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("a song not in the catalog: %v", err)
	}
}

func TestWithoutAValidCatalogThereIsNoneAndProjectsHaveNoSong(t *testing.T) {
	e := newVenusEnv(t)
	if _, err := e.store.VenusCatalog(); !errors.Is(err, domain.ErrCatalogUnavailable) {
		t.Fatalf("no catalog: %v", err)
	}
	if project := e.create("user:alice", "k", localFile("a.mov", 2)); project.Settings.Song != nil || project.Settings.FilmDuration != nil {
		t.Fatalf("settings = %+v", project.Settings)
	}
	root := t.TempDir()
	dir := filepath.Join(root, app.CatalogDir)
	if err := app.WriteDemoCatalog(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "demo-nature.wav")); err != nil {
		t.Fatal(err)
	}
	store := openStore(t, root, newLibrary(), time.Now)
	if _, err := store.VenusCatalog(); !errors.Is(err, domain.ErrCatalogUnavailable) {
		t.Fatalf("a song's file missing: %v", err)
	}
}

func TestANewProjectStartsWithTheDefaultSongAndItsLength(t *testing.T) {
	e := newCatalogEnv(t)
	project := e.create("user:alice", "k", localFile("a.mov", 2))
	song, length := project.Settings.Song, project.Settings.FilmDuration
	if song == nil || song.Source != "builtin" || song.ID != "demo-fast" || song.Status != "ready" || song.Title != "演示·快" {
		t.Fatalf("song = %+v", song)
	}
	// The demo's verse and chorus are 12 bars: at 140 bpm, 4 × 12 × 60/140 s.
	if length == nil || *length < 20.5 || *length > 20.6 {
		t.Fatalf("length = %v", length)
	}
}

func TestTheSettingsChangeAsTheMemberChoosesUntilGenerating(t *testing.T) {
	e := newCatalogEnv(t)
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	set := func(change app.VenusSettingsChange) (domain.VenusProject, error) {
		return e.store.SetVenusSettings(t.Context(), owner, project.ID, change)
	}
	text := func(s string) *string { return &s }
	changed, err := set(app.VenusSettingsChange{BuiltinSong: text("demo-slow"), Aspect: text("9:16"), Style: text("custom"), StyleText: text("先风景后人物")})
	if err != nil {
		t.Fatal(err)
	}
	settings := changed.Settings
	if settings.Song.ID != "demo-slow" || *settings.FilmDuration < 35.9 || *settings.FilmDuration > 36.1 ||
		settings.Aspect != "9:16" || settings.AspectMode != "manual" || settings.Style != "custom" || settings.StyleText != "先风景后人物" {
		t.Fatalf("settings = %+v", settings)
	}
	// Automatic again: the aspect follows the landscape file.
	if changed, err = set(app.VenusSettingsChange{AspectMode: text("auto")}); err != nil || changed.Settings.Aspect != "16:9" {
		t.Fatalf("auto: %v %+v", err, changed.Settings)
	}
	long := make([]rune, app.MaxVenusStyleText+1)
	for i := range long {
		long[i] = '字'
	}
	for name, change := range map[string]app.VenusSettingsChange{
		"nothing":        {},
		"a song not had": {BuiltinSong: text("other")},
		"an aspect":      {Aspect: text("4:3")},
		"a style":        {Style: text("fast")},
		"a mode":         {AspectMode: text("sometimes")},
		"too many words": {StyleText: text(string(long))},
		"a NUL in words": {StyleText: text("先风景\x00后人物")},
	} {
		if _, err := set(change); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := e.store.SetVenusSettings(t.Context(), owner, app.VenusSampleID, app.VenusSettingsChange{Style: text("smart")}); !errors.Is(err, domain.ErrSampleReadOnly) {
		t.Fatalf("the sample: %v", err)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); err != nil {
		t.Fatal(err)
	}
	if _, err := set(app.VenusSettingsChange{Style: text("smart")}); !errors.Is(err, domain.ErrProjectState) {
		t.Fatalf("after generating: %v", err)
	}
}

func TestASongTheCatalogNoLongerHasIsUnusable(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, app.CatalogDir)
	if err := app.WriteDemoCatalog(dir); err != nil {
		t.Fatal(err)
	}
	c := &clock{at: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	store := openStore(t, root, newLibrary(), c.now)
	e := &venusEnv{t: t, store: store, clock: c}
	owner := "user:alice"
	project := e.create(owner, "k", localFile("a.mov", 2))
	if song := project.Settings.Song; song.ID != "demo-fast" || song.Status != "ready" || song.HighlightStart == nil {
		t.Fatalf("song = %+v", song)
	}
	// The catalog is replaced by one without demo-fast.
	data, err := os.ReadFile(filepath.Join(dir, app.CatalogFile))
	if err != nil {
		t.Fatal(err)
	}
	replaced := strings.ReplaceAll(string(data), `"demo-fast"`, `"demo-quick"`)
	if err := os.WriteFile(filepath.Join(dir, app.CatalogFile), []byte(replaced), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	e.store = openStore(t, root, newLibrary(), c.now)
	if song := e.project(owner, project.ID).Settings.Song; song.ID != "demo-fast" || song.Status != "unusable" || song.HighlightStart != nil {
		t.Fatalf("a song gone from the catalog = %+v", song)
	}
	if _, err := e.store.GenerateVenus(t.Context(), owner, project.ID, "g"); !errors.Is(err, domain.ErrVenusSongUnusable) {
		t.Fatalf("generating with it: %v", err)
	}
	quick := "demo-quick"
	changed, err := e.store.SetVenusSettings(t.Context(), owner, project.ID, app.VenusSettingsChange{BuiltinSong: &quick})
	if err != nil || changed.Settings.Song.Status != "ready" || changed.Settings.Song.HighlightStart == nil {
		t.Fatalf("the catalog's song instead: %v %+v", err, changed.Settings.Song)
	}
}

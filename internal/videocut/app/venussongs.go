package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/zhongwater123/A-NAS/internal/videocut/db"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// The built-in catalog (docs/architecture/venus-start-prepare.md, 设置与曲库)
// is installed in catalog/ under the store's root: catalog.json and the
// songs' files beside it (docs/runbooks/install-videocut-catalog.md). It is read
// when the store opens; without one, or with one that is not valid, VideoCut
// serves no catalog and new projects start without a song.

// CatalogDir is where the catalog is installed under the store's root.
const CatalogDir = "catalog"

// CatalogFile is the catalog's list in CatalogDir.
const CatalogFile = "catalog.json"

// maxCatalogBytes bounds catalog.json: twenty songs' structures, each a
// few thousand beats.
const maxCatalogBytes = 8 << 20

// loadCatalog reads the catalog installed in dir; a missing one is nil
// without an error.
func loadCatalog(dir string) (*domain.VenusSongs, error) {
	file, err := os.Open(filepath.Join(dir, CatalogFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxCatalogBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCatalogBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", domain.ErrVenusCatalog, CatalogFile, maxCatalogBytes)
	}
	var installed domain.VenusCatalogFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&installed); err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrVenusCatalog, err)
	}
	songs, err := domain.NewVenusSongs(installed)
	if err != nil {
		return nil, err
	}
	for _, song := range installed.Songs {
		info, err := os.Stat(filepath.Join(dir, song.File))
		if err != nil || !info.Mode().IsRegular() || info.Size() > domain.VenusMaxSongBytes {
			return nil, fmt.Errorf("%w: song %q has no file %s of at most 100 MiB", domain.ErrVenusCatalog, song.ID, song.File)
		}
	}
	return songs, nil
}

// VenusCatalog is the catalog (GET /catalog).
func (s *Store) VenusCatalog() (domain.VenusCatalog, error) {
	if s.catalog == nil {
		return domain.VenusCatalog{}, domain.ErrCatalogUnavailable
	}
	return s.catalog.Catalog(), nil
}

// CatalogAudio is a song's file to listen to. Tag names the song, so that
// a song served under the same address as another is not taken for it.
type CatalogAudio struct {
	File        *os.File
	ContentType string
	Tag         string
}

// OpenCatalogSong opens a song of the catalog to listen to (试听); the
// caller closes it.
func (s *Store) OpenCatalogSong(id string) (CatalogAudio, error) {
	song, ok := s.catalog.Song(id)
	if !ok {
		return CatalogAudio{}, domain.ErrNotFound
	}
	file, err := os.Open(filepath.Join(s.root, CatalogDir, song.File))
	if err != nil {
		return CatalogAudio{}, err
	}
	return CatalogAudio{File: file, ContentType: audioType(song.File), Tag: "catalog-" + song.ID}, nil
}

// audioType is the media type of a song's file by its extension.
func audioType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	default:
		return "application/octet-stream"
	}
}

// newVenusSettings are a new project's settings: the catalog's defaults,
// its first song with the film's length when there is a catalog.
func (s *Store) newVenusSettings() domain.VenusSettings {
	settings := domain.DefaultVenusSettings()
	if s.catalog != nil {
		builtin(&settings, s.catalog.Initial())
	}
	return settings
}

// builtin makes song the settings' song.
func builtin(settings *domain.VenusSettings, song domain.VenusBuiltinSong) {
	settings.Song = song.ProjectSong()
	length := song.Span.Seconds()
	settings.FilmDuration = &length
}

// VenusSettingsChange is what PATCH .../settings changes; nil leaves it.
type VenusSettingsChange struct {
	Aspect      *string `json:"aspect,omitempty"`
	AspectMode  *string `json:"aspectMode,omitempty"`
	Style       *string `json:"style,omitempty"`
	StyleText   *string `json:"styleText,omitempty"`
	BuiltinSong *string `json:"builtinSong,omitempty"`
}

// MaxVenusStyleText bounds 自定义's words (M4-4): they go whole into the
// planning prompt (domain.VenusStylePrompt), so a sentence or two, as the
// user decided on 2026-12-02 (#778).
const MaxVenusStyleText = 100

// check reports whether the change is one the contract allows.
func (c VenusSettingsChange) check(catalog *domain.VenusSongs) error {
	if c.Aspect == nil && c.AspectMode == nil && c.Style == nil && c.StyleText == nil && c.BuiltinSong == nil {
		return domain.ErrInvalid
	}
	if c.Aspect != nil && *c.Aspect != domain.VenusLandscape && *c.Aspect != domain.VenusPortrait {
		return domain.ErrInvalid
	}
	if c.AspectMode != nil && *c.AspectMode != domain.VenusAspectAuto && *c.AspectMode != venusAspectManual {
		return domain.ErrInvalid
	}
	// An aspect is chosen by hand: with auto the server sets it.
	if c.Aspect != nil && c.AspectMode != nil && *c.AspectMode == domain.VenusAspectAuto {
		return domain.ErrInvalid
	}
	if c.Style != nil && !domain.VenusStyle(*c.Style) {
		return domain.ErrInvalid
	}
	if c.StyleText != nil && !validText(*c.StyleText, MaxVenusStyleText) {
		return domain.ErrInvalid
	}
	if c.BuiltinSong != nil {
		if _, ok := catalog.Song(*c.BuiltinSong); !ok {
			return domain.ErrInvalid
		}
	}
	return nil
}

const venusAspectManual = "manual"

// SetVenusSettings changes owner's project id's settings while it is
// importing or pending, saved as they change (M4). Choosing an aspect makes
// it manual; making it automatic again sets it by the selection. From
// uploading on the settings are the snapshot generating took, and only its
// song changes, to one of the catalog, while it is unusable
// (songChangeable).
func (s *Store) SetVenusSettings(ctx context.Context, owner, id string, change VenusSettingsChange) (domain.VenusProject, error) {
	if err := change.check(s.catalog); err != nil {
		return domain.VenusProject{}, err
	}
	released := false
	project, err := s.changeVenus(ctx, owner, id, false, func(_ *db.Tx, project *venusProject) error {
		if project.songChangeable() {
			// The snapshot's song alone, while it is unusable (#781).
			if change.BuiltinSong == nil || change.Aspect != nil || change.AspectMode != nil || change.Style != nil || change.StyleText != nil {
				return domain.ErrProjectState
			}
			released = project.settings.Song.Source == domain.VenusSongImported
			song, _ := s.catalog.Song(*change.BuiltinSong)
			builtin(&project.settings, song)
			return nil
		}
		if err := project.in(domain.VenusImporting, domain.VenusPending); err != nil {
			return err
		}
		settings := &project.settings
		if change.Aspect != nil {
			settings.Aspect, settings.AspectMode = *change.Aspect, venusAspectManual
		}
		if change.AspectMode != nil {
			settings.AspectMode = *change.AspectMode
		}
		if change.Style != nil {
			settings.Style = *change.Style
		}
		if change.StyleText != nil {
			settings.StyleText = *change.StyleText
		}
		if change.BuiltinSong != nil {
			released = settings.Song != nil && settings.Song.Source == domain.VenusSongImported
			song, _ := s.catalog.Song(*change.BuiltinSong)
			builtin(settings, song)
		}
		return nil
	})
	if err == nil && released {
		// The imported song before goes unless something else uses it.
		s.releaseSong(ctx, owner)
	}
	return project, err
}

// songChangeable reports whether the snapshot's song may change after
// generating was asked for (#781; docs/specs/venus-start-prepare.md, 导入的歌):
// while it is unusable and the project is uploading, queued, or generating
// before the film is arranged. Interrupted, it waits to be uploading again.
// Venus does not arrange films yet, so generating counts as before; failing
// for song_unusable, which allows it too, comes with arranging.
func (p *venusProject) songChangeable() bool {
	if song := p.settings.Song; song == nil || song.Status != domain.VenusSongUnusable {
		return false
	}
	switch p.state() {
	case domain.VenusUploading, domain.VenusQueued, domain.VenusGenerating:
		return true
	default:
		return false
	}
}

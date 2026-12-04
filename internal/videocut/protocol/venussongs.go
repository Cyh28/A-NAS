package protocol

import (
	"fmt"
	"net/http"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/httpjson"
	"github.com/zhongwater123/A-NAS/internal/videocut/app"
)

// The catalog and the settings (M4; docs/architecture/venus-start-prepare.md,
// 设置与曲库).

func (h *handler) catalog(w http.ResponseWriter, r *http.Request, _ accounts.User) {
	catalog, err := h.store.VenusCatalog()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpjson.Write(w, http.StatusOK, catalog)
}

// catalogSong serves a song of the catalog to listen to, with Range support.
func (h *handler) catalogSong(w http.ResponseWriter, r *http.Request, _ accounts.User) {
	audio, err := h.store.OpenCatalogSong(r.PathValue("songID"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// A catalog replaced may keep a song's id for another file, so the
	// browser asks again each time; the ETag answers 304 while it is the same.
	h.serveAudio(w, r, audio)
}

// serveAudio sends a song's file, which it closes, with Range support. Both
// a catalog song and a project's may be another file under the same
// address later, so the browser asks again each time.
func (h *handler) serveAudio(w http.ResponseWriter, r *http.Request, audio app.CatalogAudio) {
	defer func() { _ = audio.File.Close() }()
	info, err := audio.File.Stat()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", audio.ContentType)
	w.Header().Set("Cache-Control", "private, no-cache")
	// The project's song changes under one address, and a song kept before
	// may be older than the one it replaces: a modification time alone
	// would answer 304 for the song before.
	w.Header().Set("ETag", fmt.Sprintf(`"%s-%d-%d"`, audio.Tag, info.Size(), info.ModTime().UnixNano()))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", info.ModTime(), audio.File)
}

func (h *handler) setVenusSettings(w http.ResponseWriter, r *http.Request, user accounts.User) {
	var change app.VenusSettingsChange
	if !httpjson.Read(w, r, maxVenusBytes, &change) {
		return
	}
	project, err := h.store.SetVenusSettings(r.Context(), user.ID, r.PathValue("projectID"), change)
	h.answerVenus(w, r, project, err)
}

// importVenusSong takes a song file from the browser as the project's song
// (M4-1 导入): the body is the file, name its name.
func (h *handler) importVenusSong(w http.ResponseWriter, r *http.Request, user accounts.User) {
	project, err := h.store.ImportVenusSong(r.Context(), user.ID, r.PathValue("projectID"), r.URL.Query().Get("name"), r.Body)
	h.answerVenus(w, r, project, err)
}

// venusSong serves the project's song to listen to, with Range support.
func (h *handler) venusSong(w http.ResponseWriter, r *http.Request, user accounts.User) {
	audio, err := h.store.OpenVenusSong(r.Context(), user.ID, r.PathValue("projectID"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// The project's song changes under the same URL as the member chooses.
	h.serveAudio(w, r, audio)
}

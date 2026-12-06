package protocol

import (
	"net/http"

	"golang.org/x/time/rate"

	"github.com/zhongwater123/A-NAS/internal/accounts"
	"github.com/zhongwater123/A-NAS/internal/httpjson"
	"github.com/zhongwater123/A-NAS/internal/videocut/app"
)

// A member's batches of events come at most this fast, all their pages
// together (author's default, can change). A page in use sends one at most
// every 2 seconds while the member works, one every 30 seconds idle, one
// whenever it is hidden and one as soon as 50 events wait; after being
// offline it sends what it kept (track.ts keeps 500 events). One a second
// with a burst of 30 leaves two pages room, and a script sending batch after
// batch is refused with 429, which the page sends again later; what bounds
// the data volume is maxVenusEventsKept (app/venusevents.go).
const (
	eventBatchRate  = rate.Limit(1)
	eventBatchBurst = 30
)

// reportVenusEvents keeps a batch of the film page's events (#877). The page
// sends at most 60 KiB at once (web/src/videocut/app/track.ts); a body is
// taken up to the usual limit.
func (h *handler) reportVenusEvents(w http.ResponseWriter, r *http.Request, user accounts.User) {
	var request struct {
		RequestKey string           `json:"requestKey"`
		Events     []app.VenusEvent `json:"events"`
	}
	if !h.events.allow(user.ID) {
		httpjson.WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	if !httpjson.Read(w, r, httpjson.Limit, &request) {
		return
	}
	if err := h.store.ReportVenusEvents(r.Context(), user.ID, r.PathValue("projectID"), request.RequestKey, request.Events); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

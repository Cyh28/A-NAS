package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/zhongwater123/A-NAS/internal/videocut/db"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// VenusTimeline is owner's project id's timeline as the film page reads it
// (#883, GET .../timeline): the one generating wrote (#852, G4) and editing
// changes (9b). ErrNotFound for a project owner does not have, also one
// deleted while read; ErrProjectState for one whose film is not made yet:
// any state before ready, and failed. The sample has none here (ErrNotFound):
// its film is the sample's own, not made yet (#852, G7).
func (s *Store) VenusTimeline(ctx context.Context, owner, id string) (domain.VenusTimelineAnswer, error) {
	project, err := s.liveVenus(ctx, s.db, owner, id)
	if err != nil {
		return domain.VenusTimelineAnswer{}, err
	}
	if err := project.in(domain.VenusReady, domain.VenusExporting, domain.VenusExported); err != nil {
		return domain.VenusTimelineAnswer{}, err
	}
	kept, err := s.db.VenusTimeline(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		// Made ready and given its timeline in one transaction (FinishVenus):
		// none now means the project was deleted since it was read.
		if _, again := s.liveVenus(ctx, s.db, owner, id); again != nil {
			return domain.VenusTimelineAnswer{}, again
		}
		return domain.VenusTimelineAnswer{}, fmt.Errorf("project %s is %s with no timeline", id, project.state())
	}
	if err != nil {
		return domain.VenusTimelineAnswer{}, err
	}
	var timeline domain.VenusTimeline
	if err := json.Unmarshal([]byte(kept), &timeline); err != nil {
		return domain.VenusTimelineAnswer{}, fmt.Errorf("project %s timeline: %w", id, err)
	}
	return timeline.Answer(), nil
}

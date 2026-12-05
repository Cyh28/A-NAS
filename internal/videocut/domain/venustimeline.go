package domain

// VenusTimelineAnswer is a film's timeline as the film page reads it
// (VideoCutTimeline, #883): the timeline as kept without what editing keeps
// with it, the candidates. changedSlots and unfilledSlots are left out: they
// name what an edit, undo or redo changed, and reading changes nothing.
type VenusTimelineAnswer struct {
	Revision int         `json:"revision"`
	Duration float64     `json:"duration"`
	Parts    []VenusPart `json:"parts"`
	Shots    []VenusShot `json:"shots"`
	CanUndo  bool        `json:"canUndo"`
	CanRedo  bool        `json:"canRedo"`
}

// Answer is timeline as the film page reads it. Nothing is undone or redone
// until editing comes (9b), so there is no step to undo or redo.
func (timeline VenusTimeline) Answer() VenusTimelineAnswer {
	return VenusTimelineAnswer{Revision: timeline.Revision, Duration: timeline.Duration, Parts: timeline.Parts, Shots: timeline.Shots}
}

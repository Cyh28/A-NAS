package domain_test

import (
	"math"
	"strings"
	"testing"

	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// exportable checks music's slots cover its span end to end and that a
// timeline of them is one export renders: no slot over 12 seconds, the film
// no longer than 150, counted in frames as VenusSegments counts them.
func exportable(t *testing.T, music domain.VenusMusic) {
	t.Helper()
	frame := func(seconds float64) int { return int(math.Round(seconds * domain.FilmRate)) }
	at := 0.0
	for _, part := range music.Parts {
		for _, slot := range part.Slots {
			if slot.Start != at || slot.End <= slot.Start {
				t.Fatalf("slot %+v after %g", slot, at)
			}
			if frame(slot.End)-frame(slot.Start) > domain.MaxVenusSegmentFrames {
				t.Fatalf("slot %+v lasts more than export renders", slot)
			}
			at = slot.End
		}
	}
	if math.Abs(at-music.Span.Seconds()) > 0.005 || frame(at) > domain.MaxVenusFilmFrames {
		t.Fatalf("the slots end at %g, the span lasts %g", at, music.Span.Seconds())
	}
}

// A verse and choruses longer than export renders (150 s) end on the last
// downbeat within it, so the film can still be exported (#899 review).
func TestAFilmLongerThanExportRendersEndsOnABarLineWithin(t *testing.T) {
	// 120 bpm: a bar is 2 seconds; verse and chorus last 160.
	structure, _ := bars(120, "intro", 2, "verse", 40, "chorus", 40, "outro", 4)
	span, ok := domain.VenusFilmSpan(structure)
	if !ok || span != (domain.VenusSpan{Start: 4, End: 152}) {
		t.Fatalf("span = %+v %v, want 4 s to the downbeat at 152 s", span, ok)
	}
	music, _ := domain.VenusMusicOf(structure)
	covers(t, music, structure)
	exportable(t, music)
}

// A slow song's two bars, longer than export renders (12 s), are cut at the
// bar line between them (#899 review).
func TestASlowSongsTwoBarsAreCutInTwo(t *testing.T) {
	// 40 bpm: a bar is 6 seconds, two of them 12.
	structure, _ := bars(40, "verse", 8, "chorus", 4, "outro", 1)
	music, ok := domain.VenusMusicOf(structure)
	if !ok {
		t.Fatal("no music")
	}
	want := "verse 0-48: 1 1 1 1 1 1 1 1 | chorus 48-72: 1 1 1 1"
	if got := layout(music); got != want {
		t.Fatalf("parts\n%s\nwant\n%s", got, want)
	}
	covers(t, music, structure)
	exportable(t, music)
}

// A gap where allin1 found no downbeat, as in a quiet stretch, is cut at a
// beat, or at its middle without beats either, until no slot is too long.
func TestAGapWithoutDownbeatsIsCutUntilEverySlotIsExported(t *testing.T) {
	structure, _ := bars(120, "verse", 30)
	without := func(times []float64) []float64 {
		var kept []float64
		for _, t := range times {
			if t <= 4 || t >= 30 {
				kept = append(kept, t)
			}
		}
		return kept
	}
	structure.Downbeats = without(structure.Downbeats)
	music, _ := domain.VenusMusicOf(structure)
	exportable(t, music)
	// Some beats left in the gap: the cuts fall on them.
	structure.Beats = append(without(structure.Beats), 11, 19, 25)
	music, _ = domain.VenusMusicOf(structure)
	exportable(t, music)
	for _, part := range music.Parts {
		for _, slot := range part.Slots {
			if slot.End > 4 && slot.End < 30 && !domain.OnBeat(structure.Beats, slot.End) {
				t.Fatalf("slot %+v ends off a beat in the gap", slot)
			}
		}
	}
}

// The structural check refuses a timeline export could never render, so
// that generating fails at once rather than the member's export, over and
// over (#899 review).
func TestTheStructuralCheckRefusesAShotExportCannotRender(t *testing.T) {
	// 30 bpm: a bar is 8 seconds; the verse's slots are one bar each.
	in := fillInputAt(t, 30, 60, 60, 60)
	verse := &in.Music.Parts[0]
	if len(verse.Slots) < 2 {
		t.Fatalf("verse slots %+v", verse.Slots)
	}
	first, second := verse.Slots[0], verse.Slots[1]
	verse.Slots = append([]domain.VenusMusicSlot{{Start: first.Start, End: second.End, Bars: 2}}, verse.Slots[2:]...)
	filled, err := domain.VenusFill(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := domain.VenusCheck(in.Music, filled.Shots, in.Cards, beatsOf(in)); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Fatalf("a 16-second shot: %v", err)
	}
}

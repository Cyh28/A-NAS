package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

func TestAVenusProjectIsNamedByTheDaysItsFilesWereShot(t *testing.T) {
	for _, c := range []struct {
		name    string
		takenAt []string
		want    string
	}{
		{"several days", []string{"2026-11-07T10:00:00+08:00", "2026-11-02T09:00:00+08:00", "2026-11-04T20:00:00+08:00"}, "11-02至11-07·3天"},
		{"every day of a week", []string{"2026-11-02T09:00:00+08:00", "2026-11-03T09:00:00+08:00", "2026-11-04T09:00:00+08:00",
			"2026-11-05T09:00:00+08:00", "2026-11-06T09:00:00+08:00", "2026-11-07T09:00:00+08:00"}, "11-02至11-07·6天"},
		{"one day, twice", []string{"2026-11-02T09:00:00+08:00", "2026-11-02T18:00:00+08:00"}, "11-02·1天"},
		{"across a year", []string{"2025-12-30T09:00:00+08:00", "2026-01-02T09:00:00+08:00"}, "2025-12-30至2026-01-02·2天"},
		// 23:30 in Beijing is the 2nd there, though the 1st in UTC: the
		// day is the one where it was shot.
		{"in its own offset", []string{"2026-11-02T23:30:00+08:00", "2026-11-02T15:30:00Z"}, "11-02·1天"},
		{"no day", nil, "未知日期"},
		{"no day that reads", []string{"", "yesterday"}, "未知日期"},
	} {
		if got := domain.VenusName(c.takenAt); got != c.want {
			t.Errorf("%s: VenusName = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestASecondVenusProjectOfTheSameDaysTakesANumber(t *testing.T) {
	taken := map[string]bool{"11-02·1天": true, "11-02·1天（2）": true}
	if got := domain.UniqueVenusName("11-02·1天", func(name string) bool { return taken[name] }); got != "11-02·1天（3）" {
		t.Fatalf("UniqueVenusName = %q", got)
	}
	if got := domain.UniqueVenusName("11-03·1天", func(name string) bool { return taken[name] }); got != "11-03·1天" {
		t.Fatalf("UniqueVenusName = %q", got)
	}
}

func TestAVenusFileIsCheckedAsTheContractSays(t *testing.T) {
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	zero, wide := 0, 1920
	for _, c := range []struct {
		name string
		file domain.VenusLocalFile
		want error
	}{
		{"a file", domain.VenusLocalFile{Name: "a.mov", Size: 1, ModifiedAt: at, Width: &wide, TakenAt: "2026-11-02T09:00:00+08:00"}, nil},
		{"4 GiB", domain.VenusLocalFile{Name: "a.mov", Size: domain.MaxVenusFileBytes, ModifiedAt: at}, nil},
		{"past 4 GiB", domain.VenusLocalFile{Name: "a.mov", Size: domain.MaxVenusFileBytes + 1, ModifiedAt: at}, domain.ErrFileTooLarge},
		{"no name", domain.VenusLocalFile{Size: 1, ModifiedAt: at}, domain.ErrInvalid},
		{"empty", domain.VenusLocalFile{Name: "a.mov", ModifiedAt: at}, domain.ErrInvalid},
		{"no time", domain.VenusLocalFile{Name: "a.mov", Size: 1}, domain.ErrInvalid},
		{"no width", domain.VenusLocalFile{Name: "a.mov", Size: 1, ModifiedAt: at, Width: &zero}, domain.ErrInvalid},
		{"not a time", domain.VenusLocalFile{Name: "a.mov", Size: 1, ModifiedAt: at, TakenAt: "yesterday"}, domain.ErrInvalid},
		{"a NUL", domain.VenusLocalFile{Name: "a\x00.mov", Size: 1, ModifiedAt: at}, domain.ErrInvalid},
	} {
		if got := c.file.Check(); !errors.Is(got, c.want) {
			t.Errorf("%s: Check = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnAutomaticAspectFollowsMostOfTheSelectedFiles(t *testing.T) {
	landscape, portrait := [2]int{1920, 1080}, [2]int{1080, 1920}
	for _, c := range []struct {
		sides [][2]int
		want  string
	}{
		{[][2]int{portrait, portrait, landscape}, domain.VenusPortrait},
		{[][2]int{portrait, landscape}, domain.VenusLandscape},
		{[][2]int{{1080, 1080}}, domain.VenusLandscape},
		{nil, domain.VenusLandscape},
	} {
		if got := domain.VenusAspect(c.sides); got != c.want {
			t.Errorf("VenusAspect(%v) = %s, want %s", c.sides, got, c.want)
		}
	}
}

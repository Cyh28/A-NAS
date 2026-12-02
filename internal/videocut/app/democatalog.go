package app

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/zhongwater123/A-NAS/internal/atomicfile"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
	"github.com/zhongwater123/A-NAS/internal/videocutcompute"
)

// The demo catalog stands in for the licensed songs where none are
// installed: development and its Fake preview, and the tests. Its songs are
// click tracks made here, a click on every beat and a higher one on every
// downbeat, with the structure they were made to.

// demoSong is a demo song: its tempo in beats a minute, and its sections in
// bars of four beats.
type demoSong struct {
	id, title, mood, tempo string
	bpm                    float64
	pinned                 bool
}

var demoSongs = []demoSong{
	{"demo-fast", "演示·快", "欢快", domain.VenusFast, 140, true},
	{"demo-medium", "演示·中", "轻松", domain.VenusMedium, 110, true},
	{"demo-slow", "演示·慢", "静谧", domain.VenusSlow, 80, true},
	{"demo-nature", "演示·自然", "自然", "", 90, false},
}

// demoSections are every demo song's sections, in bars.
var demoSections = []struct {
	label string
	bars  int
}{{"intro", 2}, {"verse", 6}, {"chorus", 6}, {"verse", 4}, {"chorus", 6}, {"outro", 2}}

const demoRate = 8000

// WriteDemoCatalog installs the demo catalog in dir unless another catalog
// is there; a demo catalog there is written again, as this version makes
// it.
func WriteDemoCatalog(dir string) error {
	switch data, err := os.ReadFile(filepath.Join(dir, CatalogFile)); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		var installed domain.VenusCatalogFile
		if json.Unmarshal(data, &installed) != nil || !demo(installed) {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var catalog domain.VenusCatalogFile
	for _, song := range demoSongs {
		structure, duration := demoStructure(song.bpm)
		file := song.id + ".wav"
		if err := atomicfile.Write(filepath.Join(dir, file), demoWAV(structure, duration), 0o600); err != nil {
			return err
		}
		catalog.Songs = append(catalog.Songs, domain.VenusCatalogEntry{ID: song.id, Title: song.title, File: file,
			Duration: duration, Mood: song.mood, Tempo: song.tempo, Pinned: song.pinned, Structure: structure})
	}
	data, err := json.MarshalIndent(catalog, "", " ")
	if err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(dir, CatalogFile), data, 0o600)
}

// demo reports whether an installed catalog is a demo catalog: every song
// is one of its click tracks.
func demo(installed domain.VenusCatalogFile) bool {
	for _, song := range installed.Songs {
		if !strings.HasPrefix(song.ID, "demo-") {
			return false
		}
	}
	return len(installed.Songs) > 0
}

func demoStructure(bpm float64) (videocutcompute.Structure, float64) {
	beat := 60 / bpm
	round := func(t float64) float64 { return math.Round(t*100) / 100 }
	structure := videocutcompute.Structure{Model: "demo", BPM: bpm}
	at := 0
	for _, section := range demoSections {
		start := at
		for range section.bars {
			for i := range 4 {
				t := round(float64(at) * beat)
				structure.Beats = append(structure.Beats, t)
				if i == 0 {
					structure.Downbeats = append(structure.Downbeats, t)
				}
				at++
			}
		}
		structure.Segments = append(structure.Segments, videocutcompute.Section{
			Start: round(float64(start) * beat), End: round(float64(at) * beat), Label: section.label})
	}
	return structure, round(float64(at) * beat)
}

// demoWAV is a mono 16-bit WAV of the clicks.
func demoWAV(structure videocutcompute.Structure, duration float64) []byte {
	samples := make([]int16, int(duration*demoRate))
	click := func(at, pitch float64) {
		first := int(at * demoRate)
		for i := 0; i < demoRate/20 && first+i < len(samples); i++ {
			t := float64(i) / demoRate
			samples[first+i] += int16(9000 * math.Exp(-t*60) * math.Sin(2*math.Pi*pitch*t))
		}
	}
	for _, beat := range structure.Beats {
		pitch := 880.0
		if domain.OnBeat(structure.Downbeats, beat) {
			pitch = 1760
		}
		click(beat, pitch)
	}
	out := make([]byte, 44+2*len(samples))
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+2*len(samples)))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1)
	binary.LittleEndian.PutUint16(out[22:], 1)
	binary.LittleEndian.PutUint32(out[24:], demoRate)
	binary.LittleEndian.PutUint32(out[28:], demoRate*2)
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(2*len(samples)))
	for i, sample := range samples {
		binary.LittleEndian.PutUint16(out[44+2*i:], uint16(sample))
	}
	return out
}

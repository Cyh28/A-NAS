package app

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/abema/go-mp4"
)

// Rewriting a proxy (#935, docs/architecture/venus-preview-proxy.md, 决策
// 5, 收完后整理成普通 MP4): the FFmpeg Worker sends a fragmented MP4, an
// empty moov and then a moof and mdat a second; the page plays a plain MP4
// whose index comes first, as #841 measured. flattenProxy moves the
// fragments' samples, as they are, into one mdat after a moov that indexes
// them: nothing is decoded or encoded again. The worker's output comes from
// a member's upload, so it is read as untrusted: anything it cannot index
// is errProxyFlatten, and the proxy fails as unreadable. The boxes are read
// and written with github.com/abema/go-mp4, which the photo library reads
// MP4 with already.

// errProxyFlatten: the fragmented MP4 cannot be rewritten.
var errProxyFlatten = errors.New("the proxy cannot be rewritten as a plain MP4")

// maxProxySamples bounds the samples of one proxy: 30 a second for 24 hours.
const maxProxySamples = 30 * 60 * 60 * 24

// proxySample is one sample of a fragmented proxy: where its data is in
// the fragmented file, and how it plays.
type proxySample struct {
	offset, size uint64
	duration     uint32
	offsetTime   int64 // its composition time offset
	sync         bool
}

// fragmentedProxy is what flattenProxy reads of a fragmented proxy.
type fragmentedProxy struct {
	tracks  int
	samples []proxySample
	// signed is whether a composition offset is negative, as a version 1
	// trun gives them.
	signed bool
	// trex's defaults for the track.
	trex mp4.Trex
	// data is each mdat's payload, as [start, end) in the file.
	data [][2]uint64
	// The movie's and the track's timescales.
	movieScale, mediaScale uint32
}

// sampleIsNonSync is sample_is_non_sync_sample of a sample's flags.
const sampleIsNonSync = 0x00010000

// flattenProxy rewrites the fragmented MP4 in as a plain MP4 out, its moov
// before its mdat. Either error is errProxyFlatten, but out's own.
func flattenProxy(in io.ReadSeeker, out io.WriteSeeker) error {
	read, err := readFragments(in)
	if err != nil {
		return fmt.Errorf("%w: %w", errProxyFlatten, err)
	}
	if read.tracks != 1 || len(read.samples) == 0 || read.movieScale == 0 || read.mediaScale == 0 {
		return fmt.Errorf("%w: %d tracks and %d samples", errProxyFlatten, read.tracks, len(read.samples))
	}
	for _, sample := range read.samples {
		if !read.within(sample.offset, sample.size) {
			return fmt.Errorf("%w: a sample is outside the media data", errProxyFlatten)
		}
	}
	return writePlain(in, out, read)
}

// within reports whether size bytes from offset lie in one mdat's payload.
func (f *fragmentedProxy) within(offset, size uint64) bool {
	for _, data := range f.data {
		if offset >= data[0] && size <= data[1]-offset {
			return true
		}
	}
	return false
}

// readFragments reads the samples of the fragmented MP4 in.
func readFragments(in io.ReadSeeker) (*fragmentedProxy, error) {
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	read := &fragmentedProxy{}
	var (
		moof     uint64    // where the moof being read starts
		tfhd     *mp4.Tfhd // the traf being read's header
		next     uint64    // where the traf's next run's data starts
		sawMoov  bool
		trexSeen bool
	)
	_, err := mp4.ReadBoxStructure(in, func(h *mp4.ReadHandle) (any, error) {
		path := h.Path
		switch {
		case len(path) == 1 && path[0] == mp4.BoxTypeMoov():
			if sawMoov {
				return nil, errors.New("more than one moov")
			}
			sawMoov = true
			return h.Expand()
		case len(path) == 2 && path[0] == mp4.BoxTypeMoov() && path[1] == mp4.BoxTypeTrak():
			read.tracks++
			return h.Expand()
		case len(path) == 2 && path[0] == mp4.BoxTypeMoov() && path[1] == mp4.BoxTypeMvhd():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if mvhd, ok := box.(*mp4.Mvhd); ok {
				read.movieScale = mvhd.Timescale
			}
			return nil, nil
		case len(path) == 3 && path[1] == mp4.BoxTypeTrak() && path[2] == mp4.BoxTypeMdia():
			return h.Expand()
		case len(path) == 4 && path[2] == mp4.BoxTypeMdia() && path[3] == mp4.BoxTypeMdhd():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if mdhd, ok := box.(*mp4.Mdhd); ok {
				read.mediaScale = mdhd.Timescale
			}
			return nil, nil
		case len(path) == 2 && path[0] == mp4.BoxTypeMoov() && path[1] == mp4.BoxTypeMvex():
			return h.Expand()
		case len(path) == 3 && path[2] == mp4.BoxTypeTrex():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			trex, ok := box.(*mp4.Trex)
			if !ok || trexSeen {
				return nil, errors.New("an unexpected trex")
			}
			read.trex, trexSeen = *trex, true
			return nil, nil
		case len(path) == 1 && path[0] == mp4.BoxTypeMoof():
			if !sawMoov {
				return nil, errors.New("a moof before the moov")
			}
			moof = h.BoxInfo.Offset
			return h.Expand()
		case len(path) == 2 && path[0] == mp4.BoxTypeMoof() && path[1] == mp4.BoxTypeTraf():
			tfhd = nil
			return h.Expand()
		case len(path) == 3 && path[2] == mp4.BoxTypeTfhd():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			header, ok := box.(*mp4.Tfhd)
			if !ok {
				return nil, errors.New("an unexpected tfhd")
			}
			tfhd = header
			next = moof
			if header.CheckFlag(mp4.TfhdBaseDataOffsetPresent) {
				next = header.BaseDataOffset
			}
			return nil, nil
		case len(path) == 3 && path[2] == mp4.BoxTypeTrun():
			if tfhd == nil {
				return nil, errors.New("a trun before its tfhd")
			}
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			trun, ok := box.(*mp4.Trun)
			if !ok {
				return nil, errors.New("an unexpected trun")
			}
			base := moof
			if tfhd.CheckFlag(mp4.TfhdBaseDataOffsetPresent) {
				base = tfhd.BaseDataOffset
			}
			if trun.CheckFlag(0x000001) {
				offset := int64(base) + int64(trun.DataOffset)
				if offset < 0 {
					return nil, errors.New("a run starts before the file")
				}
				next = uint64(offset)
			}
			var err2 error
			next, err2 = read.addRun(trun, tfhd, next)
			return nil, err2
		case len(path) == 1 && path[0] == mp4.BoxTypeMdat():
			start := h.BoxInfo.Offset + h.BoxInfo.HeaderSize
			read.data = append(read.data, [2]uint64{start, h.BoxInfo.Offset + h.BoxInfo.Size})
			return nil, nil
		}
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	if !sawMoov {
		return nil, errors.New("no moov")
	}
	return read, nil
}

// addRun adds trun's samples, whose data starts at offset, with tfhd's
// defaults, and answers where the next run's data starts.
func (f *fragmentedProxy) addRun(trun *mp4.Trun, tfhd *mp4.Tfhd, offset uint64) (uint64, error) {
	if uint64(len(f.samples))+uint64(trun.SampleCount) > maxProxySamples || int(trun.SampleCount) != len(trun.Entries) {
		return 0, errors.New("too many samples")
	}
	duration, size, flags := f.trex.DefaultSampleDuration, f.trex.DefaultSampleSize, f.trex.DefaultSampleFlags
	if tfhd.CheckFlag(mp4.TfhdDefaultSampleDurationPresent) {
		duration = tfhd.DefaultSampleDuration
	}
	if tfhd.CheckFlag(mp4.TfhdDefaultSampleSizePresent) {
		size = tfhd.DefaultSampleSize
	}
	if tfhd.CheckFlag(mp4.TfhdDefaultSampleFlagsPresent) {
		flags = tfhd.DefaultSampleFlags
	}
	for i, entry := range trun.Entries {
		sample := proxySample{offset: offset, size: uint64(size), duration: duration}
		sampleFlags := flags
		if trun.CheckFlag(0x000100) {
			sample.duration = entry.SampleDuration
		}
		if trun.CheckFlag(0x000200) {
			sample.size = uint64(entry.SampleSize)
		}
		switch {
		case trun.CheckFlag(0x000400):
			sampleFlags = entry.SampleFlags
		case i == 0 && trun.CheckFlag(0x000004):
			sampleFlags = trun.FirstSampleFlags
		}
		if trun.CheckFlag(0x000800) {
			if trun.GetVersion() == 0 {
				sample.offsetTime = int64(entry.SampleCompositionTimeOffsetV0)
			} else {
				sample.offsetTime = int64(entry.SampleCompositionTimeOffsetV1)
			}
		}
		if sample.offsetTime < 0 {
			f.signed = true
		}
		if sample.offsetTime > math.MaxInt32 {
			return 0, errors.New("a composition offset out of range")
		}
		sample.sync = sampleFlags&sampleIsNonSync == 0
		if offset+sample.size < offset {
			return 0, errors.New("a sample past the file")
		}
		offset += sample.size
		f.samples = append(f.samples, sample)
	}
	return offset, nil
}

// writePlain writes read's samples from in as a plain MP4 to out: ftyp and
// moov as in's but for their sample tables, durations and mvex, then the
// samples in one mdat, a chunk each.
func writePlain(in io.ReadSeeker, out io.WriteSeeker, read *fragmentedProxy) error {
	var mediaDuration, dataSize uint64
	for _, sample := range read.samples {
		mediaDuration += uint64(sample.duration)
		dataSize += sample.size
	}
	if _, err := in.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w := mp4.NewWriter(out)
	movieDuration := mediaDuration * uint64(read.movieScale) / uint64(read.mediaScale)
	var (
		offsets int64 = -1 // where co64's offsets are in out
		moovEnd int64
		sawFtyp bool
	)
	copyBox := func(h *mp4.ReadHandle) (any, error) { return nil, w.CopyBox(in, &h.BoxInfo) }
	container := func(h *mp4.ReadHandle) (any, error) {
		if _, err := w.StartBox(&h.BoxInfo); err != nil {
			return nil, err
		}
		if _, err := h.Expand(); err != nil {
			return nil, err
		}
		_, err := w.EndBox()
		return nil, err
	}
	// rewrite writes h's box as change leaves it.
	rewrite := func(h *mp4.ReadHandle, change func(mp4.IBox) error) (any, error) {
		box, _, err := h.ReadPayload()
		if err != nil {
			return nil, err
		}
		if err := change(box); err != nil {
			return nil, err
		}
		if _, err := w.StartBox(&mp4.BoxInfo{Type: h.BoxInfo.Type}); err != nil {
			return nil, err
		}
		if _, err := mp4.Marshal(w, box, h.BoxInfo.Context); err != nil {
			return nil, err
		}
		_, err = w.EndBox()
		return nil, err
	}
	_, err := mp4.ReadBoxStructure(in, func(h *mp4.ReadHandle) (any, error) {
		path, kind := h.Path, h.BoxInfo.Type
		if len(path) == 1 {
			switch kind {
			case mp4.BoxTypeFtyp():
				sawFtyp = true
				return copyBox(h)
			case mp4.BoxTypeMoov():
				if !sawFtyp {
					return nil, errors.New("the moov before the ftyp")
				}
				result, err := container(h)
				moovEnd, _ = w.Seek(0, io.SeekCurrent)
				return result, err
			}
			// moof, mdat and the rest: the samples follow in one mdat.
			return nil, nil
		}
		if len(path) >= 2 && path[len(path)-2] == mp4.BoxTypeStbl() {
			// The sample description is kept; the tables are made anew.
			if kind == mp4.BoxTypeStsd() {
				return copyBox(h)
			}
			return nil, nil
		}
		switch kind {
		case mp4.BoxTypeMvex():
			return nil, nil
		case mp4.BoxTypeTrak(), mp4.BoxTypeEdts(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf():
			return container(h)
		case mp4.BoxTypeMvhd():
			return rewrite(h, func(box mp4.IBox) error {
				mvhd, ok := box.(*mp4.Mvhd)
				if !ok {
					return errors.New("an unexpected mvhd")
				}
				mvhd.SetVersion(1)
				mvhd.CreationTimeV1, mvhd.ModificationTimeV1 = uint64(mvhd.CreationTimeV0)|mvhd.CreationTimeV1, uint64(mvhd.ModificationTimeV0)|mvhd.ModificationTimeV1
				mvhd.DurationV1 = movieDuration
				return nil
			})
		case mp4.BoxTypeTkhd():
			return rewrite(h, func(box mp4.IBox) error {
				tkhd, ok := box.(*mp4.Tkhd)
				if !ok {
					return errors.New("an unexpected tkhd")
				}
				tkhd.SetVersion(1)
				tkhd.CreationTimeV1, tkhd.ModificationTimeV1 = uint64(tkhd.CreationTimeV0)|tkhd.CreationTimeV1, uint64(tkhd.ModificationTimeV0)|tkhd.ModificationTimeV1
				tkhd.DurationV1 = movieDuration
				return nil
			})
		case mp4.BoxTypeMdhd():
			return rewrite(h, func(box mp4.IBox) error {
				mdhd, ok := box.(*mp4.Mdhd)
				if !ok {
					return errors.New("an unexpected mdhd")
				}
				mdhd.SetVersion(1)
				mdhd.CreationTimeV1, mdhd.ModificationTimeV1 = uint64(mdhd.CreationTimeV0)|mdhd.CreationTimeV1, uint64(mdhd.ModificationTimeV0)|mdhd.ModificationTimeV1
				mdhd.DurationV1 = mediaDuration
				return nil
			})
		case mp4.BoxTypeElst():
			// A fragmented file's edit may last 0, all there is: the plain
			// one's lasts the movie, less what it skips.
			return rewrite(h, func(box mp4.IBox) error {
				elst, ok := box.(*mp4.Elst)
				if !ok {
					return errors.New("an unexpected elst")
				}
				version := elst.GetVersion()
				elst.SetVersion(1)
				for i := range elst.Entries {
					entry := &elst.Entries[i]
					if version == 0 {
						entry.SegmentDurationV1, entry.MediaTimeV1 = uint64(entry.SegmentDurationV0), int64(entry.MediaTimeV0)
					}
					if entry.SegmentDurationV1 == 0 && entry.MediaTimeV1 >= 0 {
						skipped := uint64(entry.MediaTimeV1) * uint64(read.movieScale) / uint64(read.mediaScale)
						entry.SegmentDurationV1 = movieDuration - min(skipped, movieDuration)
					}
				}
				return nil
			})
		case mp4.BoxTypeStbl():
			if _, err := w.StartBox(&h.BoxInfo); err != nil {
				return nil, err
			}
			if _, err := h.Expand(); err != nil {
				return nil, err
			}
			at, err := writeSampleTables(w, read, h.BoxInfo.Context)
			if err != nil {
				return nil, err
			}
			offsets = at
			_, err = w.EndBox()
			return nil, err
		}
		return copyBox(h)
	})
	if err != nil {
		return fmt.Errorf("%w: %w", errProxyFlatten, err)
	}
	if moovEnd == 0 || offsets < 0 {
		return fmt.Errorf("%w: no sample table was written", errProxyFlatten)
	}
	return writeMdat(in, out, read, moovEnd, offsets, dataSize)
}

// writeSampleTables writes the stbl's tables but stsd for read's samples,
// a chunk each, and answers where in w the chunk offsets are, to be set
// once the mdat's place is known.
func writeSampleTables(w *mp4.Writer, read *fragmentedProxy, ctx mp4.Context) (int64, error) {
	stts := &mp4.Stts{}
	ctts := &mp4.Ctts{}
	stss := &mp4.Stss{}
	stsz := &mp4.Stsz{SampleCount: uint32(len(read.samples))}
	anyOffset := false
	for i, sample := range read.samples {
		if n := len(stts.Entries); n > 0 && stts.Entries[n-1].SampleDelta == sample.duration {
			stts.Entries[n-1].SampleCount++
		} else {
			stts.Entries = append(stts.Entries, mp4.SttsEntry{SampleCount: 1, SampleDelta: sample.duration})
		}
		entry := mp4.CttsEntry{SampleCount: 1}
		if read.signed {
			entry.SampleOffsetV1 = int32(sample.offsetTime)
		} else {
			entry.SampleOffsetV0 = uint32(sample.offsetTime)
		}
		if n := len(ctts.Entries); n > 0 && ctts.Entries[n-1].SampleOffsetV0 == entry.SampleOffsetV0 &&
			ctts.Entries[n-1].SampleOffsetV1 == entry.SampleOffsetV1 {
			ctts.Entries[n-1].SampleCount++
		} else {
			ctts.Entries = append(ctts.Entries, entry)
		}
		if sample.offsetTime != 0 {
			anyOffset = true
		}
		if sample.sync {
			stss.SampleNumber = append(stss.SampleNumber, uint32(i+1))
		}
		if sample.size > math.MaxUint32 {
			return 0, errors.New("a sample too large")
		}
		stsz.EntrySize = append(stsz.EntrySize, uint32(sample.size))
	}
	stts.EntryCount = uint32(len(stts.Entries))
	ctts.EntryCount = uint32(len(ctts.Entries))
	if read.signed {
		ctts.SetVersion(1)
	}
	stss.EntryCount = uint32(len(stss.SampleNumber))
	stsc := &mp4.Stsc{EntryCount: 1, Entries: []mp4.StscEntry{{FirstChunk: 1, SamplesPerChunk: 1, SampleDescriptionIndex: 1}}}
	co64 := &mp4.Co64{EntryCount: uint32(len(read.samples)), ChunkOffset: make([]uint64, len(read.samples))}
	write := func(box mp4.IBox) (int64, error) {
		if _, err := w.StartBox(&mp4.BoxInfo{Type: box.GetType()}); err != nil {
			return 0, err
		}
		at, err := w.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, err
		}
		if _, err := mp4.Marshal(w, box, ctx); err != nil {
			return 0, err
		}
		_, err = w.EndBox()
		return at, err
	}
	boxes := []mp4.IBox{stts}
	if anyOffset {
		boxes = append(boxes, ctts)
	}
	// Every sample a keyframe needs no stss.
	if len(stss.SampleNumber) < len(read.samples) {
		boxes = append(boxes, stss)
	}
	boxes = append(boxes, stsc, stsz)
	for _, box := range boxes {
		if _, err := write(box); err != nil {
			return 0, err
		}
	}
	at, err := write(co64)
	// The offsets follow co64's version, flags and count.
	return at + 8, err
}

// writeMdat writes read's samples from in into one mdat after the moov,
// which ends at moovEnd in out, and sets the chunk offsets at offsets.
func writeMdat(in io.ReadSeeker, out io.WriteSeeker, read *fragmentedProxy, moovEnd, offsets int64, size uint64) error {
	header := mp4.BoxInfo{Type: mp4.BoxTypeMdat(), HeaderSize: 8, Size: 8 + size}
	if 8+size > math.MaxUint32 {
		header.HeaderSize, header.Size, header.ExtendToEOF = 16, 16+size, false
	}
	if _, err := out.Seek(moovEnd, io.SeekStart); err != nil {
		return err
	}
	if _, err := out.Write(mp4.EncodeBoxInfo(&header)); err != nil {
		return err
	}
	data := uint64(moovEnd) + header.HeaderSize
	chunks := make([]byte, 8*len(read.samples))
	at := data
	for i, sample := range read.samples {
		binary.BigEndian.PutUint64(chunks[8*i:], at)
		at += sample.size
		if _, err := in.Seek(int64(sample.offset), io.SeekStart); err != nil {
			return err
		}
		if _, err := io.CopyN(out, in, int64(sample.size)); err != nil {
			return fmt.Errorf("%w: %w", errProxyFlatten, err)
		}
	}
	if _, err := out.Seek(offsets, io.SeekStart); err != nil {
		return err
	}
	_, err := out.Write(chunks)
	return err
}

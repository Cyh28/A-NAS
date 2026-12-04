package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/zhongwater123/A-NAS/internal/photos"
	"github.com/zhongwater123/A-NAS/internal/videocut/db"
)

// Venus's analysis while uploading (docs/architecture/venus-generate.md, J2):
// each video's analysis starts as it is given (AddVenusAsset), and the sweep
// reads from the photo library where it stands and keeps that on the file,
// so that 分析 N/M moves before the last video arrives (PRD M5-1) and the
// job's analysis step only waits for the videos still running. A failed
// analysis is asked for once again; failing again, the video is skipped, as
// one gone from the library or put in its trash is (docs/specs/venus.md, 分析).

// Where a Venus video's analysis ended.
const (
	venusAnalysisDone    = "done"
	venusAnalysisSkipped = "skipped"
)

// advanceVenusAnalysis reads the analysis of every video still running in a
// project uploading, interrupted, queued or generating, project by project.
func (s *Store) advanceVenusAnalysis(ctx context.Context) error {
	files, err := s.db.VenusAnalysing(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for start := 0; start < len(files); {
		end := start + 1
		for end < len(files) && files[end].ProjectID == files[start].ProjectID {
			end++
		}
		if err := s.advanceProjectAnalysis(ctx, files[start:end]); err != nil {
			errs = append(errs, fmt.Errorf("project %s: %w", files[start].ProjectID, err))
		}
		start = end
	}
	return errors.Join(errs...)
}

// advanceProjectAnalysis reads the analysis of one project's running videos:
// done once every stage is, skipped once gone, in the trash, of another
// content, or failed after it was asked for again. A stage the photo library
// has not queued is asked for, as AddVenusAsset's own asking may have
// failed. One whose local model is missing stays running: the job's analysis
// step fails the project for it (service_down).
func (s *Store) advanceProjectAnalysis(ctx context.Context, files []db.VenusAnalysingFile) error {
	grantID := files[0].GrantID
	ids := make([]string, len(files))
	for i, file := range files {
		ids[i] = file.AssetID
	}
	looked, err := s.lookupAssets(ctx, grantID, ids)
	if err != nil {
		return err
	}
	about := make(map[string]photos.GrantedAsset, len(looked))
	for _, asset := range looked {
		about[asset.AssetID] = asset
	}
	var again []db.VenusAnalysingFile
	var unasked []string
	for _, file := range files {
		asset, ok := about[file.AssetID]
		ending := ""
		switch states := allStages(asset); {
		case !ok || asset.Status != photos.GrantAvailable || file.ObjectID != "" && asset.ObjectID != file.ObjectID:
			ending = venusAnalysisSkipped
		case allDone(states...):
			ending = venusAnalysisDone
		case slices.Contains(states, photos.AnalysisFailed) && file.Retried:
			ending = venusAnalysisSkipped
		case slices.Contains(states, photos.AnalysisFailed):
			again = append(again, file)
		case slices.Contains(states, photos.AnalysisNone):
			unasked = append(unasked, file.AssetID)
		}
		if ending == "" {
			continue
		}
		if err := s.db.EndVenusAnalysis(ctx, file.ProjectID, file.FileID, ending, s.now()); err != nil {
			return err
		}
	}
	var errs []error
	if len(again) > 0 {
		retry := make([]string, len(again))
		for i, file := range again {
			retry[i] = file.AssetID
		}
		if err := s.analyzeAssets(ctx, grantID, retry, true); err != nil {
			errs = append(errs, err)
		} else {
			for _, file := range again {
				if err := s.db.MarkVenusAnalysisRetried(ctx, file.ProjectID, file.FileID); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	if len(unasked) > 0 {
		errs = append(errs, s.analyzeAssets(ctx, grantID, unasked, false))
	}
	return errors.Join(errs...)
}

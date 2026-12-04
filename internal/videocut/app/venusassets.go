package app

import (
	"context"
	"errors"

	"github.com/zhongwater123/A-NAS/internal/videocut/db"
	"github.com/zhongwater123/A-NAS/internal/videocut/domain"
)

// Venus's uploads (docs/architecture/venus-start-prepare.md, 开始生成后用
// tus 把原片传进相册): once 开始生成 is asked for, the browser uploads the
// selected files to the member's photo library and gives each video to the
// project. A project holds one photo grant (ADR 0038): registered with the
// member's session as its first video arrives, and added to with each, so
// that it names only the videos the project was given. Deleting the
// project revokes it; the videos stay in the library.

// venusAnalysisRunning is a video's analysis once it was given.
const venusAnalysisRunning = "running"

// MaxVenusAssetID bounds a video's id (POST .../assets).
const MaxVenusAssetID = 64

// AddVenusAsset gives owner's project id the video assetID uploaded from its
// file fileID, while uploading or upload_interrupted: interrupted, the video
// is kept and the state waits for ResumeVenus. Once every selected file's
// video arrived while uploading, the project is queued or generating. The
// same requestKey again answers the same video. It counts as a 报到.
func (s *Store) AddVenusAsset(ctx context.Context, owner, session, id, requestKey, assetID, fileID string) (domain.VenusAsset, error) {
	if !printable(requestKey, MaxRequestKey) || !printable(assetID, MaxVenusAssetID) || fileID == "" {
		return domain.VenusAsset{}, domain.ErrInvalid
	}
	if id == VenusSampleID {
		return domain.VenusAsset{}, domain.ErrSampleReadOnly
	}
	unlock, err := s.members.Lock(ctx, owner)
	if err != nil {
		return domain.VenusAsset{}, err
	}
	defer unlock()
	project, err := s.readVenus(ctx, s.db, owner, id)
	if err != nil {
		return domain.VenusAsset{}, err
	}
	request := "asset:" + fileID + ":" + assetID
	switch made, projectID, err := s.db.VenusRequest(ctx, owner, requestKey); {
	case err == nil && made == request && projectID == id:
		if file, err := project.file(fileID); err == nil && file.AssetID == assetID {
			return venusAsset(*file), nil
		}
		return domain.VenusAsset{}, domain.ErrConflict
	case err == nil:
		return domain.VenusAsset{}, domain.ErrConflict
	case !errors.Is(err, db.ErrNotFound):
		return domain.VenusAsset{}, err
	}
	if err := project.in(domain.VenusUploading, domain.VenusUploadInterrupted); err != nil {
		return domain.VenusAsset{}, err
	}
	file, err := project.file(fileID)
	if err != nil || !file.Selected || file.ReadFailed {
		return domain.VenusAsset{}, domain.ErrInvalid
	}
	// A file has one video: the same again, as from another tab, is the one
	// given, and still a 报到; another is a conflict, and the grant takes
	// nothing more.
	if file.AssetID == assetID {
		// Uploading or interrupted here, never importing: it cannot have lapsed.
		now := s.now()
		if err := s.db.ReportVenus(ctx, owner, id, now, now.Add(-VenusReportTimeout)); err != nil {
			return domain.VenusAsset{}, err
		}
		return venusAsset(*file), nil
	} else if file.AssetID != "" {
		return domain.VenusAsset{}, domain.ErrConflict
	}
	// The member's session registers the grant: the photo library checks
	// that the video is theirs to give.
	grant, err := s.grants.Register(ctx, session, id, []string{assetID})
	if err != nil {
		return domain.VenusAsset{}, domain.GrantError(err)
	}
	// The project holds its grant from the first registration on, so that
	// deleting it revokes the grant even if no video was given yet.
	if project.row.GrantID != grant.ID {
		if err := s.db.SetVenusGrant(ctx, id, grant.ID); err != nil {
			return domain.VenusAsset{}, err
		}
	}
	looked, err := s.grants.Lookup(ctx, grant.ID, []string{assetID})
	if err != nil {
		return domain.VenusAsset{}, domain.GrantError(err)
	}
	if len(looked) != 1 || !grantAvailable(looked[0]) {
		// It left the member's sight after the grant took it: the grant
		// names only the videos given (#709 D10), unless another file has it.
		if !project.holds(assetID) {
			if err := s.grants.Remove(ctx, grant.ID, []string{assetID}); err != nil {
				s.logger.WarnContext(ctx, "taking a refused video out of a Venus project's grant failed", "project", id, "error", err)
			}
		}
		return domain.VenusAsset{}, domain.ErrAssetsRefused
	}
	var answer domain.VenusAsset
	err = s.db.Update(ctx, func(tx *db.Tx) error {
		project, err := s.readVenus(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if err := project.in(domain.VenusUploading, domain.VenusUploadInterrupted); err != nil {
			return err
		}
		now := s.now()
		file, err := project.file(fileID)
		if err != nil {
			return err
		}
		file.AssetID, file.AssetAdded, file.Analysis = assetID, now, venusAnalysisRunning
		asset := looked[0]
		if asset.Duration > 0 {
			file.Duration = &asset.Duration
		}
		if asset.Width > 0 && asset.Height > 0 {
			file.Width, file.Height = &asset.Width, &asset.Height
		}
		project.row.GrantID = grant.ID
		// A 报到; updatedAt stays: the upload is the server's progress, not
		// the member's change (#770).
		project.row.Reported = now
		if err := s.arrived(ctx, tx, project); err != nil {
			return err
		}
		if err := tx.AddVenusRequest(ctx, owner, requestKey, request, id); err != nil {
			return err
		}
		answer = venusAsset(*file)
		if asset.TakenAt != nil {
			taken := *asset.TakenAt
			answer.TakenAt = &taken
		}
		return s.keepVenus(ctx, tx, project)
	})
	if err != nil {
		return domain.VenusAsset{}, err
	}
	// Analysing starts now; the generating that waits for it asks again.
	if err := s.grants.Analyze(ctx, grant.ID, []string{assetID}, false); err != nil {
		s.logger.WarnContext(ctx, "asking for a Venus video's analysis failed", "project", id, "error", err)
	}
	return answer, nil
}

// ResumeVenus takes owner's interrupted project id back to uploading, or
// on to queued or generating when every selected file's video arrived
// meanwhile. It counts as a 报到.
func (s *Store) ResumeVenus(ctx context.Context, owner, id string) (domain.VenusProject, error) {
	return s.changeVenus(ctx, owner, id, true, func(tx *db.Tx, project *venusProject) error {
		if err := project.in(domain.VenusUploadInterrupted); err != nil {
			return err
		}
		project.row.State = string(domain.VenusUploading)
		return s.arrived(ctx, tx, project)
	})
}

// arrived moves an uploading project whose selected files' videos have all
// arrived on: generating, or queued while another project is, any member's:
// the NAS makes one film at a time (两个作品同时开始生成时上传都进行、生成排队;
// #709 D13, 2026-12-03 user decision).
func (s *Store) arrived(ctx context.Context, tx *db.Tx, project *venusProject) error {
	if project.state() != domain.VenusUploading {
		return nil
	}
	for _, file := range project.files {
		if file.Selected && !file.ReadFailed && file.AssetID == "" {
			return nil
		}
	}
	busy, err := tx.VenusGenerating(ctx, project.row.ID)
	if err != nil {
		return err
	}
	project.row.State = string(domain.VenusGenerating)
	if busy {
		project.row.State = string(domain.VenusQueued)
	}
	return nil
}

// startQueued is 让位: once no project is generating, the one queued
// longest, any member's, is (上一条完成后自动开始). A generating project
// that is deleted calls it now; one that fails or is made calls it once
// generating does those (M5). The sweep calls it too, so a place left
// some other way is not kept forever.
func startQueued(ctx context.Context, tx *db.Tx) error {
	_, err := tx.StartQueuedVenus(ctx)
	return err
}

// holds reports whether one of the project's files was given assetID.
func (p *venusProject) holds(assetID string) bool {
	for _, file := range p.files {
		if file.AssetID == assetID {
			return true
		}
	}
	return false
}

func venusAsset(file db.VenusFileRow) domain.VenusAsset {
	return domain.VenusAsset{AssetID: file.AssetID, FileID: file.ID, Analysis: file.Analysis,
		Duration: file.Duration, Width: file.Width, Height: file.Height, AddedAt: file.AssetAdded}
}

package photos_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zhongwater123/A-NAS/internal/photos"
)

const modified = int64(1764565200123)

// sendUpload opens a resumable upload of content and sends it in parts of
// at most part bytes, then waits for its import.
func sendUpload(t *testing.T, service *photos.Service, p photos.Principal, request photos.UploadRequest, content []byte, part int) photos.UploadStatus {
	t.Helper()
	ctx := context.Background()
	request.Size = int64(len(content))
	id, err := service.BeginUpload(ctx, p, request)
	if err != nil {
		t.Fatalf("BeginUpload() error = %v", err)
	}
	for offset := 0; offset < len(content); offset += part {
		end := min(offset+part, len(content))
		written, err := service.WriteUpload(ctx, p, id, int64(offset), bytes.NewReader(content[offset:end]))
		if err != nil || written != int64(end-offset) {
			t.Fatalf("WriteUpload(%d) = %d, %v", offset, written, err)
		}
	}
	if err := service.FinishUpload(ctx, p, id); err != nil {
		t.Fatalf("FinishUpload() error = %v", err)
	}
	service.WaitUploads()
	status, err := service.UploadStatus(ctx, p, id)
	if err != nil {
		t.Fatalf("UploadStatus() error = %v", err)
	}
	return status
}

func TestResumableUploadImportsWhatArrivedInParts(t *testing.T) {
	ctx := context.Background()
	service, _, root := newService(t)
	private, _ := libraries(t, service, alice)
	content := pngBytes(t, 0x21)
	request := photos.UploadRequest{LibraryID: private.ID, Name: "a.png", Size: int64(len(content)), ModifiedMS: modified}

	id, err := service.BeginUpload(ctx, alice, request)
	if err != nil {
		t.Fatalf("BeginUpload() error = %v", err)
	}
	half := len(content) / 2
	if _, err := service.WriteUpload(ctx, alice, id, 0, bytes.NewReader(content[:half])); err != nil {
		t.Fatalf("first part: %v", err)
	}
	status, err := service.UploadStatus(ctx, alice, id)
	if err != nil || status.State != photos.UploadReceiving || status.Offset != int64(half) || status.Size != int64(len(content)) {
		t.Fatalf("after the first part: %+v, %v", status, err)
	}
	// A part that does not start where the upload ends is refused whole.
	if _, err := service.WriteUpload(ctx, alice, id, 1, bytes.NewReader(content[1:])); !errors.Is(err, photos.ErrUploadOffset) {
		t.Fatalf("misplaced part error = %v, want ErrUploadOffset", err)
	}
	// Finishing before every byte arrived is refused too.
	if err := service.FinishUpload(ctx, alice, id); !errors.Is(err, photos.ErrUploadOffset) {
		t.Fatalf("early FinishUpload() error = %v", err)
	}
	if _, err := service.WriteUpload(ctx, alice, id, int64(half), bytes.NewReader(content[half:])); err != nil {
		t.Fatalf("second part: %v", err)
	}
	if err := service.FinishUpload(ctx, alice, id); err != nil {
		t.Fatalf("FinishUpload() error = %v", err)
	}
	// A browser that missed the answer finishes again; nothing changes.
	if err := service.FinishUpload(ctx, alice, id); err != nil {
		t.Fatalf("second FinishUpload() error = %v", err)
	}
	service.WaitUploads()
	status, err = service.UploadStatus(ctx, alice, id)
	if err != nil || status.State != photos.UploadDone || status.AssetID == "" || status.Reused || status.Asset == nil ||
		status.Asset.Name != "a.png" || status.Offset != int64(len(content)) {
		t.Fatalf("done: %+v, %v", status, err)
	}
	if _, err := service.WriteUpload(ctx, alice, id, int64(len(content)), bytes.NewReader(nil)); !errors.Is(err, photos.ErrUploadState) {
		t.Fatalf("part after the import error = %v", err)
	}

	original, err := service.Open(ctx, alice, status.AssetID)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	stored, _ := io.ReadAll(original.Reader)
	_ = original.Reader.Close()
	if sha256.Sum256(stored) != sha256.Sum256(content) {
		t.Fatal("the stored original differs from what was sent")
	}
	for _, dir := range []string{"uploads", "staging"} {
		if entries, _ := os.ReadDir(filepath.Join(root, dir)); len(entries) != 0 {
			t.Fatalf("%s left %d files", dir, len(entries))
		}
	}

	// The asset is found again by its name, size and modification time.
	matches, err := service.MatchAssets(ctx, alice, private.ID, []photos.FileKey{
		{Name: "a.png", Size: int64(len(content)), ModifiedMS: modified},
		{Name: "a.png", Size: int64(len(content)), ModifiedMS: modified + 1},
		{Name: "a.png", Size: int64(len(content)) + 1, ModifiedMS: modified},
		{Name: "b.png", Size: int64(len(content)), ModifiedMS: modified},
		{Name: "a.png", Size: int64(len(content))},
	})
	if err != nil || len(matches) != 5 || matches[0] != status.AssetID || matches[1]+matches[2]+matches[3]+matches[4] != "" {
		t.Fatalf("MatchAssets() = %q, %v", matches, err)
	}
	// Bob cannot see Alice's private library; a trashed asset no longer
	// matches.
	if _, err := service.MatchAssets(ctx, bob, private.ID, []photos.FileKey{{Name: "a.png"}}); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("MatchAssets(bob) error = %v", err)
	}
	if _, err := service.Trash(ctx, alice, status.AssetID); err != nil {
		t.Fatalf("Trash() error = %v", err)
	}
	if matches, err := service.MatchAssets(ctx, alice, private.ID, []photos.FileKey{{Name: "a.png", Size: int64(len(content)), ModifiedMS: modified}}); err != nil || matches[0] != "" {
		t.Fatalf("MatchAssets() after trashing = %q, %v", matches, err)
	}
	if _, err := service.MatchAssets(ctx, alice, private.ID, make([]photos.FileKey, photos.MaxAssetMatches+1)); !errors.Is(err, photos.ErrTooManyMatches) {
		t.Fatalf("MatchAssets() of too many error = %v", err)
	}
}

func TestResumableUploadReusesTheSameBytesOnlyWhenAsked(t *testing.T) {
	service, _, _ := newService(t)
	private, shared := libraries(t, service, alice)
	content := pngBytes(t, 0x42)
	existing := importPhoto(t, service, alice, private.ID, "", "first.png", content)

	reused := sendUpload(t, service, alice, photos.UploadRequest{LibraryID: private.ID, Name: "again.png", ModifiedMS: modified, Reuse: true}, content, 7)
	if reused.State != photos.UploadDone || !reused.Reused || reused.AssetID != existing.ID {
		t.Fatalf("with reuse: %+v, want %s", reused, existing.ID)
	}
	// Without reuse an identical original is a duplicate, as any upload.
	duplicate := sendUpload(t, service, alice, photos.UploadRequest{LibraryID: private.ID, Name: "again.png", ModifiedMS: modified}, content, 1<<20)
	if duplicate.State != photos.UploadDone || duplicate.Reused || duplicate.AssetID == existing.ID || duplicate.AssetID == "" {
		t.Fatalf("without reuse: %+v", duplicate)
	}
	// Reuse looks in the target library only.
	other := sendUpload(t, service, alice, photos.UploadRequest{LibraryID: shared.ID, Name: "again.png", Reuse: true}, content, 1<<20)
	if other.Reused || other.AssetID == existing.ID {
		t.Fatalf("another library reused %+v", other)
	}
}

func TestResumableUploadBelongsToItsUploader(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newService(t)
	private, shared := libraries(t, service, alice)
	content := pngBytes(t, 0x10)
	id, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: shared.ID, Name: "s.png", Size: int64(len(content))})
	if err != nil {
		t.Fatalf("BeginUpload() error = %v", err)
	}
	if _, err := service.UploadStatus(ctx, bob, id); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("UploadStatus(bob) error = %v", err)
	}
	if _, err := service.WriteUpload(ctx, bob, id, 0, bytes.NewReader(content)); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("WriteUpload(bob) error = %v", err)
	}
	if err := service.FinishUpload(ctx, bob, id); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("FinishUpload(bob) error = %v", err)
	}
	if err := service.CancelUpload(ctx, bob, id); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("CancelUpload(bob) error = %v", err)
	}
	assistant := photos.Principal{UserID: alice.UserID, Assistant: true}
	if _, err := service.UploadStatus(ctx, assistant, id); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("UploadStatus(assistant) error = %v", err)
	}
	if _, err := service.BeginUpload(ctx, assistant, photos.UploadRequest{LibraryID: private.ID, Name: "a.png"}); !errors.Is(err, photos.ErrForbidden) {
		t.Fatalf("BeginUpload(assistant) error = %v", err)
	}
	if _, err := service.BeginUpload(ctx, bob, photos.UploadRequest{LibraryID: private.ID, Name: "a.png"}); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("BeginUpload(bob, alice's library) error = %v", err)
	}
}

func TestResumableUploadLimitsFailuresAndCancellation(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	root := filepath.Join(t.TempDir(), "photos")
	service, err := photos.Open(root, photos.Options{Now: c.Now, DisableCapacityReserve: true, MaxImportBytes: 64, MaxVideoBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Close() })
	private, _ := libraries(t, service, alice)

	if _, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: private.ID, Name: "big.mp4", Size: 1025}); !errors.Is(err, photos.ErrTooLarge) {
		t.Fatalf("BeginUpload() past the video limit error = %v", err)
	}
	if _, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: private.ID, Name: "../a.png", Size: 1}); !errors.Is(err, photos.ErrInvalidName) {
		t.Fatalf("BeginUpload() with a bad name error = %v", err)
	}
	// What is not a photo or a video fails in the import, with the code a
	// single-request upload answers.
	failed := sendUpload(t, service, alice, photos.UploadRequest{LibraryID: private.ID, Name: "notes.png"}, []byte("plain text, not a picture"), 5)
	if failed.State != photos.UploadFailed || failed.Error == nil || failed.Error.Code != "unsupported_media_type" || failed.AssetID != "" {
		t.Fatalf("unsupported upload: %+v", failed)
	}
	// A photo past its own limit fails once its type is known.
	tooLarge := sendUpload(t, service, alice, photos.UploadRequest{LibraryID: private.ID, Name: "large.png"}, append(pngBytes(t, 1), make([]byte, 64)...), 1024)
	if tooLarge.State != photos.UploadFailed || tooLarge.Error.Code != "too_large" {
		t.Fatalf("photo past its limit: %+v", tooLarge)
	}

	id, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: private.ID, Name: "c.png", Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.WriteUpload(ctx, alice, id, 0, bytes.NewReader([]byte("12345"))); err != nil {
		t.Fatal(err)
	}
	if err := service.CancelUpload(ctx, alice, id); err != nil {
		t.Fatalf("CancelUpload() error = %v", err)
	}
	if _, err := service.UploadStatus(ctx, alice, id); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("UploadStatus() after cancel error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "uploads", id+".part")); !os.IsNotExist(err) {
		t.Fatalf("canceled upload kept its bytes: %v", err)
	}
}

func TestResumableUploadsExpireAndSurviveRestarts(t *testing.T) {
	ctx := context.Background()
	c := newClock()
	root := filepath.Join(t.TempDir(), "photos")
	service, err := photos.Open(root, photos.Options{Now: c.Now, DisableCapacityReserve: true})
	if err != nil {
		t.Fatal(err)
	}
	private, _ := libraries(t, service, alice)
	content := pngBytes(t, 0x33)
	waiting, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: private.ID, Name: "w.png", Size: int64(len(content))})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.WriteUpload(ctx, alice, waiting, 0, bytes.NewReader(content[:10])); err != nil {
		t.Fatal(err)
	}
	cut, err := service.BeginUpload(ctx, alice, photos.UploadRequest{LibraryID: private.ID, Name: "x.png", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	// A stop during this one's import leaves it importing.
	if err := service.SetUploadState(ctx, cut, photos.UploadImporting); err != nil {
		t.Fatal(err)
	}
	// Reconciliation after a restart leaves the waiting upload's bytes.
	_ = service.Close()
	service = openService(t, root, c.Now)
	if _, err := service.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := service.UploadStatus(ctx, alice, waiting)
	if err != nil || status.State != photos.UploadReceiving || status.Offset != 10 {
		t.Fatalf("waiting upload after a restart: %+v, %v", status, err)
	}
	if status, err := service.UploadStatus(ctx, alice, cut); err != nil || status.State != photos.UploadFailed || status.Error.Code != "interrupted" {
		t.Fatalf("interrupted import after a restart: %+v, %v", status, err)
	}

	// A part file no upload owns goes at the next expiry; an upload no part
	// arrived for in a day goes after it.
	orphan := filepath.Join(root, "uploads", "orphan.part")
	if err := os.WriteFile(orphan, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if expired, err := service.ExpireUploads(ctx); err != nil || expired != 0 {
		t.Fatalf("ExpireUploads() = %d, %v", expired, err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("orphan part file kept: %v", err)
	}
	c.Advance(25 * time.Hour)
	if expired, err := service.ExpireUploads(ctx); err != nil || expired != 1 {
		t.Fatalf("ExpireUploads() a day later = %d, %v", expired, err)
	}
	if _, err := service.UploadStatus(ctx, alice, waiting); !errors.Is(err, photos.ErrNotFound) {
		t.Fatalf("expired upload error = %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, "uploads")); len(entries) != 0 {
		t.Fatalf("expired upload left %d files", len(entries))
	}
	c.Advance(7 * 24 * time.Hour)
	if expired, err := service.ExpireUploads(ctx); err != nil || expired != 1 {
		t.Fatalf("ExpireUploads() of the failed result = %d, %v", expired, err)
	}
}

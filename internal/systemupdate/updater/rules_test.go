package updater

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The tests in this file each hold one check of the update service that could
// be taken out on 2026-11-30 with every test still passing.

// answer is what a host command says and how it ends.
type answer struct {
	output string
	err    error
}

// answering answers the commands whose line starts with a key of answers,
// and passes every other one on to the fake host. A line is the command's
// base name and its arguments, as the fake hosts record them.
type answering struct {
	Commands
	answers map[string]answer
}

func (h answering) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{filepath.Base(name)}, args...), " ")
	for prefix, reply := range h.answers {
		if strings.HasPrefix(line, prefix) {
			return []byte(reply.output), reply.err
		}
	}
	return h.Commands.Run(ctx, name, args...)
}

var errExit = errors.New("exit status 1")

// rewriteRelease changes release sequence's file in dir and writes the
// product directory's SHA256SUMS anew, as scripts/build-image.sh signs what
// it publishes: the file still matches its sum.
func rewriteRelease(t *testing.T, dir, sequence string, change func(*release)) {
	t.Helper()
	product := filepath.Join(dir, "product")
	name := filepath.Join(product, releaseFileName(sequence))
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var r release
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	change(&r)
	if data, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	writeFile(t, name, string(data))
	entries, err := os.ReadDir(product)
	if err != nil {
		t.Fatal(err)
	}
	var sums strings.Builder
	for _, entry := range entries {
		if name := entry.Name(); name != "SHA256SUMS" && name != "SHA256SUMS.gpg" {
			got, err := os.ReadFile(filepath.Join(product, name))
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(got), name)
		}
	}
	writeFile(t, filepath.Join(product, "SHA256SUMS"), sums.String())
}

// fromNetwork makes the device download its update files from dir.
func fromNetwork(t *testing.T, s *ImageService, dir string) {
	t.Helper()
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(server.Close)
	s.Source, s.Staging = func() (string, error) { return server.URL, nil }, ""
}

// tooFull is a system disk with less free than the margin an update leaves.
func tooFull(string) (int64, error) { return 1 << 30, nil }

func gone(t *testing.T, name string) {
	t.Helper()
	if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s is there: %v", name, err)
	}
}

// --- The image device.

func TestImagePushTheSystemDiskHasNoRoomForIsNotTaken(t *testing.T) {
	s, _ := newImageService(t)
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	s.FreeBytes = func(path string) (int64, error) {
		if path != filepath.Dir(s.Updates) {
			t.Errorf("checked space on %s, want the file system holding %s", path, s.Updates)
		}
		return tooFull(path)
	}
	state := runImage(t, s, RequestCheck, "owner")
	if state.Phase != PhaseCheckFailed || state.Problem == nil || state.Problem.Code != ProblemDiskSpace || state.Candidate != "" {
		t.Fatalf("state = %+v, want the push held for space", state)
	}
	gone(t, filepath.Join(s.Updates, "product", productFile("1002")))
}

// The list is checked where it was downloaded to, before it takes the place
// of the one the device has: a later run reads only a list the key accepted.
func TestImageDownloadedListTheKeyRefusesDoesNotReplaceTheOneTheDeviceHas(t *testing.T) {
	s, host := newImageService(t)
	published := t.TempDir()
	publish(t, published, "1002", "1.0.2", "1001", nil)
	fromNetwork(t, s, published)
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseAvailable {
		t.Fatalf("check: %+v", state)
	}
	list := filepath.Join(s.Updates, "product", "SHA256SUMS")
	accepted, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	// The source now has another list, which the key refuses.
	publish(t, published, "1003", "1.0.3", "1001", nil)
	host.badSignature = true
	state := runImage(t, s, RequestCheck, "owner")
	if state.Phase != PhaseCheckFailed || state.Problem == nil || state.Problem.Code != ProblemSignature {
		t.Fatalf("state = %+v, want the signature refused", state)
	}
	if kept, err := os.ReadFile(list); err != nil || string(kept) != string(accepted) {
		t.Fatalf("the list the key refused replaced the one it had accepted (%v):\n%s", err, kept)
	}
}

// Several refusals of a release file share the problem's code, so the detail
// is checked too: without the check each of these files fails later, for
// another reason, or is taken.
func TestImageReleaseFileThatNamesNoReleaseOrAnotherArchitectureIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*release)
		detail string
	}{
		{"another sequence than its name", func(r *release) { r.Sequence = "1009" }, "names no release"},
		{"no version", func(r *release) { r.Version = "" }, "names no release"},
		{"no base", func(r *release) { r.Base = "" }, "names no release"},
		{"another architecture", func(r *release) { r.Architecture = "riscv64" }, "is for riscv64, not " + systemdArchitecture()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newImageService(t)
			publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
			rewriteRelease(t, s.Staging, "1002", tc.change)
			state := runImage(t, s, RequestCheck, "owner")
			if state.Phase != PhaseCheckFailed || state.Problem == nil || state.Problem.Code != ProblemStaging ||
				!strings.Contains(state.Problem.Detail, tc.detail) || state.Candidate != "" {
				t.Fatalf("state = %+v, problem = %+v; want the release file refused: %s", state, state.Problem, tc.detail)
			}
		})
	}
}

// A release file that does not list a file it needs is refused at the check.
// Without that, a push is blamed for lacking the file, and a download offers
// an install that cannot place it.
func TestImageReleaseFileThatDoesNotListAFileItNeedsIsRefused(t *testing.T) {
	for _, tc := range []struct {
		name    string
		network bool
	}{{"pushed", false}, {"downloaded", true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newImageService(t)
			published := s.Staging
			if tc.network {
				published = t.TempDir()
				fromNetwork(t, s, published)
			}
			publish(t, published, "1002", "1.0.2", "1001", nil)
			rewriteRelease(t, published, "1002", func(r *release) { delete(r.Files, r.productPath()) })
			state := runImage(t, s, RequestCheck, "owner")
			want := releaseFileName("1002") + " does not list product/" + productFile("1002")
			if state.Phase != PhaseCheckFailed || state.Problem == nil || state.Problem.Code != ProblemStaging ||
				state.Problem.Detail != want || state.Candidate != "" {
				t.Fatalf("state = %+v, problem = %+v; want %q", state, state.Problem, want)
			}
		})
	}
}

func TestImageDiskSpaceStopsADownload(t *testing.T) {
	s, _ := newImageService(t)
	published := t.TempDir()
	publish(t, published, "1002", "1.0.2", "1001", nil)
	fromNetwork(t, s, published)
	s.FreeBytes = tooFull
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseAvailable {
		t.Fatalf("check: %+v", state)
	}
	state := runImage(t, s, RequestDownload, "owner")
	if state.Phase != PhaseAvailable || state.Problem == nil || state.Problem.Code != ProblemDiskSpace {
		t.Fatalf("state = %+v, want the download held for space", state)
	}
	gone(t, filepath.Join(s.Updates, "product", productFile("1002")))
	gone(t, filepath.Join(s.Updates, "product", productFile("1002")+".partial"))
}

// A source that ends a file before its size leaves the part for the next
// try, and says how far it came. Without that check the part would be taken
// for the file, fail its sum and be discarded.
func TestImageDownloadTheSourceEndsEarlyKeepsItsPartForTheNextTry(t *testing.T) {
	s, _ := newImageService(t)
	published := t.TempDir()
	publish(t, published, "1002", "1.0.2", "1001", nil)
	fromNetwork(t, s, published)
	runImage(t, s, RequestCheck, "owner")
	source := filepath.Join(published, "product", productFile("1002"))
	target := filepath.Join(s.Updates, "product", productFile("1002"))
	writeFile(t, source, "prod")
	state := runImage(t, s, RequestDownload, "owner")
	if state.Phase != PhaseAvailable || state.Problem == nil || state.Problem.Code != ProblemDownload ||
		!strings.Contains(state.Problem.Detail, "got 4 of 12 bytes") {
		t.Fatalf("state = %+v, problem = %+v; want a download that ended early", state, state.Problem)
	}
	gone(t, target)
	if part, err := os.ReadFile(target + ".partial"); err != nil || string(part) != "prod" {
		t.Fatalf("the part downloaded = %q, %v; want it kept", part, err)
	}
	// The source has the whole file again: the download goes on from the part.
	writeFile(t, source, "product 1002")
	if state = runImage(t, s, RequestDownload, "owner"); state.Phase != PhaseReady || state.Problem != nil {
		t.Fatalf("the next try = %+v", state)
	}
	if got, _ := os.ReadFile(target); string(got) != "product 1002" {
		t.Fatalf("the download holds %q", got)
	}
}

func TestImageDiskSpaceStopsAnInstall(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", map[string]string{"model": "1002"})
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	s.FreeBytes = tooFull
	state := runImage(t, s, RequestInstall, "owner")
	if state.Phase != PhaseReady || state.Problem == nil || state.Problem.Code != ProblemDiskSpace ||
		state.Current != "1.0.1" || state.Target != "" || len(state.Records) != 0 {
		t.Fatalf("state = %+v, want the install held for space", state)
	}
	gone(t, filepath.Join(s.Sysext, productFile("1002")))
	gone(t, filepath.Join(s.Extensions, contentFile("model", "1002")))
	if host.ran("preinst") {
		t.Fatalf("the install went on without room: %v", host.calls)
	}
}

// notInstalledImage checks that an install stopped before it changed what
// runs: product 1001 is still linked and merged, and 1.0.2 is offered again.
func notInstalledImage(t *testing.T, s *ImageService, host *fakeImage, state State, detail string) {
	t.Helper()
	if state.Phase != PhaseReady || state.Problem == nil || state.Problem.Code != ProblemInstall ||
		!strings.Contains(state.Problem.Detail, detail) {
		t.Fatalf("state = %+v, problem = %+v; want the install stopped: %s", state, state.Problem, detail)
	}
	if state.Current != "1.0.1" || state.Target != "" || slices.Contains(state.Rejected, state.Candidate) ||
		len(state.Records) == 0 || state.Records[0].Kind != RecordFailed {
		t.Fatalf("state = %+v, want still on 1.0.1 with the install recorded as not done", state)
	}
	if got := linked(t, filepath.Join(s.Extensions, "a-nas-product.raw")); got != productFile("1001") || host.merged != "1001" {
		t.Fatalf("the product link points at %s and %s is merged", got, host.merged)
	}
	if host.ran("postinst") || host.ran("systemctl reboot") {
		t.Fatalf("the install went on: %v", host.calls)
	}
}

func TestImageUpdateFileChangedSinceTheCheckIsNotInstalled(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	// The same size, other bytes, where the device installs from.
	writeFile(t, filepath.Join(s.Updates, "product", productFile("1002")), "produkt 1002")
	state := runImage(t, s, RequestInstall, "owner")
	notInstalledImage(t, s, host, state, "does not match the release file")
	gone(t, filepath.Join(s.Sysext, productFile("1002")))
	if host.ran("preinst") {
		t.Fatalf("the databases were copied for a product that was not placed: %v", host.calls)
	}
}

func TestImageInstallStopsWhenTheDatabasesAreNotCopied(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	s.Commands = answering{Commands: host, answers: map[string]answer{
		"preinst upgrade": {"cp: error writing '/var/backups/a-nas': No space left on device\n", errExit},
	}}
	state := runImage(t, s, RequestInstall, "owner")
	notInstalledImage(t, s, host, state, "copy the databases: cp: error writing")
}

// A product whose switch fails, here in its postinst, is gone back from even
// though the boot health check would pass.
func TestImageProductWhoseSwitchFailsGoesBack(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	if state := runImage(t, s, RequestCheck, "owner"); state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	// postinst is told the version it leaves: 1.0.1 on the way to the new
	// product, which fails; 1.0.2 on the way back.
	s.Commands = answering{Commands: host, answers: map[string]answer{
		"postinst configure 1.0.1": {"Job for anas-api.service failed.\n", errExit},
	}}
	state := runImage(t, s, RequestInstall, "owner")
	if state.Phase != PhaseRolledBack || state.Current != "1.0.1" || !slices.Contains(state.Rejected, "1.0.2") {
		t.Fatalf("state = %+v, want back on 1.0.1 and 1.0.2 not offered again", state)
	}
	if state.Problem == nil || state.Problem.Code != ProblemInstall || !strings.Contains(state.Problem.Detail, "postinst: Job for anas-api.service failed.") ||
		state.Records[0].Kind != RecordRolledBack {
		t.Fatalf("problem = %+v, records = %+v", state.Problem, state.Records)
	}
	if got := linked(t, filepath.Join(s.Extensions, "a-nas-product.raw")); got != productFile("1001") || host.merged != "1001" {
		t.Fatalf("the product link points at %s and %s is merged", got, host.merged)
	}
	if got := linked(t, filepath.Join(s.Products, "1001")); got != productFile("1001") {
		t.Fatalf("base 1001 starts %s", got)
	}
	if !host.ran("postinst configure 1.0.2") {
		t.Fatalf("the product before was not configured again: %v", host.calls)
	}
}

// A base systemd-sysupdate did not write whole does not wait for a restart,
// which an automatic install would carry out at once.
func TestImageBaseThatWasNotWrittenDoesNotWaitForARestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		// earlier: a UKI of the base is on the ESP from a try before.
		earlier bool
		answer  answer
	}{
		{"systemd-sysupdate failed", true, answer{"Failed to acquire partition: No space left on device\n", errExit}},
		// The UKI is written last: without it, systemd-boot starts what runs.
		{"systemd-sysupdate left no UKI", false, answer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, host := newImageService(t)
			if tc.earlier {
				writeFile(t, filepath.Join(s.ESP, "EFI", "Linux", "a-nas_1003+3-0.efi"), "uki")
			}
			s.Commands = answering{Commands: host, answers: map[string]answer{"systemd-sysupdate update 1003": tc.answer}}
			state := installBase(t, s, host, ByAutomatic)
			notInstalledImage(t, s, host, state, "systemd-sysupdate: "+strings.TrimSpace(tc.answer.output))
		})
	}
}

// A run that finds an install in progress and no product merged, as after a
// power cut during the switch, puts the product before back; it does not
// offer the install again as one that changed nothing.
func TestImageInstallCutOffWithNoProductMergedGoesBack(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	state := runImage(t, s, RequestCheck, "owner")
	if state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	state.Phase, state.Target, state.From, state.By = PhaseInstalling, "1.0.2", "1.0.1", "owner"
	state.Image.TargetProduct, state.Image.TargetBase, state.Image.FromBase = "1002", "1001", "1001"
	if err := s.Store.Save(state); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.ProductRelease); err != nil {
		t.Fatal(err)
	}
	host.merged, host.calls = "", nil
	state = runImage(t, s, RequestBoot, "")
	if state.Phase != PhaseRolledBack || state.Current != "1.0.1" || !slices.Contains(state.Rejected, "1.0.2") {
		t.Fatalf("state = %+v, want back on 1.0.1 and 1.0.2 not offered again", state)
	}
	if record := state.Records[0]; record.Kind != RecordRolledBack || record.Problem == nil || record.Problem.Code != ProblemNotInstalled {
		t.Fatalf("record = %+v, want the rollback from a device with no product", record)
	}
	if got := linked(t, filepath.Join(s.Extensions, "a-nas-product.raw")); got != productFile("1001") || host.merged != "1001" {
		t.Fatalf("the product link points at %s and %q is merged", got, host.merged)
	}
}

// "Back to the version before" does nothing once what it goes back to is
// gone: the product's file, or the other base, which the write of a newer
// base replaces (docs/specs/system-update.md, 保留).
func TestImageRevertWithoutTheProductBeforeChangesNothing(t *testing.T) {
	s, host := newImageService(t)
	host.versions["1002"] = "1.0.2"
	publish(t, s.Staging, "1002", "1.0.2", "1001", nil)
	runImage(t, s, RequestCheck, "owner")
	if state := runImage(t, s, RequestInstall, "owner"); state.Previous != "1.0.1" {
		t.Fatalf("install: %+v", state)
	}
	if err := os.Remove(filepath.Join(s.Sysext, productFile("1001"))); err != nil {
		t.Fatal(err)
	}
	host.calls = nil
	state := runImage(t, s, RequestRevert, "owner")
	if state.Phase != PhaseUpToDate || state.Current != "1.0.2" || state.Previous != "" || len(state.Rejected) != 0 ||
		state.Records[0].Kind != RecordUpdated {
		t.Fatalf("state = %+v, want still on 1.0.2 with no version to go back to", state)
	}
	if got := linked(t, filepath.Join(s.Extensions, "a-nas-product.raw")); got != productFile("1002") || len(host.calls) != 0 {
		t.Fatalf("the product link points at %s; calls = %v", got, host.calls)
	}
}

func TestImageRevertWithoutTheBaseBeforeChangesNothing(t *testing.T) {
	s, host := newImageService(t)
	installBase(t, s, host, "owner")
	runImage(t, s, RequestRestart, "owner")
	host.boot("1003")
	if state := runImage(t, s, RequestTick, ""); state.Current != "1.0.3" || state.Previous != "1.0.1" || state.Image.PreviousBase != "1001" {
		t.Fatalf("after the restart: %+v %+v", state, state.Image)
	}
	uki := filepath.Join(s.ESP, "EFI", "Linux")
	if err := os.Remove(filepath.Join(uki, "a-nas_1001.efi")); err != nil {
		t.Fatal(err)
	}
	host.calls = nil
	state := runImage(t, s, RequestRevert, "owner")
	if state.Phase != PhaseUpToDate || state.Current != "1.0.3" || state.Previous != "" || state.Reverting {
		t.Fatalf("state = %+v, want still on 1.0.3 with no version to go back to", state)
	}
	// The base that runs keeps its tries: it is the only one left to start.
	if _, err := os.Stat(filepath.Join(uki, "a-nas_1003+3-0.efi")); err != nil || len(host.calls) != 0 {
		t.Fatalf("the running base was marked as failed (%v); calls = %v", err, host.calls)
	}
}

// --- The device installed with apt.

func TestDiskSpaceStopsAnInstall(t *testing.T) {
	host := newFakeHost()
	service, _ := newService(t, host)
	if state := run(t, service, RequestCheck); state.Phase != PhaseReady {
		t.Fatalf("check: %+v", state)
	}
	service.FreeBytes = tooFull
	host.calls = nil
	state := run(t, service, RequestInstall)
	if state.Phase != PhaseReady || state.Candidate != "2" || state.Problem == nil || state.Problem.Code != ProblemDiskSpace ||
		state.Target != "" || len(state.Records) != 0 {
		t.Fatalf("state = %+v, want the install held for space", state)
	}
	if host.installed["a-nas"] != "1" || host.ran("apt-get") {
		t.Fatalf("apt ran without room: %v", host.calls)
	}
}

// The page offers to go back from the last check's answer; the source may
// have dropped that version since.
func TestRevertToAVersionTheSourceDroppedChangesNothing(t *testing.T) {
	host := newFakeHost()
	service, _ := newService(t, host)
	run(t, service, RequestCheck)
	if state := run(t, service, RequestInstall); state.Previous != "1" {
		t.Fatalf("install: %+v", state)
	}
	host.versions = []string{"2"}
	host.calls = nil
	state := run(t, service, RequestRevert)
	if state.Phase != PhaseUpToDate || state.Current != "2" || state.Previous != "" || len(state.Rejected) != 0 ||
		state.Records[0].Kind != RecordUpdated {
		t.Fatalf("state = %+v, want still on 2 with no version to go back to", state)
	}
	if host.installed["a-nas"] != "2" || host.ran("apt-get install") {
		t.Fatalf("a-nas is %s; calls = %v", host.installed["a-nas"], host.calls)
	}
}

// Restoring stops the services and deletes the databases' journals before it
// copies: with no copy to put back, none of that may happen.
func TestARollbackWithoutACopyOfTheDatabasesStopsNothing(t *testing.T) {
	host := newFakeHost()
	host.checkFails["1"], host.checkFails["2"] = true, true
	service, _ := newService(t, host)
	run(t, service, RequestCheck)
	state := run(t, service, RequestInstall)
	if state.Phase != PhaseRolledBack || state.Problem == nil || state.Problem.Code != ProblemRollback {
		t.Fatalf("state = %+v, want a rollback whose check fails too", state)
	}
	if host.ran("systemctl stop") || host.ran("sh -c") {
		t.Fatalf("the services stopped or the journals went with no copy to put back: %v", host.calls)
	}
	if err := service.restoreDatabases(context.Background(), ""); err == nil {
		t.Fatal("restoring no copy succeeded")
	}
}

// --- The push.

// A push arrives file by file. One whose packages are there before what names
// them is not taken, and removes nothing the local source has.
func TestSyncRefusesAPushWithoutTheDirectoryItCannotLack(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sync               func(staging, local string, room func(int64) error) (SyncResult, error)
		required           string
		index, file, later string
	}{
		{"apt", Sync, "dists", "dists/dev/InRelease", "pool/main/a/a-nas/a-nas_1_amd64.deb", "pool/main/a/a-nas/a-nas_2_amd64.deb"},
		{"image", SyncImage, "product", "product/SHA256SUMS", "os/a-nas_1001.efi", "os/a-nas_1002.efi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			directory := t.TempDir()
			staging, local := filepath.Join(directory, "staging"), filepath.Join(directory, "local")
			writeFile(t, filepath.Join(staging, tc.index), "signed")
			writeFile(t, filepath.Join(staging, tc.file), "the first push")
			if _, err := tc.sync(staging, local, nil); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{tc.index, tc.file} {
				if err := os.Remove(filepath.Join(staging, name)); err != nil {
					t.Fatal(err)
				}
			}
			writeFile(t, filepath.Join(staging, tc.later), "the second push")
			result, err := tc.sync(staging, local, nil)
			if err == nil || !strings.Contains(err.Error(), "has no "+tc.required+" directory") || result != (SyncResult{}) {
				t.Fatalf("sync = %+v, %v; want the push refused", result, err)
			}
			for name, want := range map[string]bool{tc.index: true, tc.file: true, tc.later: false} {
				if _, err := os.Stat(filepath.Join(local, name)); (err == nil) != want {
					t.Errorf("%s in the local source: %v, want %v", name, err == nil, want)
				}
			}
		})
	}
}

// A file the push no longer has that cannot be removed fails the sync, and
// is not counted as removed. To make it one whatever account the tests run
// as, a directory that holds a file takes its place while the sync runs.
func TestSyncSaysWhenAFileThePushDroppedCannotBeRemoved(t *testing.T) {
	directory := t.TempDir()
	staging, local := filepath.Join(directory, "staging"), filepath.Join(directory, "local")
	dropped := "pool/main/a/a-nas-model-old/a-nas-model-old_1_all.deb"
	writeFile(t, filepath.Join(staging, "dists/dev/InRelease"), "signed 1")
	writeFile(t, filepath.Join(staging, dropped), "model")
	if _, err := Sync(staging, local, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(staging, dropped)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(staging, "dists/dev/InRelease"), "signed, the second push")
	result, err := Sync(staging, local, func(int64) error {
		if err := os.Remove(filepath.Join(local, dropped)); err != nil {
			t.Error(err)
		}
		writeFile(t, filepath.Join(local, dropped, "in the way"), "kept")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "remove "+dropped+", which the push no longer has") || result.Removed != 0 {
		t.Fatalf("sync = %+v, %v; want the file that stayed reported", result, err)
	}
}

// The photo library's part of Venus's upload (#780, venusUpload.ts): the
// member's personal library is asked which files it has already, by name,
// size and modification time, and the others go to it through the desktop's
// transfer queue (tus, resumable) as one batch, each answered with the video it became.
import { listPhotoLibraries, matchPhotoAssets, photoDestination, waitForPhotoUpload } from "../../photos/api";
import { transferStore } from "../../transfers/store";
import { messages } from "../ui/messages";
import { type Album, UploadStopped } from "./venusUpload";

// The member's own library, the private one not viewed for someone else.
// It is asked each time rather than kept: a tab signed in again may be
// another member's, and one request per file next to its upload costs
// nothing.
async function personalLibrary() {
  const own = (await listPhotoLibraries()).find((library) => library.kind === "private" && !library.viewing);
  if (!own) throw new UploadStopped(messages.noLibrary);
  return own.id;
}

export const photoAlbum: Album = {
  async known(files) {
    if (files.length === 0) return [];
    const matches = await matchPhotoAssets(
      await personalLibrary(),
      files.map((file) => ({ name: file.name, size: file.size, lastModified: file.lastModified })),
    );
    return files.map((_, i) => matches[i]?.assetId);
  },
  upload(files) {
    const queued = (async () => {
      const libraryId = await personalLibrary();
      // One batch for the project's files; reuse: the same bytes already in
      // the library are that video.
      const batch = transferStore.enqueue(
        files.map((file) => ({ file })),
        {
          spaceId: "",
          spaceKind: "private",
          folders: [],
          parentId: "",
          label: messages.uploadLabel,
          destination: photoDestination(libraryId, { reuse: true }),
        },
      );
      return transferStore.getSnapshot().uploads.filter((upload) => upload.batch === batch);
    })();
    return files.map(async (file) => {
      const key = (await queued).find((upload) => upload.file === file)?.key;
      const sent = key ? await transferStore.settled(key) : undefined;
      // Canceled, failed or gone from the queue: trying again would only queue it again.
      if (sent?.phase !== "completed" || !sent.transferId)
        throw new UploadStopped(sent?.phase === "canceled" ? messages.uploadCanceled : messages.uploadFailed);
      const status = await waitForPhotoUpload(sent.transferId);
      if (status.state !== "done" || !status.assetId)
        throw new UploadStopped(status.error?.message || messages.uploadFailed);
      return status.assetId;
    });
  },
};

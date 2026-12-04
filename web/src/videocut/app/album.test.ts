import { describe, expect, it, vi } from "vitest";

import { http, server } from "../../test/server";
import { transferStore } from "../../transfers/store";
import { messages } from "../ui/messages";
import { heldUpload, photoAlbum } from "./album";

const at = "2026-11-01T00:00:00Z";

describe("Venus's photo library", () => {
  it("asks the member's own library which files it has, by name, size and modification time", async () => {
    let asked: { libraryId: string; files: unknown } | undefined;
    server.use(
      http.get("/api/v1/photos/libraries", ({ response }) =>
        response(200).json({
          items: [
            { id: "library:shared", kind: "shared", createdAt: at },
            { id: "library:bob", kind: "private", createdAt: at, viewing: { grantId: "g", expiresAt: at } },
            { id: "library:alice", kind: "private", createdAt: at },
          ],
        }),
      ),
      http.post("/api/v1/photos/libraries/{libraryId}/asset-matches", async ({ params, request, response }) => {
        asked = { libraryId: params.libraryId, files: ((await request.json()) as { files: unknown }).files };
        return response(200).json({ items: [{ assetId: "photo:a" }, {}] });
      }),
    );
    const files = [new File(["a"], "a.mov", { lastModified: 1 }), new File(["bb"], "b.mov", { lastModified: 2 })];
    expect(await photoAlbum.known(files)).toEqual(["photo:a", undefined]);
    expect(asked).toEqual({
      libraryId: "library:alice",
      files: [
        { name: "a.mov", size: 1, lastModified: 1 },
        { name: "b.mov", size: 2, lastModified: 2 },
      ],
    });
  });

  it("says what holds back the files it queued, and nothing of others", async () => {
    server.use(
      http.get("/api/v1/photos/libraries", ({ response }) =>
        response(200).json({ items: [{ id: "library:alice", kind: "private", createdAt: at }] }),
      ),
    );
    const file = new File(["a"], "held.mov", { lastModified: 1 });
    const other = new File(["b"], "other.mov", { lastModified: 1 });
    // The queue stands in: it takes the batch and lists its upload.
    const upload = { key: "u-held", batch: "b-held", file, phase: "queued" } as Record<string, unknown>;
    const real = transferStore.getSnapshot();
    vi.spyOn(transferStore, "enqueue").mockReturnValue("b-held");
    vi.spyOn(transferStore, "settled").mockReturnValue(new Promise(() => undefined));
    vi.spyOn(transferStore, "getSnapshot").mockImplementation(() => ({ ...real, uploads: [upload] }) as never);
    try {
      // The stand-in queue never settles it.
      photoAlbum.upload([file]);
      upload.phase = "paused";
      await vi.waitFor(() => expect(heldUpload([file])).toBe("paused"));
      Object.assign(upload, { phase: "waiting", hold: "space" });
      expect(heldUpload([file])).toBe("space");
      Object.assign(upload, { phase: "running", hold: undefined });
      expect(heldUpload([file])).toBeUndefined();
      expect(heldUpload([other])).toBeUndefined();
    } finally {
      vi.restoreAllMocks();
      photoAlbum.cancel([file]);
    }
  });

  it("does not queue a file canceled while the library is asked for", async () => {
    server.use(
      http.get("/api/v1/photos/libraries", ({ response }) =>
        response(200).json({ items: [{ id: "library:alice", kind: "private", createdAt: at }] }),
      ),
    );
    const file = new File(["a"], "a.mov", { lastModified: 1 });
    const [sent] = photoAlbum.upload([file]);
    photoAlbum.cancel([file]);
    await expect(sent).rejects.toThrow(messages.uploadCanceled);
    expect(transferStore.getSnapshot().uploads.some((upload) => upload.file === file)).toBe(false);
  });
});

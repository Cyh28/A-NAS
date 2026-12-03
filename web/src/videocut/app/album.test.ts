import { describe, expect, it } from "vitest";

import { http, server } from "../../test/server";
import { transferStore } from "../../transfers/store";
import { messages } from "../ui/messages";
import { photoAlbum } from "./album";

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

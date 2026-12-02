import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { http, server } from "../../test/server";
import { getProject, giveVideo, report, resumeUpload } from "../api/client";
import { VenusFake } from "../mocks/fake";
import { videocutHandlers } from "../mocks/handlers";
import { keyOf, type LocalEntry } from "./localImport";
import { type Album, createVenusUpload, type VenusUpload } from "./venusUpload";

const modified = Date.parse("2026-11-20T08:00:00Z");
const video = (name: string) => new File([new Uint8Array(10)], name, { lastModified: modified });
// The day of a file is the digit in its name: a1.mov was shot on the 1st.
const listed = (name: string) => ({
  name,
  size: 10,
  modifiedAt: "2026-11-20T08:00:00Z",
  read: true,
  duration: 8,
  width: 1920,
  height: 1080,
  takenAt: `2026-11-0${/\d/.exec(name)?.[0] ?? "1"}T20:00:00+08:00`,
});

// allGiven says whether every selected file of the project has its video:
// the fake moves the project on when it is read next.
const allGiven = (fake: VenusFake, id: string) =>
  fake.project(id).files.every((file) => !file.selected || file.upload === "done");

// album stands in for the photo library: it has the files named in had,
// and holds uploads while held.
function fakeAlbum(had: string[] = []) {
  const waiting: (() => void)[] = [];
  const album = {
    uploaded: [] as string[],
    held: false,
    async known(files: File[]) {
      return files.map((file) => (had.includes(file.name) ? `asset:had:${file.name}` : undefined));
    },
    async upload(file: File) {
      if (album.held) await new Promise<void>((go) => waiting.push(go));
      album.uploaded.push(file.name);
      return `asset:${file.name}`;
    },
    letGo() {
      album.held = false;
      for (const go of waiting.splice(0)) go();
    },
  } satisfies Album & Record<string, unknown>;
  return album;
}

let fake: VenusFake;
let uploads: VenusUpload[];
beforeEach(() => {
  fake = new VenusFake({ advanceOnRead: false, uploadsArrive: false });
  server.use(...videocutHandlers(fake, http));
  uploads = [];
});
afterEach(() => {
  for (const upload of uploads) upload.clear();
});

// uploading is a project of names asked to generate, with this tab's
// entries for the files in here.
function uploading(names: string[], here = names) {
  const project = fake.create("k", names.map(listed)).project;
  fake.generate(project.id, "g");
  const entries: LocalEntry[] = here.map((name) => ({
    key: keyOf({ name, size: 10 }, modified),
    file: video(name),
    state: "read",
    projectId: project.id,
  }));
  return { project: fake.project(project.id), entries };
}

const api = () => ({
  give: vi.fn(giveVideo),
  report: vi.fn(report),
  get: getProject,
  resume: vi.fn(resumeUpload),
});

function venus(entries: LocalEntry[], calls = api(), every = 30_000) {
  const upload = createVenusUpload({ api: calls, entries: () => entries, every, again: 20 });
  uploads.push(upload);
  return upload;
}

describe("the desktop's Venus upload", () => {
  it("gives the videos the library has at once and uploads the rest, shot first first", async () => {
    const { project, entries } = uploading(["c3.mov", "a1.mov", "b2.mov"]);
    const album = fakeAlbum(["b2.mov"]);
    const upload = venus(entries);
    upload.setAlbum(album);
    upload.start(project);
    expect(upload.getSnapshot()[project.id]).toMatchObject({ files: 3, given: 0, missing: 0 });
    await vi.waitFor(() => expect(allGiven(fake, project.id)).toBe(true));
    expect(album.uploaded).toEqual(["a1.mov", "c3.mov"]);
    const files = fake.project(project.id).files;
    expect(files.find((file) => file.name === "b2.mov")?.assetId).toBe("asset:had:b2.mov");
    // Done: nothing left for this tab.
    await vi.waitFor(() => expect(upload.getSnapshot()[project.id]).toBeUndefined());
  });

  it("waits for the photo library, and counts files this tab does not have", async () => {
    const { project, entries } = uploading(["a1.mov", "b2.mov"], ["a1.mov"]);
    const calls = api();
    const upload = venus(entries, calls);
    upload.start(project);
    expect(upload.getSnapshot()[project.id]).toMatchObject({ files: 1, given: 0, missing: 1 });
    expect(calls.give).not.toHaveBeenCalled();
    upload.setAlbum(fakeAlbum());
    await vi.waitFor(() => expect(upload.getSnapshot()[project.id]?.given ?? 1).toBe(1));
    expect(fake.project(project.id).state).toBe("uploading");
  });

  it("reports while files are left, and resumes a project interrupted meanwhile (不用重新选择文件)", async () => {
    const { project, entries } = uploading(["a1.mov"]);
    const album = fakeAlbum();
    album.held = true;
    const calls = api();
    const upload = venus(entries, calls, 20);
    upload.setAlbum(album);
    upload.start(project);
    await vi.waitFor(() => expect(calls.report).toHaveBeenCalled());
    // Two minutes without a 报到 elsewhere: the server interrupted it.
    fake.interrupt(project.id);
    await vi.waitFor(() => expect(calls.resume).toHaveBeenCalled());
    expect(fake.project(project.id).state).toBe("uploading");
    album.letGo();
    await vi.waitFor(() => expect(allGiven(fake, project.id)).toBe(true));
  });

  it("stops for a project deleted meanwhile", async () => {
    const { project, entries } = uploading(["a1.mov"]);
    const calls = api();
    const upload = venus(entries, calls);
    fake.remove(project.id);
    upload.setAlbum(fakeAlbum());
    upload.start(project);
    await vi.waitFor(() => expect(upload.getSnapshot()[project.id]).toBeUndefined());
    expect(calls.give).toHaveBeenCalledTimes(1);
  });
});

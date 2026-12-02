// Venus's upload (#780; docs/architecture/venus-start-prepare.md, Venus 的上传):
// once 开始生成 is asked for, the selected files go to the member's photo
// library and each video to the project. It lives with the desktop
// (桌面级), so closing the VideoCut window does not stop it: videos the
// library has already are given at once, the others are uploaded one after
// another in order of when they were shot, and each is given once the
// library made it. While a project has files left it reports for it
// (报到) every 30 seconds; when the network is back and the project was
// interrupted, it resumes it. The photo library's part (Album) is
// album.ts, on #779's endpoints; the tests set a stand-in.
import { APIError } from "../../api/client";
import { requestKey } from "../../api/requestKey";
import { getProject, giveVideo, type Project, report, resumeUpload } from "../api/client";
import { type LocalEntry, localFileOf, localImport } from "./localImport";

const REPORT_EVERY = 30_000;
const TRY_AGAIN = 5_000;

/** The photo library's uploads, as Venus needs them. */
export interface Album {
  /** The videos the library has already of files, by index: undefined for one it has not. */
  known(files: File[]): Promise<(string | undefined)[]>;
  /** Uploads a file and resolves with its video's id once the library made it. */
  upload(file: File): Promise<string>;
}

export interface UploadAPI {
  give(projectId: string, fileId: string, assetId: string, key: string): Promise<unknown>;
  report(projectId: string): Promise<unknown>;
  get(projectId: string): Promise<Project>;
  resume(projectId: string): Promise<Project>;
}

/** Where a project's upload stands in this tab. */
export interface UploadState {
  // The selected files this tab has to give, and how many it gave.
  files: number;
  given: number;
  // Selected files this tab does not have (chosen again after a reload).
  missing: number;
  // Why the last try failed, until one succeeds.
  failure?: string;
}

interface Job {
  project: Project;
  left: Map<string, File>;
  keys: Map<string, string>;
  state: UploadState;
  timer?: ReturnType<typeof setInterval>;
  running: boolean;
}

export function createVenusUpload({
  api = { give: giveVideo, report, get: getProject, resume: resumeUpload },
  entries = () => localImport.getSnapshot().entries,
  every = REPORT_EVERY,
  again = TRY_AGAIN,
}: {
  api?: UploadAPI;
  entries?: () => readonly LocalEntry[];
  every?: number;
  again?: number;
} = {}) {
  let album: Album | undefined;
  const jobs = new Map<string, Job>();
  let snapshot: Readonly<Record<string, UploadState>> = {};
  const listeners = new Set<() => void>();
  const changed = () => {
    snapshot = Object.fromEntries([...jobs].map(([id, job]) => [id, { ...job.state }]));
    for (const listener of listeners) listener();
  };

  const finish = (job: Job) => {
    clearInterval(job.timer);
    jobs.delete(job.project.id);
    changed();
  };

  const fail = (job: Job, error: unknown) => {
    job.state.failure = error instanceof Error ? error.message : String(error);
    changed();
    // A project that went on or went away needs nothing more from this tab.
    if (error instanceof APIError && (error.status === 404 || error.status === 409)) finish(job);
  };

  async function give(job: Job, fileId: string, assetId: string) {
    let key = job.keys.get(fileId);
    if (!key) {
      key = requestKey();
      job.keys.set(fileId, key);
    }
    await api.give(job.project.id, fileId, assetId, key);
    job.left.delete(fileId);
    job.state.given += 1;
    job.state.failure = undefined;
    changed();
  }

  async function run(job: Job) {
    if (job.running || !album) return;
    job.running = true;
    try {
      const files = [...job.left];
      const known = await album.known(files.map(([, file]) => file));
      for (const [i, [fileId]] of files.entries()) {
        const assetId = known[i];
        if (assetId) await give(job, fileId, assetId);
      }
      for (const [fileId, file] of job.left) await give(job, fileId, await album.upload(file));
      if (job.left.size === 0) {
        // Videos given while interrupted wait for resume to move it on.
        await check(job);
        finish(job);
      }
    } catch (error) {
      fail(job, error);
      if (jobs.has(job.project.id)) setTimeout(() => void run(job), again);
    } finally {
      job.running = false;
    }
  }

  // check looks at the project and resumes it when it was interrupted
  // while this tab still has its files and is online (不用重新选择文件).
  async function check(job: Job) {
    job.project = await api.get(job.project.id);
    if (job.project.state !== "upload_interrupted" || !navigator.onLine) return;
    job.project = await api.resume(job.project.id);
  }

  // A report every 30 seconds while files are left, which also finds an
  // interruption; a resume the assistant could not register yet (503) is
  // tried again at the next.
  const tick = (job: Job) =>
    api
      .report(job.project.id)
      .then(() => check(job))
      .catch((error: unknown) => fail(job, error));

  const onOnline = () => {
    for (const job of jobs.values()) void tick(job).then(() => run(job));
  };
  if (typeof window !== "undefined") window.addEventListener("online", onOnline);

  return {
    getSnapshot: () => snapshot,
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    /** The photo library's part: until it is set, uploads wait. */
    setAlbum(next: Album) {
      album = next;
      for (const job of jobs.values()) void run(job);
    },
    /**
     * Uploads project's selected files that have no video yet, those this
     * tab has, shot first first, and reports for it while any is left.
     */
    start(project: Project) {
      if (jobs.has(project.id)) return;
      const here = entries();
      const wanted = project.files
        .filter((file) => file.selected && !file.readFailed && file.upload !== "done")
        .sort((a, b) => (a.takenAt ?? "").localeCompare(b.takenAt ?? ""));
      const left = new Map<string, File>();
      for (const file of wanted) {
        const local = localFileOf(here, project.id, file);
        if (local) left.set(file.id, local);
      }
      if (left.size === 0) return;
      const job: Job = {
        project,
        left,
        keys: new Map(),
        running: false,
        state: { files: left.size, given: 0, missing: wanted.length - left.size },
      };
      job.timer = setInterval(() => void tick(job), every);
      jobs.set(project.id, job);
      changed();
      void run(job);
    },
    /** Stops everything; for the tests. */
    clear() {
      for (const job of jobs.values()) finish(job);
      album = undefined;
    },
  };
}

export type VenusUpload = ReturnType<typeof createVenusUpload>;

/** The desktop's Venus upload: one for the tab (桌面级). The photo library's part is set by album.ts. */
export const venusUpload = createVenusUpload();

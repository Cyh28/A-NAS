// useWorkEvents: what happens once when a project's state changes (only the
// shell mounts it, once; a failed export is useExportFailure's, below). A
// finished export and the files analysis left out are told once on this
// device, whether the page saw the work go on or opens the project later:
// "told" is remembered by the event itself (exportedAt, the files skipped).
// An interrupted upload shows in the banner while it lasts, and goes when the
// member leaves the project. Queueing is not the banner's: M5-1's estimate
// line says it. Nor is a download to start by hand: the film page's top bar
// has 下载 beside 导出 (M9-1).
import { useEffect, useRef } from "react";

import { formatBytes } from "../../lib/bytes";
import { filmURL, type Project } from "../api/client";
import { hasFilm } from "../lib/pages";
import { useBanner } from "../ui/Banner";
import { messages } from "../ui/messages";
import { useToast } from "../ui/Toast";
import { useExport } from "./features";
import { toldList } from "./told";

const making = new Set<Project["state"]>(["uploading", "queued", "generating"]);
const { tell } = toldList("videocut-told");

// download starts the exported film's download. A browser may block it
// without saying so, and the page cannot know, so whatever tells of the
// export offers it again (docs/specs/venus-cut.md#导出与反馈m9).
function download(work: Project) {
  const link = document.createElement("a");
  link.href = filmURL(work.id);
  link.download = "";
  link.click();
}

export function useWorkEvents(work: Project | undefined) {
  const toast = useToast();
  const banner = useBanner();
  const before = useRef<Project | undefined>(undefined);
  const workId = work?.id;

  // The project's banner is its own: it goes when the member leaves it.
  useEffect(() => () => banner.hide("upload"), [banner, workId]);

  useEffect(() => {
    if (!work) return;
    const last = before.current?.id === work.id ? before.current : undefined;
    before.current = work;

    if (work.state === "upload_interrupted") banner.show({ key: "upload", text: messages.uploadInterrupted });
    else banner.hide("upload");

    if (last && making.has(last.state) && work.state === "ready") toast(messages.generated);
    if (work.progress.skipped > 0 && hasFilm(work.state)) {
      if (tell(`skipped:${work.id}:${work.progress.skipped}`)) toast(messages.skipped(work.progress.skipped));
    }

    // Seen to finish on this page: it downloads by itself, and the toast
    // offers it again. Finished while the page was not open: nothing starts
    // by itself; 下载 in the top bar has it (docs/specs/venus-cut.md#导出与反馈m9).
    const film = work.film;
    if (work.state === "exported" && film?.exportedAt && tell(`exported:${work.id}:${film.exportedAt}`) && last) {
      download(work);
      // The contract lets a film come without its size: then none is said, not 0 B.
      toast(messages.exported(film.size === undefined ? undefined : formatBytes(film.size)), {
        label: messages.downloadHere,
        run: () => download(work),
      });
    }
  }, [work, toast, banner]);
}

// CONTACT_FROM is from which failure in a row a failed export also says to
// contact us: the third (retries counts the retries before this failure).
const CONTACT_FROM = 3;

// useExportFailure tells a failed export once, on this device ("told" by
// exportFailure.at), always with 重试: retrying has no limit (M9-4). From
// the third failure in a row it also says to contact us. The film page
// mounts it, under its store: a failed export has a film, so it always shows
// there, and 重试 goes through useExport, under the page's lock like every edit.
export function useExportFailure(work: Project) {
  const toast = useToast();
  const { start } = useExport(work.id);
  const failed = work.exportFailure;
  useEffect(() => {
    if (!failed || !tell(`exportFailed:${work.id}:${failed.at}`)) return;
    const reason = `${messages.exportFailed}：${messages.failure[failed.reason]}`;
    const text = failed.retries + 1 >= CONTACT_FROM ? `${reason} · ${messages.tooManyRetries}` : reason;
    toast(text, { label: messages.retry, run: () => void start() });
  }, [work.id, failed, toast, start]);
}

// 添加素材 (M7-4), under the candidates: a 640-wide dialog, 添加素材 ·
// 放进镜头 N · 段落名, with the project's videos already uploaded and
// analysed, by the day they were shot (the prototype's renderAddLib). One
// click closes it and puts that video in the slot, from its middle (PRD 3.1:
// useEditor's place), as the prototype's addFromLib does; the slot becomes an
// anchor and the beat taken out leads its candidates (the contract's place).
// Videos already in the film are listed too (the prototype lists them all).
//
// ActionButton greys 添加素材 and the videos while an edit is made, while the
// film is made or exported, and for the sample, without saying why (PRD
// A.5). The button is in 分镜, which shows only with a shot selected, so
// there is always a slot to put the video in.
//
// 本机文件 (upload, then put in) is left out for now, tab and all (the user's
// decision of 12-04: its edge cases wait on the product manager, and the
// 12-06 checkpoint may cut it; #848).
import { Dialog } from "radix-ui";
import { useState } from "react";

import { useEditor } from "../../app/editor";
import { useImported } from "../../app/features";
import { frameURL } from "../../app/media";
import { dayOf } from "../../lib/days";
import { ActionButton } from "../../ui/ActionButton";
import { Empty } from "../../ui/Empty";
import { messages } from "../../ui/messages";
import venus from "../../ui/venus.module.css";
import { useWindowRoot } from "../../ui/windowRoot";
import styles from "./cut.module.css";

type Video = NonNullable<ReturnType<typeof useImported>["data"]>[number];

const weekday = new Intl.DateTimeFormat("zh-CN", { weekday: "short", timeZone: "UTC" });

// 11-02 周六, as the prototype and the prepare page write a day; 未知日期 without one.
const dayLabel = (day: string | undefined) =>
  day ? `${day.slice(5)} ${weekday.format(new Date(`${day}T00:00:00Z`))}` : messages.unknownDay;

const shotAt = (video: Video) => (video.takenAt ? Date.parse(video.takenAt) : 0) || 0;

// byDay groups the analysed videos by the day they were shot, in the order
// they were shot, 未知日期 last, as the prepare page's 按天概览 does. A video
// still analysed, or skipped, cannot be placed (the contract's place).
export function byDay(videos: readonly Video[]): { day?: string; videos: Video[] }[] {
  const placeable = videos
    .filter((video) => video.analysis === "done")
    // By the moment shot, whatever offset each was written in.
    .sort((a, b) => shotAt(a) - shotAt(b) || Date.parse(a.addedAt) - Date.parse(b.addedAt));
  const days = new Map<string | undefined, Video[]>();
  for (const video of placeable) {
    const day = dayOf(video.takenAt);
    days.set(day, [...(days.get(day) ?? []), video]);
  }
  return [...days.entries()]
    .sort(([a], [b]) => (a === undefined ? 1 : b === undefined ? -1 : a.localeCompare(b)))
    .map(([day, list]) => ({ day, videos: list }));
}

export function AddFootage({ workId, slot, part }: { workId: string; slot: number; part: string }) {
  const [open, setOpen] = useState(false);
  const editor = useEditor(workId);
  const root = useWindowRoot();
  const place = (assetId: string) => {
    setOpen(false);
    void editor.place(slot, assetId);
  };
  return (
    <>
      <ActionButton className={styles.addFootage} onClick={() => setOpen(true)}>
        {messages.addFootage}
      </ActionButton>
      <Dialog.Root open={open} onOpenChange={setOpen}>
        {/* Inside the window, as the page's other dialogs (WindowRoot). */}
        <Dialog.Portal container={root?.current}>
          <Dialog.Overlay className={venus.dialogBackdrop} />
          <Dialog.Content className={styles.addDialog} aria-describedby={undefined}>
            <div className={styles.addHead}>
              <Dialog.Title>{messages.addFootage}</Dialog.Title>
              <span>{messages.placeInto(slot, part)}</span>
              <Dialog.Close className={styles.addClose} aria-label={messages.close} title={messages.close}>
                ×
              </Dialog.Close>
            </div>
            <Imported workId={workId} onPick={place} />
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </>
  );
}

// A day shows its first five videos and +N for the rest, as the prototype's
// row of six; +N shows the whole day (the user's decision of 12-04, 待产品确认:
// the prototype's +N does nothing).
const SHOWN = 5;

// Imported: 这趟已导入的素材，按天, each day's videos at the middle frame, the
// piece that goes in.
function Imported({ workId, onPick }: { workId: string; onPick: (assetId: string) => void }) {
  const imported = useImported(workId);
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  return (
    <section className={styles.imported} aria-label={messages.importedFootage}>
      <p className={styles.importedHint}>{messages.importedByDay}</p>
      {imported.isPending && <p className={styles.importedHint}>{messages.loading}</p>}
      {imported.isError && (
        <Empty
          text={messages.importedFailed}
          action={
            <button type="button" onClick={() => void imported.refetch()}>
              {messages.retry}
            </button>
          }
        />
      )}
      {imported.data &&
        byDay(imported.data).map(({ day, videos }) => {
          const label = dayLabel(day);
          const key = day ?? "unknown";
          const more = opened.has(key) ? 0 : Math.max(0, videos.length - SHOWN);
          const shown = more > 0 ? videos.slice(0, SHOWN) : videos;
          return (
            <div key={key} className={styles.importedDay}>
              <p className={styles.importedDate}>
                {label}
                <br />
                <span>{messages.footageCount(videos.length)}</span>
              </p>
              <div className={styles.importedGrid}>
                {shown.map((video, i) => (
                  <ActionButton
                    key={video.assetId}
                    className={styles.importedVideo}
                    aria-label={messages.footageItem(label, i + 1)}
                    onClick={() => onPick(video.assetId)}
                  >
                    <img src={frameURL(workId, video.assetId, (video.duration ?? 0) / 2)} alt="" />
                  </ActionButton>
                ))}
                {more > 0 && (
                  <button
                    type="button"
                    className={styles.importedMore}
                    aria-label={messages.footageMore(label, more)}
                    onClick={() => setOpened(new Set([...opened, key]))}
                  >
                    {messages.footageMoreCount(more)}
                  </button>
                )}
              </div>
            </div>
          );
        })}
    </section>
  );
}

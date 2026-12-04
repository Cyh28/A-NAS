import { Film as FilmIcon, MessageSquare, PanelRight } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";

import type { Project } from "../../api/client";
import { CutProvider, createCutStore, type InspectorTab, select, useCut, useCutStore } from "../../app/cutStore";
import { useTurnWhileDragging } from "../../app/drag";
import { useEditor } from "../../app/editor";
import { useExportFailure } from "../../app/events";
import { useRefresh, useSongStructure, useTimeline } from "../../app/features";
import { useNav } from "../../app/nav";
import { useOffline } from "../../app/network";
import { useFollowSelection, usePlayer } from "../../app/player";
import { useShortcuts } from "../../app/shortcuts";
import { type CutMode, cutModeOf, isMaking, statusOf } from "../../lib/pages";
import { clock } from "../../lib/time";
import { ActionLock } from "../../ui/lock";
import { messages } from "../../ui/messages";
import { Slot } from "../../ui/Slot";
import { useToast } from "../../ui/Toast";
import styles from "../layout.module.css";
import { Assistant } from "./Assistant";
import { MusicTrack } from "./MusicTrack";
import { Player } from "./Player";
import { ShotTrack } from "./ShotTrack";
import { ThisShot } from "./ThisShot";
import { UndoButton } from "./UndoButton";

// The film page (M5–M9): top bar, player, inspector and tracks. The layout,
// the shared state, the 生成中 tracks and the folding inspector are the
// skeleton's; each feature replaces its slot.
export function CutPage({ work }: { work: Project }) {
  const [store] = useState(() => createCutStore({ mode: cutModeOf(work.state), sample: work.sample }));
  // The page's mode is the project's state, and only the shell writes it.
  useEffect(() => store.set({ mode: cutModeOf(work.state) }), [store, work.state]);
  return (
    <CutProvider store={store}>
      <Film work={work} />
    </CutProvider>
  );
}

function Film({ work }: { work: Project }) {
  const nav = useNav();
  const store = useCutStore();
  const mode = useCut((state) => state.mode);
  const editor = useEditor(work.id);
  const length = useTimeline(work.id, !isMaking(mode)).data?.duration;
  useFollowSelection(work.id);
  const player = usePlayer(work.id);
  useExportFailure(work);
  const offline = useOffline(work.id);
  const { refresh } = useRefresh(work.id);
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const status = statusOf(mode);
  const label = status && messages.status[status];
  // An export takes the selection away (the prototype's startExport): the
  // inspector shows 助手 while the film exports.
  useEffect(() => {
    if (mode === "exporting") store.set(select(null));
  }, [store, mode]);

  // Ctrl+Z (⌘Z) undoes, the space bar plays and pauses, and Esc takes the
  // selection away, as a press on the shot track's blank does (app/shortcuts.ts).
  // While the film is being made, or failed, there is no player and no
  // shot track: the space bar and Esc are left to the page.
  const page = useRef<HTMLDivElement>(null);
  const made = !isMaking(mode);
  useShortcuts(page, {
    undo: () => {
      if (editor.canUndo) void editor.undo();
    },
    playPause: made ? player.toggle : undefined,
    deselect: made
      ? () => {
          const { mode: now, busy } = store.get();
          if (now !== "exporting" && !busy) store.set(select(null));
        }
      : undefined,
  });

  // The top bar keeps its place while the film exports (M9-2: no banner).
  // What comes and goes is left of the spacer's right end, so it takes the
  // spacer's room and moves nothing: the status label after undo (生成中,
  // 生成失败; 导出中 is the button's alone), the 导出中 line (M9-2), and in
  // M9-1 下载 left of 导出 (an ActionButton, whose minimum width keeps 导出
  // and 导出中 the same). The prototype's order: 小字 · 反馈 · 下载 · 导出, so
  // the line has a slot of its own before 反馈 (M9-3).
  // The film's length follows its name once it is made, 1024 wide and more
  // (M6-6). The 2 px line under the bar is drawn over its border, and the
  // line saying the network is down hangs under the bar, over the page, so
  // it moves nothing either.
  return (
    <ActionLock.Provider value={editor.locked}>
      <div className={styles.cut} ref={page} data-exporting={mode === "exporting"}>
        <header className={styles.topBar}>
          <button type="button" className={styles.back} onClick={nav.toStart}>
            {messages.back}
          </button>
          <h1>{work.name}</h1>
          {made && length !== undefined && (
            <span className={`${styles.filmLength} ${styles.wideOnly}`}>{messages.filmLength(clock(length))}</span>
          )}
          <UndoButton workId={work.id} />
          {label && <span className={styles.status}>{label}</span>}
          <span className={styles.spacer} />
          <Slot id="M9-2" />
          <Slot id="M9-3" />
          <Slot id="M9-1" />
          {mode === "exporting" && <ExportLine />}
          {made && offline && <OfflineLine refresh={refresh} />}
        </header>
        <div className={styles.cutMain}>
          <div className={styles.center}>
            <Center mode={mode} work={work} />
          </div>
          <div className={styles.rail}>
            <Rail mode={mode} open={inspectorOpen} setOpen={setInspectorOpen} />
          </div>
          <aside className={styles.inspector} data-open={inspectorOpen} aria-label={messages.inspector}>
            <Inspector mode={mode} workId={work.id} tag={work.tag} close={() => setInspectorOpen(false)} />
          </aside>
        </div>
        <Tracks mode={mode} workId={work.id} />
      </div>
    </ActionLock.Provider>
  );
}

// ExportLine is the 2 px line under the top bar while the film exports. The
// export's progress is not in the contract yet: once the project has it
// (exportProgress, the plan's step 1) the line is drawn to its percent.
function ExportLine() {
  return (
    <div className={styles.exportLine} role="progressbar" aria-label={messages.exportProgress}>
      <span />
    </div>
  );
}

// OfflineLine says the network is down, under the top bar, once for the
// page (PRD A.2 网络中断, made film): the preview does not say each shot
// failed meanwhile (app/player.ts). Its 重试 is the top bar's 刷新, which
// M6-5 (#847) completes in useRefresh.
function OfflineLine({ refresh }: { refresh: () => void }) {
  return (
    <div className={styles.offline} role="status">
      <span>{messages.offline}</span>
      <button type="button" className={styles.offlineRetry} onClick={refresh}>
        {messages.retry}
      </button>
    </div>
  );
}

function Center({ mode, work }: { mode: CutMode; work: Project }) {
  if (mode === "generating") return <Slot id="M5-1" />;
  if (mode === "failed") return <Slot id="M5-3" />;
  return <Player workId={work.id} aspect={work.settings.aspect} />;
}

// shownTab is the tab the inspector shows: 分镜 only while a shot is selected.
const shownTab = (tab: InspectorTab, selected: number | null): InspectorTab =>
  tab === "shot" && selected !== null ? "shot" : "assistant";

// The inspector (M8-1): the settings, read only, while the film is being
// made; once it is made, two tabs, 助手 and 分镜. A shot card turns it to 分镜
// (select); 助手 keeps the selection. 1200 wide and more, 分镜 is greyed and
// cannot be clicked until a shot is selected (aria-disabled greys it).
// Narrower, the rail's icons are the tabs, and the head has the tab's name
// and 收起 instead (CSS picks). While the film exports the inspector is grey
// and its tabs cannot be clicked (M9-2): what it shows stays, read only.
function Inspector({ mode, workId, tag, close }: { mode: CutMode; workId: string; tag?: string; close: () => void }) {
  const store = useCutStore();
  const selected = useCut((state) => state.selectedSlot);
  const shown = useCut((state) => shownTab(state.inspectorTab, state.selectedSlot));
  const id = useId();
  // While the film is made: the settings (M5-2). Under 1200 wide the head
  // has a title and 收起, as once it is made (PRD M6-6; the user's decision
  // of 12-04); wider, no head (CSS picks).
  if (isMaking(mode)) {
    return (
      <div className={styles.inspectorBody} data-making>
        <div className={styles.inspectorHead}>
          <span className={styles.inspectorTitle}>{messages.makingInspector}</span>
          <button type="button" className={styles.collapse} onClick={close}>
            {messages.collapse}
          </button>
        </div>
        <Slot id="M5-2" />
      </div>
    );
  }
  const tab = (name: InspectorTab, text: string) => (
    <button
      type="button"
      role="tab"
      id={`${id}-${name}`}
      className={styles.tab}
      aria-selected={shown === name}
      aria-controls={`${id}-panel`}
      aria-disabled={name === "shot" && selected === null}
      disabled={mode === "exporting" || (name === "shot" && selected === null)}
      onClick={() => store.set({ inspectorTab: name })}
    >
      {text}
    </button>
  );
  return (
    <div className={styles.inspectorBody}>
      <div className={styles.inspectorHead}>
        <div role="tablist" aria-label={messages.inspector} className={styles.tabs}>
          {tab("assistant", messages.assistant)}
          {tab("shot", messages.thisShot)}
        </div>
        <span className={styles.inspectorTitle}>{shown === "shot" ? messages.thisShot : messages.assistant}</span>
        <Processing />
        <button type="button" className={styles.collapse} onClick={close}>
          {messages.collapse}
        </button>
      </div>
      <div role="tabpanel" id={`${id}-panel`} aria-labelledby={`${id}-${shown}`} className={styles.inspectorPanel}>
        {shown === "shot" && selected !== null ? (
          <ThisShot workId={workId} slot={selected} />
        ) : (
          <Assistant workId={workId} tag={tag} />
        )}
      </div>
    </div>
  );
}

// PROCESSING_AFTER is how long an edit runs before the inspector's head says 处理中 (M7).
const PROCESSING_AFTER = 1_000;

function Processing() {
  const busy = useCut((state) => state.busy);
  const [late, setLate] = useState(false);
  useEffect(() => {
    if (!busy) return;
    const timer = setTimeout(() => setLate(true), PROCESSING_AFTER);
    return () => {
      clearTimeout(timer);
      setLate(false);
    };
  }, [busy]);
  return busy && late ? <span className={styles.processing}>{messages.processing}</span> : null;
}

// Rail is the inspector folded under 1200 wide (M6-6): while the film is made,
// one button opens the settings; once it is made, the two tabs as icons. One
// opens its tab over the player; pressed again it stays open, and only the
// panel's 收起 closes it (the prototype's railOpen and toggleInsp; while the
// film is made too, the user's decision of 12-04). 分镜 with no shot
// selected is greyed, and a click says to select one first. A shot card
// opens the panel on 分镜, as the prototype's selectClip does; at 1200 wide
// and more the open state shows nothing. While the film exports both icons
// are greyed and cannot be clicked (M9-2).
function Rail({ mode, open, setOpen }: { mode: CutMode; open: boolean; setOpen: (open: boolean) => void }) {
  const store = useCutStore();
  const toast = useToast();
  const selected = useCut((state) => state.selectedSlot);
  const shown = useCut((state) => shownTab(state.inspectorTab, state.selectedSlot));
  const exporting = mode === "exporting";
  useEffect(() => {
    if (selected !== null) setOpen(true);
  }, [selected, setOpen]);
  if (isMaking(mode)) {
    return (
      <button
        type="button"
        className={styles.back}
        title={messages.inspector}
        aria-expanded={open}
        onClick={() => setOpen(true)}
      >
        <PanelRight size={18} />
      </button>
    );
  }
  const turnTo = (tab: InspectorTab) => {
    store.set({ inspectorTab: tab });
    setOpen(true);
  };
  return (
    <>
      <button
        type="button"
        className={styles.railIcon}
        title={messages.assistant}
        aria-label={messages.assistant}
        aria-pressed={open && shown === "assistant"}
        disabled={exporting}
        onClick={() => turnTo("assistant")}
      >
        <MessageSquare size={18} />
      </button>
      <button
        type="button"
        className={styles.railIcon}
        title={messages.thisShot}
        aria-label={messages.thisShot}
        aria-pressed={open && shown === "shot"}
        aria-disabled={selected === null}
        disabled={exporting}
        onClick={() => (selected === null ? toast(messages.pickShotFirst) : turnTo("shot"))}
      >
        <FilmIcon size={18} />
      </button>
    </>
  );
}

// The tracks: parts, music and shots. While the film is being made the
// parts are drawn from the song, the music shows, and the shots say they
// come once it is made (M5-1).
function Tracks({ mode, workId }: { mode: CutMode; workId: string }) {
  const making = isMaking(mode);
  return (
    <div className={styles.tracks}>
      <Slot id="M6-3">
        <Parts workId={workId} making={making} />
      </Slot>
      <MusicTrack workId={workId} making={making} />
      {making ? (
        <Slot id="M6-2">
          <p>{messages.shotsAfterGenerating}</p>
        </Slot>
      ) : (
        <ShotTrack workId={workId} />
      )}
    </div>
  );
}

// Parts stands in for M6-3's blocks until the feature. While the film is
// made the parts cannot be clicked, and each says its length, outlined in
// line 2 with no fill (PRD A.2 生成中态); while it exports neither can be
// clicked (M9-2: the timeline is grey and read only).
function Parts({ workId, making }: { workId: string; making: boolean }) {
  const store = useCutStore();
  const exporting = useCut((state) => state.mode === "exporting");
  const song = useSongStructure(workId, making);
  const timeline = useTimeline(workId, false);
  const parts = (making ? song.data?.parts : timeline.data?.parts) ?? [];
  // An assistant's result held over a block turns the shot track to its part (M8-2).
  const over = useTurnWhileDragging();
  return (
    <div className={styles.parts} data-making={making}>
      {parts.map((part) => (
        <button
          key={part.index}
          type="button"
          className={styles.part}
          disabled={making || exporting}
          onClick={() => store.set({ activePart: part.index, playhead: part.start })}
          {...over(() => store.set({ activePart: part.index }))}
        >
          {part.label}
          {making && <span className={styles.partLength}>{clock(part.end - part.start)}</span>}
        </button>
      ))}
    </div>
  );
}

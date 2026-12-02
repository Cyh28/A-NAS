// 生成设置 (M4-1 to M4-4): the song, the aspect, the film's length and the
// style, each saved as it changes (useSettings). Once generating was asked
// for they are the snapshot and read only.
import { Dialog } from "radix-ui";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

import { chooseFiles } from "../../../lib/pickedFiles";
import type { Catalog, Project } from "../../api/client";
import { useCatalog, useSettings } from "../../app/features";
import { songAudioURL } from "../../app/media";
import { usePreview } from "../../app/resources";
import { clock } from "../../lib/time";
import { messages } from "../../ui/messages";
import { useToast } from "../../ui/Toast";
import venus from "../../ui/venus.module.css";
import { useWindowRoot } from "../../ui/windowRoot";
import styles from "./prepare.module.css";

type Song = Catalog["songs"][number];

const SONG_FORMATS = /\.(mp3|m4a|wav)$/i;
const HIGHLIGHT_SECONDS = 15;

const editable = (work: Project) => work.state === "importing" || work.state === "pending";

// songChangeable says whether the snapshot's song may change after
// generating was asked for (#781): while it is unusable, uploading, queued or
// generating before the film is arranged, or failed for it.
export const songChangeable = (work: Project) =>
  work.settings.song?.status === "unusable" &&
  (work.state === "uploading" ||
    work.state === "queued" ||
    (work.state === "generating" && work.progress.percent === 0) ||
    (work.state === "failed" && work.failure?.reason === "song_unusable"));

// How a row is being listened to (M4-1, A.1): 试听 plays the 15-second
// highlight and offers 听整首; once it is over only 听整首 stays; 听整首
// plays the whole song, 播放中, with 停止. Another row puts this one back.
type Listening = { id: string; mode: "highlight" | "heard" | "whole" };

// useListen plays one song at a time on the page's song preview. It shows
// no progress, only the row's words.
function useListen() {
  const player = usePreview("song");
  const audio = useRef<HTMLAudioElement>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // The highlight waiting to start: its 15 seconds count from when it
  // plays, not from the click, so a slow load does not cut it short.
  const waiting = useRef<string>(undefined);
  const [listening, setListening] = useState<Listening>();
  useEffect(() => () => clearTimeout(timer.current), []);
  const stop = () => {
    clearTimeout(timer.current);
    waiting.current = undefined;
    player.stop();
    setListening(undefined);
  };
  const start = (song: Song, mode: "highlight" | "whole") => {
    const element = audio.current;
    if (!element) return;
    clearTimeout(timer.current);
    waiting.current = mode === "highlight" ? song.id : undefined;
    element.src = songAudioURL(song.id);
    element.currentTime = mode === "whole" ? 0 : song.highlightStart;
    player.play(element);
    setListening({ id: song.id, mode });
  };
  const playing = () => {
    const id = waiting.current;
    if (id === undefined) return;
    waiting.current = undefined;
    timer.current = setTimeout(() => {
      player.stop();
      setListening({ id, mode: "heard" });
    }, HIGHLIGHT_SECONDS * 1000);
  };
  // 试听 again while its highlight plays stops it.
  const highlight = (song: Song) =>
    listening?.id === song.id && listening.mode === "highlight" ? stop() : start(song, "highlight");
  const whole = (song: Song) => start(song, "whole");
  const of = (song: Song) => (listening?.id === song.id ? listening.mode : undefined);
  const element = <audio ref={audio} onPlaying={playing} onEnded={stop} hidden />;
  return { highlight, whole, stop, of, element };
}

/** 配乐 (M4-1): three fixed songs, 音乐库 for the rest by mood, and 导入音乐. */
export function MusicPicker({ work }: { work: Project }) {
  const catalog = useCatalog().data;
  const settings = useSettings(work.id);
  const toast = useToast();
  const listen = useListen();
  const [library, setLibrary] = useState(false);
  const song = work.settings.song;
  // Before generating every setting changes; after, only an unusable song,
  // which is not put back on its own: the member chooses (#781).
  const before = editable(work);
  const open = before || songChangeable(work);
  // The last catalog song chosen: an imported song found unusable before
  // generating goes back to it (这首歌识别不到节拍，换一首).
  const lastGood = useRef<string>(undefined);
  const told = useRef<string>(undefined);
  const { set } = settings;
  useEffect(() => {
    if (song?.source === "builtin" && song.status === "ready") lastGood.current = song.id;
    if (song?.status !== "unusable" || !before || !catalog || told.current === song.id) return;
    told.current = song.id;
    toast(messages.noBeats);
    void set({ builtinSong: lastGood.current ?? catalog.defaults.song });
  }, [song?.id, song?.source, song?.status, before, catalog, toast, set]);

  if (!catalog) return <section className={styles.setting} aria-label={messages.music} />;
  const pinned = catalog.songs.filter((s) => s.pinned);
  const chosenBuiltin = song?.source === "builtin" ? catalog.songs.find((s) => s.id === song.id) : undefined;
  const extra = chosenBuiltin && !chosenBuiltin.pinned ? chosenBuiltin : undefined;
  const choose = (chosen: Song) => {
    setLibrary(false);
    void settings.set({ builtinSong: chosen.id }).then((ok) => {
      if (ok) toast(messages.chosenSong(chosen.title));
    });
  };
  const importMusic = () =>
    chooseFiles({ accept: "audio/mpeg,audio/mp4,audio/wav,.mp3,.m4a,.wav", multiple: false }, ([file]) => {
      if (!file) return;
      if (!SONG_FORMATS.test(file.name)) return toast(messages.songFormat);
      // The same file again is the same song: found unusable, it is said again.
      told.current = undefined;
      void settings.importSong(file);
    });
  const row = (item: Song) => (
    <SongRow
      key={item.id}
      song={item}
      chosen={song?.source === "builtin" && song.id === item.id}
      disabled={!open}
      listen={listen}
      onChoose={() => choose(item)}
    />
  );
  return (
    <section className={styles.setting} aria-label={messages.music}>
      <h3>
        {messages.music}
        <small>{messages.musicNote}</small>
      </h3>
      {listen.element}
      <div role="radiogroup" aria-label={messages.music} className={styles.songs}>
        {pinned.map((item) => row(item))}
        {extra && row(extra)}
        {song?.source === "imported" && (
          <div role="radio" aria-checked className={styles.song} tabIndex={0}>
            <span className={styles.songTitle}>{song.title}</span>
            <span className={styles.muted}>
              {song.status === "analysing"
                ? messages.analysingBeats
                : song.status === "unusable"
                  ? messages.unusableSong
                  : `${messages.importedSong}·${clock(song.duration ?? 0)}`}
            </span>
          </div>
        )}
      </div>
      {open && (
        <div className={styles.settingActions}>
          <button type="button" className={styles.link} onClick={() => setLibrary(true)}>
            {messages.library}
          </button>
          <button type="button" className={styles.link} onClick={importMusic}>
            {messages.importMusic}
          </button>
        </div>
      )}
      {library && (
        <Library songs={catalog.songs} onClose={() => setLibrary(false)}>
          {(item) => row(item)}
        </Library>
      )}
    </section>
  );
}

function SongRow({
  song,
  chosen,
  disabled,
  listen,
  onChoose,
}: {
  song: Song;
  chosen: boolean;
  disabled: boolean;
  listen: ReturnType<typeof useListen>;
  onChoose: () => void;
}) {
  const mode = listen.of(song);
  return (
    <div className={styles.song} data-chosen={chosen || undefined}>
      <button
        type="button"
        className={styles.listen}
        aria-label={mode === "highlight" ? messages.stopListening(song.title) : messages.listen(song.title)}
        onClick={() => listen.highlight(song)}
      >
        {mode === "highlight" ? "■" : "▶"}
      </button>
      <button
        type="button"
        role="radio"
        aria-checked={chosen}
        className={styles.songTitle}
        disabled={disabled}
        onClick={onChoose}
      >
        {song.title}
      </button>
      <span className={styles.tag}>{song.mood}</span>
      <span className={styles.listening}>
        {mode === "highlight" && <span className={styles.muted}>{messages.listening}</span>}
        {mode === "whole" && <span className={styles.muted}>{messages.playing}</span>}
        {(mode === "highlight" || mode === "heard") && (
          <button type="button" className={styles.link} onClick={() => listen.whole(song)}>
            {messages.whole}
          </button>
        )}
        {mode === "whole" && (
          <button type="button" className={styles.link} onClick={listen.stop}>
            {messages.stop}
          </button>
        )}
      </span>
      <span className={styles.muted}>{clock(song.duration)}</span>
    </div>
  );
}

// Library is 音乐库: every song of the catalog, grouped by mood.
function Library({
  songs,
  onClose,
  children,
}: {
  songs: Song[];
  onClose: () => void;
  children: (song: Song) => ReactNode;
}) {
  const container = useWindowRoot();
  // The five categories in their order; one without songs is left out.
  const moods = messages.moods.filter((mood) => songs.some((song) => song.mood === mood));
  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <Dialog.Portal container={container?.current}>
        <Dialog.Overlay className={venus.dialogBackdrop} />
        <Dialog.Content className={`${venus.dialog} ${styles.library}`} aria-describedby={undefined}>
          <Dialog.Title>{messages.library}</Dialog.Title>
          {moods.map((mood) => (
            <section key={mood} aria-label={mood}>
              <h4>{mood}</h4>
              {songs.filter((song) => song.mood === mood).map(children)}
            </section>
          ))}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

/** 比例 (M4-2): by the selected files until the member chooses one. */
export function AspectPicker({ work }: { work: Project }) {
  const catalog = useCatalog().data;
  const settings = useSettings(work.id);
  const { aspect, aspectMode } = work.settings;
  return (
    <section className={styles.setting} aria-label={messages.aspect}>
      <h3>
        {messages.aspect}
        <small>{aspectMode === "auto" ? messages.autoAspect : messages.manualAspect}</small>
      </h3>
      <div role="radiogroup" aria-label={messages.aspect} className={styles.segments}>
        {catalog?.aspects.map((item) => (
          <button
            key={item.id}
            type="button"
            role="radio"
            aria-checked={aspect === item.id}
            disabled={!editable(work)}
            onClick={() => void settings.set({ aspect: item.id })}
          >
            <span className={styles.shape} data-portrait={item.id === "9:16" || undefined} />
            {item.label}
          </button>
        ))}
      </div>
    </section>
  );
}

/** 成片长度 (M4-3): read only, the song's verse and chorus. */
export function FilmLength({ work }: { work: Project }) {
  const length = work.settings.filmDuration;
  return (
    <section className={styles.setting} aria-label={messages.filmLength}>
      <h3>{messages.filmLength}</h3>
      <p className={styles.muted}>{length ? messages.filmLengthValue(clock(length)) : messages.filmLengthPending}</p>
    </section>
  );
}

const CUSTOM = "custom";
const SAVE_AFTER = 800;

/** 剪辑风格 (M4-4): the presets and 自定义, whose words are saved as they are written. */
export function StylePicker({ work }: { work: Project }) {
  const catalog = useCatalog().data;
  const settings = useSettings(work.id);
  const { style, styleText = "" } = work.settings;
  const [text, setText] = useState(styleText);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // The words not saved yet: leaving the field, as to click 开始生成, or
  // the page saves them at once rather than lose them. 开始生成 waits for
  // that save (useSettings).
  const unsaved = useRef<string>(undefined);
  const { set } = settings;
  const save = useCallback(() => {
    clearTimeout(timer.current);
    const value = unsaved.current;
    unsaved.current = undefined;
    if (value !== undefined) void set({ styleText: value });
  }, [set]);
  useEffect(() => save, [save]);
  const open = editable(work);
  const write = (value: string) => {
    setText(value);
    unsaved.current = value;
    clearTimeout(timer.current);
    timer.current = setTimeout(save, SAVE_AFTER);
  };
  const presets = [...(catalog?.styles ?? []), { id: CUSTOM, label: messages.customStyle }];
  return (
    <section className={styles.setting} aria-label={messages.style}>
      <h3>{messages.style}</h3>
      <div role="radiogroup" aria-label={messages.style} className={styles.segments}>
        {presets.map((item) => (
          <button
            key={item.id}
            type="button"
            role="radio"
            aria-checked={style === item.id}
            disabled={!open}
            onClick={() => void settings.set({ style: item.id })}
          >
            {item.label}
          </button>
        ))}
      </div>
      {style === CUSTOM && (
        <textarea
          className={styles.styleText}
          aria-label={messages.customStyle}
          placeholder={messages.customPlaceholder}
          maxLength={10_000}
          value={text}
          disabled={!open}
          onChange={(event) => write(event.target.value)}
          onBlur={save}
        />
      )}
    </section>
  );
}

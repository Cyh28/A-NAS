// Dragging a candidate onto a shot card (M8-2): the assistant's candidates
// write this format and the shot track reads it, so neither knows the other.
// Dropped on a card, the track replaces that shot through useEditor.
const TYPE = "application/x-venus-candidate";

export interface DraggedCandidate {
  beat: string; // the beat to put in, as useEditor's replace takes it
  at?: number; // where the search hit, seconds into the video: the shot is cut around it
}

/** Starts a candidate's drag (dragstart): what the drop reads. */
export function dragCandidate(data: Pick<DataTransfer, "setData" | "effectAllowed">, candidate: DraggedCandidate) {
  data.setData(TYPE, JSON.stringify(candidate));
  data.effectAllowed = "copy";
}

/**
 * Whether a drag carries a candidate. While it is over a card the browser
 * shows only the types, not the data, so dragover asks this.
 */
export const carriesCandidate = (data: Pick<DataTransfer, "types">) => Array.from(data.types).includes(TYPE);

/** The candidate a drop carries, or undefined for anything else dropped. */
export function droppedCandidate(data: Pick<DataTransfer, "getData">): DraggedCandidate | undefined {
  const text = data.getData(TYPE);
  if (!text) return undefined;
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return undefined;
  }
  if (typeof value !== "object" || value === null) return undefined;
  const { beat, at } = value as Record<string, unknown>;
  if (typeof beat !== "string" || (at !== undefined && typeof at !== "number")) return undefined;
  return at === undefined ? { beat } : { beat, at };
}

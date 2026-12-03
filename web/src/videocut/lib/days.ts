// Days of a trip as the pages show them (docs/specs/venus-start-prepare.md,
// 作品): a file's day is the date of its takenAt, which the browser wrote in
// the offset where it was shot (lib/localRead.ts), so it is that place's
// day. The server names projects by the same rule (domain.VenusName); this
// is for the start page's list before there is a project.
import { messages } from "../ui/messages";

/** The day a file was shot, as 2026-11-02; undefined without a time. */
export const dayOf = (takenAt: string | undefined) =>
  takenAt && /^\d{4}-\d\d-\d\d/.test(takenAt) ? takenAt.slice(0, 10) : undefined;

/** 11-02至11-07·6天, 11-02·1天, with years where the days cross one, or 未知日期. */
export function daysName(takenAt: readonly (string | undefined)[]): string {
  const days = [...new Set(takenAt.map(dayOf).filter((day): day is string => day !== undefined))].sort();
  if (days.length === 0) return messages.unknownDay;
  const first = days[0];
  const last = days[days.length - 1];
  const short = (day: string) => (first.slice(0, 4) === last.slice(0, 4) ? day.slice(5) : day);
  const count = messages.dayCount(days.length);
  return first === last ? `${short(first)}·${count}` : `${messages.dayRange(short(first), short(last))}·${count}`;
}

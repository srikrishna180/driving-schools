/**
 * Stored times are wall-clock in the school's timezone — "2026-08-27T09:00"
 * — not UTC instants.
 *
 * So: never `new Date(stored)`. There is no zone in the string, so the
 * browser would guess the viewer's and shift every time shown. These
 * format the string directly, which is also why the server and the client
 * render identically and hydration stays stable.
 */
export function clockOf(naive: string): string {
  // A bare clock is returned unchanged. Returning "" for it meant every
  // slot in the list rendered as "12:00 AM" — formatTime read the empty
  // string as hour zero, and the whole day looked like midnight.
  const [date, clock] = naive.split("T");
  return clock ?? date ?? "";
}

/** "09:00" -> "9:00 AM" */
export function formatTime(clock: string): string {
  if (!clock) return "";
  const [h = "0", m = "00"] = clock.split(":");
  const hour = Number(h);
  const suffix = hour < 12 ? "AM" : "PM";
  const twelve = hour % 12 === 0 ? 12 : hour % 12;
  return `${twelve}:${m} ${suffix}`;
}

const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

/**
 * "2026-12-10" -> "Thu 10 Dec 2026".
 *
 * Built with Date.UTC and read back with the UTC getters, so the date is
 * treated as a plain calendar date. Using the local constructor would roll
 * it back a day for anyone west of the school.
 */
export function formatDateLong(date: string): string {
  const [y, m, d] = date.split("-").map(Number);
  if (!y || !m || !d) return date;
  const at = new Date(Date.UTC(y, m - 1, d));
  return `${DAYS[at.getUTCDay()]} ${d} ${MONTHS[m - 1]} ${y}`;
}

/** "2026-12-10T09:00" -> "Thu 10 Dec, 9:00 AM" */
export function formatDateTime(naive: string): string {
  const [date = "", clock = ""] = naive.split("T");
  const [y, m, d] = date.split("-").map(Number);
  if (!y || !m || !d) return naive;
  const at = new Date(Date.UTC(y, m - 1, d));
  return `${DAYS[at.getUTCDay()]} ${d} ${MONTHS[m - 1]}, ${formatTime(clock)}`;
}

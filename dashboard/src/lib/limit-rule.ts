export type Timing = {
  minutes: number | null;
  days: number;
  rest: { start: number; end: number } | null;
};

const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789";
const validTime = (t: number) => Number.isInteger(t) && t >= 0 && t < 1440;

export function parseTime(value: string) {
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(value)) return null;
  return Number(value.slice(0, 2)) * 60 + Number(value.slice(3));
}

// Version 1. Only numeric settings cross between devices. This checksum is
// for typing errors, not authentication. Never attach a phone or account ID.
export function timingCode({ minutes, days, rest }: Timing) {
  if (!Number.isInteger(days) || days < 1 || days > 127 ||
      (minutes === null && !rest) ||
      (minutes !== null && (!Number.isInteger(minutes) || minutes < 1 || minutes > 1440)) ||
      (rest && (!validTime(rest.start) || !validTime(rest.end) || rest.start === rest.end))) return null;

  const start = rest ? rest.start + 1 : 0;
  const end = rest ? rest.end + 1 : 0;
  const payload = 2 ** 39 + ((days * 1441 + (minutes ?? 0)) * 1441 + start) * 1441 + end;
  let body = "";
  let check = 0;
  for (let position = 7; position >= 0; position--) {
    const digit = Math.floor(payload / 32 ** position) % 32;
    body += alphabet[digit];
    check = (check * 3 + digit) % 32;
  }
  return body.slice(0, 3) + "-" + body.slice(3, 6) + "-" + body.slice(6) + alphabet[check];
}

export function restIntervals(days: number, day: number, rest: NonNullable<Timing["rest"]>) {
  const intervals: [number, number][] = [];
  if (rest.start > rest.end && rest.end > 0 && (days & (1 << ((day + 6) % 7)))) {
    intervals.push([0, rest.end]);
  }
  if (days & (1 << day)) intervals.push([rest.start, rest.start > rest.end ? 1440 : rest.end]);
  return intervals;
}

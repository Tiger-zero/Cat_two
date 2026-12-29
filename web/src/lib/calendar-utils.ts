import { APP_TIME_ZONE, calendarDate, inAppTimeZone, parseAppDateTime } from "@/lib/time-zone";

export const MONTH_DATE_FORMAT = "YYYY-MM" as const;
export const ISO_DATE_FORMAT = "YYYY-MM-DD" as const;

export const getToday = (): string => inAppTimeZone().format(ISO_DATE_FORMAT);
export const getCurrentMonth = (): string => inAppTimeZone().format(MONTH_DATE_FORMAT);

export const addMonths = (date: string, count: number): string => calendarDate(date).add(count, "month").format(MONTH_DATE_FORMAT);

/** "August 2026" for `YYYY-MM`, in the viewer's language. */
export const formatMonthLabel = (month: string, locale: string): string =>
  calendarDate(month).toDate().toLocaleString(locale, { timeZone: APP_TIME_ZONE, year: "numeric", month: "long" });

/**
 * The Shanghai midnight named by `YYYY-MM-DD`, or undefined for anything else — including
 * dates JS would silently roll forward (2026-02-30 → March 2).
 */
export const parseLocalDate = (value: string): Date | undefined => parseAppDateTime(`${value} 00:00:00`);

/** A half-open `[start, end)` window in epoch seconds, based on the Shanghai calendar. */
export interface LocalTimestampRange {
  startTimestamp: number;
  endTimestamp: number;
}

const toRange = (start: Date, end: Date): LocalTimestampRange => ({
  startTimestamp: Math.floor(start.getTime() / 1000),
  endTimestamp: Math.floor(end.getTime() / 1000),
});

/** Resolve the next local midnight separately for historical offset changes. */
export const getLocalDayTimestampRange = (value: string): LocalTimestampRange | undefined => {
  const start = parseLocalDate(value);
  if (!start) return undefined;
  const end = parseLocalDate(calendarDate(value).add(1, "day").format(ISO_DATE_FORMAT));
  return end && toRange(start, end);
};

export function parseCreatedRange(value: string) {
  const parts = value.split("..");
  if (parts.length !== 2) return undefined;
  return createdDates(parts[0], parts[1]);
}

export function createdDates(startDate: string, endDate = startDate) {
  if (!parseLocalDate(startDate) || endDate < startDate || (endDate !== startDate && !parseLocalDate(endDate))) return undefined;
  return { startDate, endDate };
}

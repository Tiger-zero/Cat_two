/** Memo counts keyed by ISO date (YYYY-MM-DD). */
export type CalendarData = Record<string, number>;

export interface CalendarDayCell {
  date: string;
  count: number;
  /** False for the leading/trailing days that pad a single month. */
  isCurrentMonth: boolean;
  isFuture: boolean;
  isToday: boolean;
  isSelected: boolean;
}

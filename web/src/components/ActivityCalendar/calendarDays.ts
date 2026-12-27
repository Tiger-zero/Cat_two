import { useMemo } from "react";
import { useInstance } from "@/contexts/InstanceContext";
import { ISO_DATE_FORMAT } from "@/lib/calendar-utils";
import { calendarDate } from "@/lib/time-zone";
import type { CalendarData, CalendarDayCell } from "./types";

interface CalendarParams {
  /** Omit the month for ten weeks ending with the week containing today. */
  month?: string;
  data: CalendarData;
  today: string;
  selectedDate?: string;
}

export const buildCalendarDays = ({
  month,
  data,
  today,
  selectedDate,
  weekStartDayOffset,
}: CalendarParams & { weekStartDayOffset: number }): CalendarDayCell[] => {
  const anchor = calendarDate(month ?? today);
  // The instance uses -1 for Saturday, 0 for Sunday and 1 for Monday.
  const leading = (anchor.day() - weekStartDayOffset + 7) % 7;
  const start = anchor.subtract(leading + (month ? 0 : 9 * 7), "day");
  const length = month ? Math.ceil((leading + anchor.daysInMonth()) / 7) * 7 : 70;

  return Array.from({ length }, (_, index) => {
    const date = start.add(index, "day").format(ISO_DATE_FORMAT);
    return {
      date,
      count: data[date] ?? 0,
      isCurrentMonth: !month || date.startsWith(month),
      isFuture: date > today,
      isToday: date === today,
      isSelected: date === selectedDate,
    };
  });
};

export const useCalendarDays = ({ month, data, today, selectedDate }: CalendarParams) => {
  const { weekStartDayOffset } = useInstance().generalSetting;
  return useMemo(
    () => buildCalendarDays({ month, data, today, selectedDate, weekStartDayOffset }),
    [month, data, today, selectedDate, weekStartDayOffset],
  );
};

/** Center each month under its weeks, reserving two columns for even a one-day month at either edge. */
export const getMonthSpans = (days: CalendarDayCell[]) => {
  const ends = new Map<string, number>();
  for (const [index, day] of days.entries()) {
    if (!day.isFuture) ends.set(day.date.slice(0, 7), index + 1);
  }
  const columns = days.length / 7;
  let start = 0;
  return Array.from(ends, ([month, end], index) => {
    const remaining = ends.size - index - 1;
    const limit = columns - remaining * 2;
    const stop = remaining ? Math.min(limit, Math.max(start + 2, Math.round(end / 7))) : columns;
    const span = stop - start;
    start = stop;
    return { month, span };
  });
};

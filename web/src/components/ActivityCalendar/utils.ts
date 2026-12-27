import { calendarDate } from "@/lib/time-zone";
import type { useTranslate } from "@/utils/i18n";

export type TranslateFunction = ReturnType<typeof useTranslate>;

const WEEKDAYS = [
  "common.days.sun",
  "common.days.mon",
  "common.days.tue",
  "common.days.wed",
  "common.days.thu",
  "common.days.fri",
  "common.days.sat",
] as const;

export const getTooltipText = (count: number, date: string, t: TranslateFunction): string => {
  return t("memo.count-memos-in-date", {
    count,
    date: `${date} ${t(WEEKDAYS[calendarDate(date).day()])}`,
  });
};

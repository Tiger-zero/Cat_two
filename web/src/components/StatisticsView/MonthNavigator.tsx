import { Button, Tooltip } from "@usememos/ui";
import { ChevronLeftIcon, ChevronRightIcon, LayoutGridIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { CalendarDayCell } from "@/components/ActivityCalendar";
import { getMonthSpans } from "@/components/ActivityCalendar/calendarDays";
import { addMonths, formatMonthLabel } from "@/lib/calendar-utils";
import { APP_TIME_ZONE, calendarDate } from "@/lib/time-zone";
import { useTranslate } from "@/utils/i18n";

interface Props {
  visibleMonth?: string;
  today: string;
  days: CalendarDayCell[];
  onMonthChange: (month?: string, focusGrid?: boolean) => void;
}

export const MonthNavigator = ({ visibleMonth, today, days, onMonthChange }: Props) => {
  const { i18n } = useTranslation();
  const t = useTranslate();
  const buttons =
    "mu-caption mu-focus min-w-0 cursor-pointer rounded-mu-md border border-transparent px-1 py-1 text-mu-text-secondary/70 light:text-mu-text-secondary hover:bg-mu-hover hover:text-mu-text light:hover:text-mu-text hover:underline underline-offset-4";
  if (!visibleMonth) {
    const shortMonth = new Intl.DateTimeFormat(i18n.language, { month: "short", timeZone: APP_TIME_ZONE });
    return (
      <nav className="mt-1 grid h-8 grid-cols-10 items-center" aria-label={t("common.month-navigation")}>
        {getMonthSpans(days).map(({ month, span }) => (
          <button
            key={month}
            type="button"
            className={`${buttons} justify-self-center`}
            style={{ gridColumn: `span ${span}` }}
            aria-label={formatMonthLabel(month, i18n.language)}
            onClick={(event) => onMonthChange(month, event.detail === 0)}
          >
            {shortMonth.format(calendarDate(month).toDate())}
          </button>
        ))}
      </nav>
    );
  }

  const label = formatMonthLabel(visibleMonth, i18n.language);
  const nextMonth = addMonths(visibleMonth, 1);
  const currentMonth = today.slice(0, 7);
  return (
    <nav className="mt-1 flex h-8 items-center justify-between" aria-label={t("common.month-navigation")}>
      <Tooltip.Root>
        <Tooltip.Trigger
          render={
            <Button
              variant="ghost"
              size="xs"
              onClick={() => onMonthChange(addMonths(visibleMonth, -1))}
              aria-label={t("common.previous-month")}
              icon={<ChevronLeftIcon className="rtl:rotate-180" />}
            />
          }
        />
        <Tooltip.Popup>{t("common.previous-month")}</Tooltip.Popup>
      </Tooltip.Root>
      <Tooltip.Root>
        <Tooltip.Trigger
          render={
            <button
              type="button"
              className={`${buttons} flex items-center gap-1.5`}
              aria-label={`${label} · ${t("common.calendar-back-to-recent")}`}
              onClick={(event) => onMonthChange(undefined, event.detail === 0)}
            >
              <span className="truncate" aria-live="polite">
                {label}
              </span>
              <LayoutGridIcon className="mu-icon-sm" />
            </button>
          }
        />
        <Tooltip.Popup>{t("common.calendar-back-to-recent")}</Tooltip.Popup>
      </Tooltip.Root>
      <Tooltip.Root>
        <Tooltip.Trigger
          render={
            <Button
              variant="ghost"
              size="xs"
              onClick={(event) => onMonthChange(nextMonth, event.detail === 0 && nextMonth === currentMonth)}
              className="disabled:border-transparent disabled:bg-transparent disabled:opacity-35"
              disabled={visibleMonth >= currentMonth}
              aria-label={t("common.next-month")}
              icon={<ChevronRightIcon className="rtl:rotate-180" />}
            />
          }
        />
        <Tooltip.Popup>{t("common.next-month")}</Tooltip.Popup>
      </Tooltip.Root>
    </nav>
  );
};

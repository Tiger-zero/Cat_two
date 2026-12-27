import { type KeyboardEvent, type ReactNode, useMemo, useState } from "react";
import { ISO_DATE_FORMAT } from "@/lib/calendar-utils";
import { calendarDate } from "@/lib/time-zone";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/utils/i18n";
import { CalendarCell } from "./CalendarCell";
import type { CalendarDayCell } from "./types";
import { getTooltipText } from "./utils";

interface CalendarGridProps {
  days: CalendarDayCell[];
  month?: string;
  children?: ReactNode;
  onClick?: (date: string) => void;
  onNavigate?: (date: string) => void;
}

export const CalendarGrid = ({ days, month, onClick, onNavigate, children }: CalendarGridProps) => {
  const t = useTranslate();
  const labels = useMemo(() => new Map(days.map((day) => [day.date, getTooltipText(day.count, day.date, t)])), [days, t]);
  const [hovered, setHovered] = useState<string>();
  const [focused, setFocused] = useState(false);
  const [cursor, setCursor] = useState<string>();
  const available = days.filter((day) => day.isCurrentMonth && !day.isFuture);
  const current =
    available.find((day) => day.date === cursor) ??
    available.find((day) => day.isSelected) ??
    available.find((day) => day.isToday) ??
    available[0];

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const date = (event.target as HTMLElement).dataset.date;
    if (!date || event.altKey || event.ctrlKey || event.metaKey) return;
    const horizontal = month ? 1 : 7;
    const vertical = month ? 7 : 1;
    const delta = { ArrowLeft: -horizontal, ArrowRight: horizontal, ArrowUp: -vertical, ArrowDown: vertical };
    let target: string;
    if (event.key === "Home" || event.key === "End") {
      target = available[event.key === "Home" ? 0 : available.length - 1].date;
    } else if (month && (event.key === "PageUp" || event.key === "PageDown")) {
      target = calendarDate(date)
        .add(event.key === "PageUp" ? -1 : 1, "month")
        .format(ISO_DATE_FORMAT);
    } else if (Object.hasOwn(delta, event.key)) {
      target = calendarDate(date)
        .add(delta[event.key as keyof typeof delta], "day")
        .format(ISO_DATE_FORMAT);
    } else {
      return;
    }
    event.preventDefault();
    setHovered(undefined);
    const button = event.currentTarget.querySelector<HTMLButtonElement>(`[data-date="${target}"]`);
    if (button) {
      button.focus();
      setFocused(true);
    } else if (month) {
      onNavigate?.(target);
    }
  };

  const tiles = (
    <div
      role="group"
      aria-label={month ? t("common.calendar-for-month", { month }) : t("common.calendar-recent")}
      className={cn(
        "grid h-[clamp(168px,65cqw,196px)] w-full select-none",
        month ? "grid-cols-7 auto-rows-fr" : "grid-flow-col grid-cols-10 grid-rows-7",
        !onClick && "h-40",
      )}
      onKeyDown={handleKeyDown}
      onFocus={(event) => {
        setCursor(event.target.dataset.date);
        setFocused(event.target.matches(":focus-visible"));
      }}
      onBlur={() => setFocused(false)}
    >
      {days.map((day) => (
        <CalendarCell
          key={day.date}
          day={day}
          overview={!month}
          label={labels.get(day.date)!}
          onHover={setHovered}
          tabIndex={current === day ? 0 : -1}
          onClick={onClick}
        />
      ))}
    </div>
  );

  if (!onClick) return tiles;
  const preview = hovered ?? (focused ? cursor : undefined);
  return (
    <>
      {tiles}
      {children}
      {/* Reserve the caption below month navigation. Each button already announces its own label. */}
      <div aria-hidden="true" className="mu-caption h-5 text-center text-mu-primary">
        {preview && labels.get(preview)}
      </div>
    </>
  );
};

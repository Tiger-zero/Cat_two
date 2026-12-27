import { memo } from "react";
import { getChipClassName } from "./cellStyles";
import type { CalendarDayCell } from "./types";

interface CalendarCellProps {
  day: CalendarDayCell;
  overview: boolean;
  label: string;
  onHover: (date?: string) => void;
  tabIndex: number;
  onClick?: (date: string) => void;
}

export const CalendarCell = memo(({ day, overview, label, tabIndex, onClick, onHover }: CalendarCellProps) => {
  const tile = <span aria-hidden="true" className={getChipClassName(day, overview)} />;
  if (!day.isCurrentMonth || !onClick) {
    return <div className="flex items-center justify-center">{tile}</div>;
  }

  return (
    <button
      type="button"
      className="group/day mu-focus flex w-full cursor-pointer items-center justify-center rounded-mu-sm border border-transparent p-0 disabled:cursor-default"
      data-date={day.date}
      onPointerEnter={(event) => {
        if (event.pointerType !== "touch" && !day.isFuture) onHover(day.date);
      }}
      onPointerLeave={() => onHover()}
      onClick={() => onClick(day.date)}
      tabIndex={tabIndex}
      aria-label={label}
      aria-pressed={day.isSelected}
      aria-current={day.isToday ? "date" : undefined}
      disabled={day.isFuture}
    >
      {tile}
    </button>
  );
});

CalendarCell.displayName = "CalendarCell";

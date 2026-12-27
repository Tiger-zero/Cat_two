import { cn } from "@/lib/utils";
import type { CalendarDayCell } from "./types";

export const getChipClassName = (day: CalendarDayCell, overview: boolean) => {
  const available = day.isCurrentMonth && !day.isFuture;
  return cn(
    "block aspect-square border border-transparent forced-colors:border-[GrayText]",
    overview ? "w-[clamp(13px,6.5cqw,20px)] rounded-[4px]" : "w-[clamp(18px,8.8cqw,26px)] rounded-mu-md",
    available && day.count > 0
      ? "bg-[var(--memos-activity-recorded,var(--mu-selected))] contrast-more:border-[color:var(--memos-activity-recorded-edge)] forced-colors:bg-[ButtonText] forced-colors:forced-color-adjust-none"
      : "bg-[var(--memos-activity-empty,var(--mu-well))]",
    !available && "opacity-30",
    available && "outline-offset-2 outline-[color:var(--memos-activity-selected,var(--mu-accent))]",
    available &&
      (day.isSelected
        ? "outline-2 outline-solid"
        : "group-hover/day:outline-1 group-hover/day:outline-solid group-focus-visible/day:outline-2 group-focus-visible/day:outline-solid"),
  );
};

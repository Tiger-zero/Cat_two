import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { CalendarGrid, useCalendarDays } from "@/components/ActivityCalendar";
import { useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { useDateFilterNavigation } from "@/hooks";
import { getLocalDayTimestampRange, getToday, parseLocalDate } from "@/lib/calendar-utils";
import type { StatisticsData } from "@/types/statistics";
import { MonthNavigator } from "./MonthNavigator";

interface Props {
  statisticsData: StatisticsData;
  destination?: string;
  onDateSelect?: () => void;
}

function useToday() {
  const [today, setToday] = useState(getToday);
  useEffect(() => {
    const refresh = () => setToday(getToday());
    const midnight = getLocalDayTimestampRange(today)!.endTimestamp * 1000;
    const timer = window.setTimeout(refresh, midnight - Date.now());
    window.addEventListener("focus", refresh);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("focus", refresh);
    };
  }, [today]);
  return today;
}

const StatisticsView = ({ statisticsData, destination, onDateSelect }: Props) => {
  const { activityStats } = statisticsData;
  const { filters } = useMemoFilterContext();
  const navigateToDateFilter = useDateFilterNavigation(destination);
  const dateFilter = filters.find((filter) => filter.factor === "displayTime")?.value;
  const selectedDate = dateFilter && parseLocalDate(dateFilter) ? dateFilter : undefined;
  const today = useToday();
  const [calendar, setCalendar] = useState(() => ({ selectedDate, visibleMonth: selectedDate?.slice(0, 7) }));
  const { visibleMonth } = calendar;
  const days = useCalendarDays({ month: visibleMonth, data: activityStats, today, selectedDate });

  // Picking a tile in the overview keeps it open. History may restore a day outside those ten weeks.
  if (calendar.selectedDate !== selectedDate) {
    const reveal = selectedDate && (visibleMonth || !days.some((day) => day.isSelected));
    setCalendar({ selectedDate, visibleMonth: reveal ? selectedDate.slice(0, 7) : visibleMonth });
  }

  // A keyboard switch replaces the focused button. Restore focus after the new grid mounts.
  const panel = useRef<HTMLDivElement>(null);
  const pendingFocus = useRef<string | null>(null);
  useLayoutEffect(() => {
    if (pendingFocus.current) {
      panel.current?.querySelector<HTMLButtonElement>(pendingFocus.current)?.focus();
      pendingFocus.current = null;
    }
  }, [visibleMonth]);

  const changeMonth = (month?: string, focusGrid = false) => {
    if (focusGrid) pendingFocus.current = '[data-date][tabindex="0"]';
    setCalendar({ selectedDate, visibleMonth: month });
  };
  const navigateDay = (date: string) => {
    const target = date > today ? today : date;
    if (target.startsWith(visibleMonth ?? "")) return;
    pendingFocus.current = `[data-date="${target}"]`;
    changeMonth(target.slice(0, 7));
  };

  const selectDay = useCallback(
    (date: string) => {
      navigateToDateFilter(date);
      onDateSelect?.();
    },
    [navigateToDateFilter, onDateSelect],
  );

  return (
    <div className="@container w-full animate-fade-in">
      <div className="memos-panel group flex w-full flex-col px-0 py-2 text-mu-text-secondary @min-[258px]:px-2 @min-[266px]:px-3">
        <div className="@container" ref={panel}>
          <CalendarGrid days={days} month={visibleMonth} onClick={selectDay} onNavigate={navigateDay}>
            <MonthNavigator visibleMonth={visibleMonth} days={days} today={today} onMonthChange={changeMonth} />
          </CalendarGrid>
        </div>
      </div>
    </div>
  );
};

export default StatisticsView;

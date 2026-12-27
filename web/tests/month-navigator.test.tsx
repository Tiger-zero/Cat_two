import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { buildCalendarDays } from "@/components/ActivityCalendar/calendarDays";
import { MonthNavigator } from "@/components/StatisticsView/MonthNavigator";

const today = "2026-09-02";
const days = buildCalendarDays({ today, weekStartDayOffset: 1, data: {} });

describe("MonthNavigator", () => {
  it("opens a month from the overview and returns with the center button", () => {
    const onMonthChange = vi.fn();
    const props = { days, today, onMonthChange };
    const { rerender } = render(<MonthNavigator {...props} />);
    fireEvent.click(screen.getByRole("button", { name: "August 2026" }));
    expect(onMonthChange).toHaveBeenCalledWith("2026-08", true);

    rerender(<MonthNavigator {...props} visibleMonth="2026-08" />);
    fireEvent.click(screen.getByRole("button", { name: "Previous month" }));
    expect(onMonthChange).toHaveBeenCalledWith("2026-07");
    fireEvent.click(screen.getByRole("button", { name: "Next month" }));
    expect(onMonthChange).toHaveBeenCalledWith("2026-09", true);

    rerender(<MonthNavigator {...props} visibleMonth="2026-09" />);
    expect(screen.getByRole("button", { name: "Next month" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: /Back to the last ten weeks/ }));
    expect(onMonthChange).toHaveBeenLastCalledWith(undefined, true);
  });
});

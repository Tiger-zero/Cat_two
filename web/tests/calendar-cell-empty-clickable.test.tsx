import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { CalendarGrid } from "@/components/ActivityCalendar";
import { buildCalendarDays } from "@/components/ActivityCalendar/calendarDays";

const today = "2025-05-16";
const data = { "2025-05-11": 1, "2025-05-12": 2, "2025-05-13": 3, "2025-05-14": 4, "2025-05-15": 40 };
const getDays = (month?: string, selectedDate?: string) => buildCalendarDays({ month, selectedDate, data, today, weekStartDayOffset: 1 });
const getDay = (date: string) => screen.getByRole("button", { name: new RegExp(date) });

describe.each([undefined, "2025-05"])("calendar grid (month %s)", (month) => {
  it("shows only plain color tiles and exposes dates and counts to assistive technology", () => {
    const onClick = vi.fn();
    render(<CalendarGrid days={getDays(month)} month={month} onClick={onClick} />);
    const group = screen.getByRole("group");
    expect(group.textContent).toBe("");
    const days = screen.getAllByRole("button");
    expect(days).toHaveLength(month ? 31 : 70);
    expect(days.filter((day) => day.tabIndex === 0)).toEqual([getDay(today)]);
    expect(getDay(today)).toHaveAttribute("aria-current", "date");
    expect(getDay(today)).toHaveAccessibleName(/0 notes/);
    for (const day of days) {
      expect(day.childElementCount).toBe(1);
      expect(day.firstElementChild).toHaveClass("aspect-square");
      expect(day.firstElementChild).toBeEmptyDOMElement();
      expect(day).not.toHaveClass("aspect-square");
    }
    fireEvent.click(getDay(today));
    fireEvent.click(getDay("2025-05-12"));
    expect(onClick.mock.calls).toEqual([[today], ["2025-05-12"]]);
    expect(getDay("2025-05-17")).toBeDisabled();
    fireEvent.click(getDay("2025-05-17"));
    expect(onClick).toHaveBeenCalledTimes(2);
  });

  it("uses one fill for every positive count and keeps that fill under selection", () => {
    const { rerender } = render(<CalendarGrid days={getDays(month, "2025-05-14")} month={month} onClick={vi.fn()} />);
    expect(getDay("2025-05-10").firstElementChild?.className).toContain("--memos-activity-empty");
    for (const day of [11, 12, 13, 14, 15]) {
      const chip = getDay(`2025-05-${day}`).firstElementChild;
      expect(chip?.className).toContain("--memos-activity-recorded");
    }
    const selected = screen.getByRole("button", { pressed: true });
    expect(selected).toHaveAccessibleName(/2025-05-14/);
    expect(selected.firstElementChild?.className).toContain("--memos-activity-selected");
    rerender(<CalendarGrid days={getDays(month, today)} month={month} onClick={vi.fn()} />);
    expect(getDay(today)).toHaveAttribute("aria-pressed", "true");
    expect(getDay(today).firstElementChild?.className).toContain("--memos-activity-empty");
  });

  it("moves in the visual direction and keeps a single tab stop", () => {
    render(<CalendarGrid days={getDays(month)} month={month} onClick={vi.fn()} />);
    act(() => getDay(today).focus());
    fireEvent.keyDown(getDay(today), { key: "ArrowLeft" });
    const previous = getDay(month ? "2025-05-15" : "2025-05-09");
    expect(previous).toHaveFocus();
    expect(previous.tabIndex).toBe(0);
    expect(getDay(today).tabIndex).toBe(-1);
    fireEvent.keyDown(previous, { key: "End" });
    expect(getDay(today)).toHaveFocus();
  });
});

it("does not expose padding and welcome artwork as buttons", () => {
  const month = "2025-05";
  const { rerender } = render(<CalendarGrid days={getDays(month)} month={month} onClick={vi.fn()} />);
  expect(screen.getByRole("group").children).toHaveLength(35);
  expect(screen.queryByRole("button", { name: /2025-04-30/ })).toBeNull();
  rerender(<CalendarGrid days={getDays(month)} month={month} />);
  expect(screen.queryByRole("button")).toBeNull();
});

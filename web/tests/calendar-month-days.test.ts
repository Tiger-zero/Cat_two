import { describe, expect, it } from "vitest";
import { buildCalendarDays, getMonthSpans } from "@/components/ActivityCalendar/calendarDays";

const base = { month: "2025-05", data: {}, weekStartDayOffset: 0, today: "2025-05-16" };

describe("month tiles", () => {
  it.each([
    [-1, "2025-04-26", "2025-06-06"],
    [0, "2025-04-27", "2025-05-31"],
    [1, "2025-04-28", "2025-06-01"],
  ] as const)("pads complete weeks with offset %i", (weekStartDayOffset, first, last) => {
    const days = buildCalendarDays({ ...base, weekStartDayOffset });
    expect(days.length % 7).toBe(0);
    expect(days[0].date).toBe(first);
    expect(days.at(-1)?.date).toBe(last);
    expect(days.filter((day) => day.isCurrentMonth)).toHaveLength(31);
    expect(days[0].isCurrentMonth).toBe(false);
  });

  it("maps counts, selection and the current day independently", () => {
    const days = buildCalendarDays({ ...base, data: { "2025-05-02": 3 }, selectedDate: "2025-05-12" });
    const byDate = Object.fromEntries(days.map((day) => [day.date, day]));
    expect(byDate["2025-05-02"].count).toBe(3);
    expect(byDate["2025-05-16"]).toMatchObject({ isToday: true, isFuture: false });
    expect(byDate["2025-05-17"].isFuture).toBe(true);
    expect(byDate["2025-05-12"].isSelected).toBe(true);
  });
});

describe("recent weeks", () => {
  it("includes ten complete columns and labels four months across New Year without collisions", () => {
    const days = buildCalendarDays({ today: "2024-03-01", weekStartDayOffset: 1, data: { "2024-02-29": 5 } });
    expect(days).toHaveLength(70);
    expect(days[0].date).toBe("2023-12-25");
    expect(days.at(-1)?.date).toBe("2024-03-03");
    expect(days.every((day) => day.isCurrentMonth)).toBe(true);
    expect(days.at(-4)?.count).toBe(5);
    const spans = getMonthSpans(days);
    expect(spans.map(({ month }) => month)).toEqual(["2023-12", "2024-01", "2024-02", "2024-03"]);
    expect(spans.every(({ span }) => span >= 2)).toBe(true);
    expect(spans.reduce((sum, { span }) => sum + span, 0)).toBe(10);
  });

  it("respects Saturday week starts and does not offer a month that has yet to begin", () => {
    const days = buildCalendarDays({ today: "2026-12-31", weekStartDayOffset: -1, data: {} });
    expect(days.at(-1)).toMatchObject({ date: "2027-01-01", isFuture: true });
    expect(getMonthSpans(days).at(-1)?.month).toBe("2026-12");
  });
});

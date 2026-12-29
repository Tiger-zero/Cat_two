import { act, fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import StatisticsView from "@/components/StatisticsView";
import { MemoFilterProvider } from "@/contexts/MemoFilterContext";

vi.mock("@/contexts/InstanceContext", () => ({ useInstance: () => ({ generalSetting: { weekStartDayOffset: 0 } }) }));

const dayFilter = (day: string) => `/?filter=displayTime%3A${day}`;

function renderCalendar(...locations: string[]) {
  const router = createMemoryRouter(
    [
      {
        path: "/",
        element: (
          <MemoFilterProvider>
            <StatisticsView statisticsData={{ activityStats: {} }} />
          </MemoFilterProvider>
        ),
      },
    ],
    { initialEntries: locations },
  );
  render(<RouterProvider router={router} />);
  return router;
}

describe("Sidebar calendar month", () => {
  it("opens to the selected day in a restored URL", () => {
    renderCalendar(dayFilter("2024-04-25"));

    expect(screen.getByRole("group", { name: "Calendar for 2024-04" })).toBeVisible();
    expect(screen.getByRole("button", { name: /2024-04-25/, pressed: true })).toBeVisible();
  });

  it("restores and toggles an equal range as one calendar day across history", async () => {
    const router = renderCalendar("/?filter=excludeAny:old,createdRange:2024-02-29..2024-02-29");
    const selected = () => screen.getByRole("button", { name: /2024-02-29/, pressed: true });
    fireEvent.click(selected());
    expect(router.state.location.search).toBe("?filter=excludeAny%3Aold");
    await act(() => router.navigate(-1));
    expect(selected()).toBeVisible();
    await act(() => router.navigate(1));
    expect(screen.queryByRole("button", { pressed: true })).toBeNull();
  });

  it("keeps manual browsing until history restores another day, even within the same month", async () => {
    const router = renderCalendar(dayFilter("2024-04-25"), dayFilter("2024-04-26"));

    fireEvent.click(screen.getByRole("button", { name: "Next month" }));
    expect(screen.getByRole("group", { name: "Calendar for 2024-05" })).toBeVisible();
    expect(router.state.location.search).toBe("?filter=displayTime%3A2024-04-26");

    await act(() => router.navigate(-1));
    expect(screen.getByRole("button", { name: /2024-04-25/, pressed: true })).toBeVisible();

    await act(() => router.navigate(dayFilter("2024-06-10")));
    expect(screen.getByRole("group", { name: "Calendar for 2024-06" })).toBeVisible();
    expect(screen.getByRole("button", { name: /2024-06-10/, pressed: true })).toBeVisible();
  });

  it("keeps the browsed month when the day filter is cleared or invalid", async () => {
    const router = renderCalendar(dayFilter("2024-04-25"));

    fireEvent.click(screen.getByRole("button", { name: "Previous month" }));
    await act(() => router.navigate("/"));
    expect(screen.getByRole("group", { name: "Calendar for 2024-03" })).toBeVisible();

    await act(() => router.navigate(dayFilter("2024-02-30")));
    expect(screen.getByRole("group", { name: "Calendar for 2024-03" })).toBeVisible();
    expect(screen.queryByRole("button", { pressed: true })).toBeNull();
  });
});

describe("Sidebar calendar overview", () => {
  afterEach(() => vi.useRealTimers());

  it("keeps the overview and other filters when toggling a date", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-27T01:00:00Z"));
    const router = renderCalendar("/?filter=tagSearch%3Awork");
    const tile = screen.getByRole("button", { name: /2026-12-25/ });
    fireEvent.click(tile);
    expect(router.state.location.search).toContain("tagSearch%3Awork%2CdisplayTime%3A2026-12-25");
    expect(screen.getByRole("group", { name: "Last ten weeks" })).toBeVisible();
    expect(tile).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(tile);
    expect(router.state.location.search).toBe("?filter=tagSearch%3Awork");
  });

  it("previews a date below the month buttons without hiding the statistics or changing filters", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-27T01:00:00Z"));
    const router = renderCalendar("/");
    const day = screen.getByRole("button", { name: /2026-12-25/ });
    const label = day.getAttribute("aria-label")!;
    const months = screen.getByRole("navigation");
    fireEvent.pointerEnter(day, { pointerType: "mouse" });
    expect(screen.getByText(label)).toBe(months.nextElementSibling);
    fireEvent.pointerLeave(day);
    expect(screen.queryByText(label)).toBeNull();
    fireEvent.keyDown(document.body, { key: "Tab" });
    act(() => day.focus());
    expect(screen.getByText(label)).toBeVisible();
    fireEvent.keyDown(day, { key: "ArrowUp" });
    expect(screen.getByText(/2026-12-24/)).toBeVisible();
    act(() => screen.getByRole("button", { name: "December 2026" }).focus());
    expect(screen.queryByText(/2026-12-24/)).toBeNull();
    expect(router.state.location.search).toBe("");
  });

  it("restores keyboard focus across views and clamps PageDown to today", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-27T01:00:00Z"));
    renderCalendar("/");
    fireEvent.click(screen.getByRole("button", { name: "November 2026" }), { detail: 0 });
    expect(screen.getByRole("button", { name: /2026-11-01/ })).toHaveFocus();
    const last = screen.getByRole("button", { name: /2026-11-30/ });
    act(() => last.focus());
    fireEvent.keyDown(last, { key: "PageDown" });
    expect(screen.getByRole("button", { name: /2026-12-27/ })).toHaveFocus();
    fireEvent.click(screen.getByRole("button", { name: /Back to the last ten weeks/ }), { detail: 0 });
    expect(screen.getByRole("button", { name: /2026-12-27/ })).toHaveFocus();
  });

  it("updates the current day at Shanghai midnight without a reload", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-12-31T15:59:59Z"));
    renderCalendar("/");
    expect(screen.getByRole("button", { current: "date" })).toHaveAccessibleName(/2026-12-31/);
    act(() => vi.advanceTimersByTime(1000));
    expect(screen.getByRole("button", { current: "date" })).toHaveAccessibleName(/2027-01-01/);
    expect(screen.getByRole("button", { name: "January 2027" })).toBeVisible();
  });
});

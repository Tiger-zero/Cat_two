import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { MemoFilterProvider } from "@/contexts/MemoFilterContext";
import { useDateFilterNavigation } from "@/hooks/useDateFilterNavigation";

const Harness = ({ destination }: { destination?: string }) => {
  const location = useLocation();
  const navigateToDate = useDateFilterNavigation(destination);
  return (
    <>
      <output data-testid="search">{location.search}</output>
      <output data-testid="pathname">{location.pathname}</output>
      <button type="button" onClick={() => navigateToDate("2026-08-02")}>
        Select date
      </button>
    </>
  );
};

describe("useDateFilterNavigation", () => {
  it("preserves unrelated query parameters while replacing the date filter", async () => {
    render(
      <MemoryRouter initialEntries={["/?creator=steven&sort=displayTime&filter=tagSearch%3Awork%2CdisplayTime%3A2026-08-01"]}>
        <MemoFilterProvider>
          <Harness />
        </MemoFilterProvider>
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "Select date" }));

    await waitFor(() => {
      const params = new URLSearchParams(screen.getByTestId("search").textContent ?? "");
      expect(params.get("sort")).toBe("displayTime");
      expect(params.get("creator")).toBe("steven");
      expect(params.get("filter")).toBe("tagSearch:work,displayTime:2026-08-02");
    });

    fireEvent.click(screen.getByRole("button", { name: "Select date" }));
    const params = new URLSearchParams(screen.getByTestId("search").textContent ?? "");
    expect(params.get("filter")).toBe("tagSearch:work");
    expect(params.get("creator")).toBe("steven");
    expect(params.get("sort")).toBe("displayTime");
  });

  it("replaces a range with the selected day and keeps the query", () => {
    render(
      <MemoryRouter initialEntries={["/?filter=contentSearch:quote,createdRange:2024-02-01..2024-02-29"]}>
        <MemoFilterProvider>
          <Harness />
        </MemoFilterProvider>
      </MemoryRouter>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Select date" }));
    const params = new URLSearchParams(screen.getByTestId("search").textContent ?? "");
    expect(params.get("filter")).toBe("contentSearch:quote,displayTime:2026-08-02");
  });

  it("removes the filter parameter when the only selected day is toggled off", () => {
    render(
      <MemoryRouter initialEntries={["/?sort=displayTime"]}>
        <MemoFilterProvider>
          <Harness />
        </MemoFilterProvider>
      </MemoryRouter>,
    );

    const selectDate = screen.getByRole("button", { name: "Select date" });
    fireEvent.click(selectDate);
    expect(screen.getByTestId("search")).toHaveTextContent("filter=displayTime%3A2026-08-02");
    fireEvent.click(selectDate);
    expect(screen.getByTestId("search").textContent).toBe("?sort=displayTime");
  });

  it.each(["/trash", "/trash?filter=displayTime%3A2026-08-02"])("always opens Home with the selected date from %s", (path) => {
    const destination = "/";
    render(
      <MemoryRouter initialEntries={[path]}>
        <MemoFilterProvider>
          <Harness destination={destination} />
        </MemoFilterProvider>
      </MemoryRouter>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Select date" }));
    expect(screen.getByTestId("pathname").textContent).toBe(destination);
    expect(screen.getByTestId("search")).toHaveTextContent("?filter=displayTime%3A2026-08-02");
  });
});

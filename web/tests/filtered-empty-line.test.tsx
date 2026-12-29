import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { FilteredEmptyLine } from "@/components/PagedMemoList/EmptyLine";
import { MemoFilterProvider } from "@/contexts/MemoFilterContext";
import { userKeys } from "@/hooks/useUserQueries";
import { GetUserStatsRequest_View as View } from "@/types/proto/api/user_service_pb";

const getUserStats = vi.hoisted(() => vi.fn());
vi.mock("@/connect", () => ({ userServiceClient: { getUserStats } }));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ currentUser: { name: "users/owner" } }) }));

const day = "2026-08-02";
const dateFilter = `displayTime:${day}`;
const dates = [dateFilter, `createdRange:${day}..${day}`];

function renderEmpty(filters: string, createdCounts?: Record<string, number>) {
  const client = new QueryClient();
  if (createdCounts) {
    client.setQueryData(userKeys.userStats("users/owner"), { dailyActivity: { createdCounts, updatedCounts: { [day]: 8 } } });
  }
  const router = createMemoryRouter(
    [
      {
        path: "/",
        element: (
          <MemoFilterProvider>
            <FilteredEmptyLine />
          </MemoFilterProvider>
        ),
      },
    ],
    { initialEntries: [`/?sort=oldest&filter=${encodeURIComponent(filters)}`] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

describe("FilteredEmptyLine", () => {
  beforeEach(() => {
    getUserStats.mockReset();
  });

  it.each(dates)("uses the cached count and keeps only the date for %s", async (date) => {
    const router = renderEmpty(`tagSearch:work,${date},contentSearch:notes,source:web`, { [day]: 2 });
    expect(screen.getByText("2 memos were created that day, but none match your filters.")).toBeVisible();
    expect(getUserStats).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "View all for this day" }));
    await waitFor(() => expect(router.state.location.search).toBe("?sort=oldest&filter=displayTime%3A2026-08-02"));
    expect(screen.queryByRole("button", { name: "View all for this day" })).toBeNull();
  });

  it.each(dates)("loads uncached counts and allows clearing all filters for %s", async (date) => {
    getUserStats.mockResolvedValue({ dailyActivity: { createdCounts: { [day]: 1 } } });
    const router = renderEmpty(`${date},source:unknown`);
    expect(await screen.findByText("1 memo was created that day, but it doesn't match your filters.")).toBeVisible();
    expect(getUserStats).toHaveBeenCalledExactlyOnceWith({ name: "users/owner", view: View.OVERVIEW });
    fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
    await waitFor(() => expect(router.state.location.search).toBe("?sort=oldest"));
  });

  it.each([
    [`${dateFilter},tagSearch:work`, {}],
    [dateFilter, { [day]: 2 }],
    ["contentSearch:notes", { [day]: 2 }],
  ] as const)("keeps the generic empty state when there is no day to recover from %s", (filters, createdCounts) => {
    renderEmpty(filters, createdCounts);
    expect(screen.getByText("No matching memos")).toBeVisible();
    expect(screen.queryByRole("button", { name: "View all for this day" })).toBeNull();
    expect(getUserStats).not.toHaveBeenCalled();
  });
});

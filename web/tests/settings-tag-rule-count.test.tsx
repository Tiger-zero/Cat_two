import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import TagsSection from "@/components/Settings/TagsSection";
import { GetUserStatsRequest_View as View } from "@/types/proto/api/user_service_pb";

const { authenticatedFetch, getUserStats, toast } = vi.hoisted(() => ({
  authenticatedFetch: vi.fn(),
  getUserStats: vi.fn(),
  toast: vi.fn(),
}));
vi.mock("@/connect", () => ({ authenticatedFetch, userServiceClient: { getUserStats } }));
vi.mock("@/lib/toast", () => ({ toast: { add: toast }, showErrorToast: vi.fn() }));
vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string, options?: { count: number }) =>
    options ? `${options.count} ${options.count === 1 ? "memo" : "memos"}` : key,
}));
const settings = { tags: Object.fromEntries(["a/.*", "a+", ".+", "aaa", "missing"].map((rule) => [rule, { blurContent: false }])) };
vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({ currentUser: { name: "users/test" }, userTagsSetting: settings }),
}));

it("batches distinct union counts, shares the overview and refreshes both on memo changes", async () => {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  let union = 3;
  getUserStats.mockImplementation(async ({ view }) =>
    view === View.OVERVIEW
      ? { tagCounts: { a: 1, "a/x": 1, "a/y": 1, "a+": 1, aaa: 2 } }
      : { ruleCounts: { "a/.*": 1, "a+": union, ".+": 4 } },
  );

  render(
    <QueryClientProvider client={queryClient}>
      <TagsSection />
    </QueryClientProvider>,
  );

  const row = (name: string) => within(screen.getByText(name, { selector: "span" }).closest("li")!);
  expect(await row("a/.*").findByText("1 memo")).toBeVisible();
  expect(row("a+").getByText("3 memos")).toBeVisible();
  expect(row(".+").getByText("4 memos")).toBeVisible();
  expect(row("aaa").getByText("2 memos")).toBeVisible();
  expect(row("missing").getByText("0 memos")).toBeVisible();
  expect(getUserStats).toHaveBeenCalledTimes(2);
  expect(getUserStats).toHaveBeenNthCalledWith(2, {
    name: "users/test",
    view: View.TAG_RULES,
    tagRules: [
      { key: ".+", paths: ["a", "a+", "aaa"] },
      { key: "a+", paths: ["a", "a+", "aaa"] },
      { key: "a/.*", prefix: "a/" },
    ],
  });
  union = 2;
  await act(() => queryClient.invalidateQueries({ queryKey: ["users", "stats"] }));
  expect(await row("a+").findByText("2 memos")).toBeVisible();
  expect(getUserStats).toHaveBeenCalledTimes(4);
});

it("asks for confirmation before normalizing and refreshes note and tag queries", async () => {
  getUserStats.mockResolvedValue({ tagCounts: {} });
  authenticatedFetch.mockImplementation(async () => Response.json({ updatedCount: 2 }));
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(queryClient, "invalidateQueries");
  render(
    <QueryClientProvider client={queryClient}>
      <TagsSection />
    </QueryClientProvider>,
  );

  fireEvent.click(screen.getByRole("button", { name: "setting.tags.normalize" }));
  const dialog = await screen.findByRole("alertdialog", { name: "setting.tags.normalize-title" });
  expect(authenticatedFetch).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole("button", { name: "setting.tags.normalize" }));

  await waitFor(() => expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument());
  expect(authenticatedFetch).toHaveBeenCalledWith("/internal/tags/normalize", { method: "POST" });
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["memos"] });
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["users", "stats"] });
  expect(toast).toHaveBeenCalledWith({ title: "2 memos", type: "success" });
});

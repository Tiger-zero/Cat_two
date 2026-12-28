import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import ReviewRuleDialog from "@/components/ReviewRuleDialog";
import { ReviewSettingsSchema } from "@/types/proto/api/review_service_pb";

const api = vi.hoisted(() => ({ getReviewRule: vi.fn(), saveReviewRule: vi.fn(), getOrCreateDailyReview: vi.fn() }));
vi.mock("@/connect", () => ({ reviewServiceClient: api }));
vi.mock("@/hooks/useUserQueries", () => ({ useTagCounts: () => ({ data: { work: 3, "work/project": 1, workshop: 2 } }) }));

const settings = create(ReviewSettingsSchema, { version: 2n, current: { count: 8, include: ["work"] }, never: ["private"] });

beforeEach(() => {
  vi.resetAllMocks();
  api.getReviewRule.mockResolvedValue(settings);
  api.saveReviewRule.mockResolvedValue(settings);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ReviewRuleDialog />
    </QueryClientProvider>,
  );
});

const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
it("reads without opening a batch and separates untagged from included branches", async () => {
  expect(api.getReviewRule).not.toHaveBeenCalled();
  click("Review settings");
  fireEvent.click(await screen.findByRole("checkbox", { name: "Only untagged notes" }));
  expect(screen.queryByText("#work")).toBeNull();
  click("Save");
  await waitFor(() =>
    expect(api.saveReviewRule).toHaveBeenCalledWith(
      expect.objectContaining({
        expectedVersion: 2n,
        rule: expect.objectContaining({ include: [], untagged: true }),
        never: ["private"],
      }),
    ),
  );
  expect(api.getOrCreateDailyReview).not.toHaveBeenCalled();
});

it("restores the current rule without clearing permanent exclusions", async () => {
  api.getReviewRule.mockResolvedValue({
    ...settings,
    pending: { count: 4, months: 3, include: [], exclude: [], untagged: false },
    pendingDay: "2027-01-02",
  });
  click("Review settings");
  fireEvent.click(await screen.findByRole("button", { name: "Use today's settings" }));
  expect(screen.getByText("Save to cancel tomorrow's changes")).toBeInTheDocument();
  click("Save");
  await waitFor(() => expect(api.saveReviewRule).toHaveBeenCalledWith({ expectedVersion: 2n, rule: settings.current, never: ["private"] }));
});

it("reloads on a version conflict without overwriting another window's edits", async () => {
  api.saveReviewRule.mockRejectedValue(new ConnectError("stale", Code.Aborted));
  click("Review settings");
  fireEvent.click(await screen.findByRole("button", { name: "Remove #private" }));
  click("Save");
  const reload = await screen.findByRole("button", { name: "Load latest settings" });
  expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  api.getReviewRule.mockResolvedValue({ ...settings, version: 3n, never: ["personal"], needsReview: true });
  fireEvent.click(reload);
  expect(await screen.findByText("#personal")).toBeVisible();
  expect(api.saveReviewRule).toHaveBeenCalledTimes(1);
});

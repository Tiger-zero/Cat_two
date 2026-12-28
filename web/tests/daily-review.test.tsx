import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DailyReviewDialog from "@/components/DailyReviewDialog";
import { getToday } from "@/lib/calendar-utils";
import { MemoSchema } from "@/types/proto/api/memo_service_pb";
import { ReviewDaySchema, ReviewState } from "@/types/proto/api/review_service_pb";

const api = vi.hoisted(() => ({ getOrCreateDailyReview: vi.fn(), getReviewItem: vi.fn(), setReviewState: vi.fn() }));
vi.mock("@/connect", () => ({ reviewServiceClient: api }));

const day = getToday();
const batch = (states: ReviewState[], version = 1n) =>
  create(ReviewDaySchema, {
    day,
    version,
    items: states.map((state, index) => ({ memo: "memos/" + index, state })),
    totalCount: states.length,
    processedCount: states.filter(Boolean).length,
  });

function mount() {
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <DailyReviewDialog account="users/sample" />
    </QueryClientProvider>,
  );
  const trigger = screen.getByRole("button", { name: "Daily review" });
  trigger.focus();
  return { trigger, client };
}

beforeEach(() => {
  vi.resetAllMocks();
  api.getOrCreateDailyReview.mockResolvedValue(batch([0, 0]));
  api.getReviewItem.mockImplementation(async ({ memo }) => ({
    review: await api.getOrCreateDailyReview(),
    memo: create(MemoSchema, { name: memo, content: "Body of " + memo }),
  }));
});

describe("daily review", () => {
  it("only loads on demand, resumes the first pending note and restores focus on Escape", async () => {
    api.getOrCreateDailyReview.mockResolvedValue(batch([2, 0]));
    const { trigger } = mount();
    expect(api.getOrCreateDailyReview).not.toHaveBeenCalled();
    fireEvent.click(trigger);
    expect(await screen.findByText("Body of memos/1")).toBeVisible();
    expect(screen.getByText("1 of 2 reviewed")).toBeVisible();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(api.setReviewState).not.toHaveBeenCalled();
    expect(screen.queryByText("Body of memos/1")).toBeNull();
  });

  it("keeps an empty batch empty without requesting content", async () => {
    api.getOrCreateDailyReview.mockResolvedValue(batch([]));
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("No earlier notes are available today.")).toBeVisible();
    expect(api.getReviewItem).not.toHaveBeenCalled();
  });

  it("renders Markdown as text and discards external attachments", async () => {
    const text = "![remote](https://third.test/img) [site](https://third.test/) <img src='//third.test/'>";
    api.getReviewItem.mockResolvedValue({
      review: batch([0, 0]),
      memo: create(MemoSchema, {
        name: "memos/0",
        content: text,
        attachments: [
          { name: "attachments/ok", filename: "local.txt", type: "text/plain" },
          { name: "attachments/bad", filename: "external.png", externalLink: "https://third.test/file" },
        ],
      }),
    });
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("local.txt")).toBeVisible();
    expect(screen.queryByText("external.png")).toBeNull();
    expect(screen.getByRole("dialog").querySelector("img, iframe, audio, video, a[href*='third.test']")).toBeNull();
  });

  it("uses server progress after skip, read and a skipped note upgraded to read", async () => {
    let review = batch([0, 0]);
    api.getOrCreateDailyReview.mockImplementation(async () => review);
    api.setReviewState.mockImplementation(async ({ memo, state }) => {
      review = batch(
        review.items.map((entry) => (entry.memo === memo ? state : entry.state)),
        review.version + 1n,
      );
      return review;
    });
    fireEvent.click(mount().trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Skip" }));
    expect(await screen.findByText("Body of memos/1")).toBeVisible();
    expect(api.setReviewState).toHaveBeenCalledWith({ day, memo: "memos/0", state: ReviewState.SKIPPED });
    fireEvent.click(screen.getByRole("button", { name: "Mark as read" }));
    fireEvent.click(await screen.findByRole("button", { name: "Review again" }));
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Mark as read" }));
    await waitFor(() => expect(review.items[0]?.state).toBe(ReviewState.READ));
  });

  it("hides stale data on change and ignores a late reply after invalidation", async () => {
    const { trigger, client } = mount();
    fireEvent.click(trigger);
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    const late = Promise.withResolvers<unknown>();
    api.getReviewItem.mockReturnValueOnce(late.promise);
    act(() => void client.resetQueries({ queryKey: ["daily-review"] }));
    await waitFor(() => expect(screen.queryByText("Body of memos/0")).toBeNull());
    api.getOrCreateDailyReview.mockResolvedValue(batch([], 2n));
    await act(() => client.resetQueries({ queryKey: ["daily-review"] }));
    expect(await screen.findByText("No earlier notes are available today.")).toBeVisible();
    await act(async () => late.resolve({ review: batch([0, 0]), memo: create(MemoSchema, { name: "memos/0", content: "late secret" }) }));
    expect(screen.queryByText("late secret")).toBeNull();
  });

  it("masks the note while offline and rechecks credentials before displaying it again", async () => {
    const { trigger } = mount();
    fireEvent.click(trigger);
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      fireEvent(window, new Event("offline"));
      expect(screen.queryByText("Body of memos/0")).toBeNull();
      api.getOrCreateDailyReview.mockRejectedValue(new ConnectError("expired", Code.Unauthenticated));
      online.mockReturnValue(true);
      fireEvent(window, new Event("online"));
      expect(await screen.findByRole("alert")).toBeVisible();
      expect(screen.queryByText("Body of memos/0")).toBeNull();
      expect(api.setReviewState).not.toHaveBeenCalled();
    } finally {
      online.mockRestore();
    }
  });

  it("does not roll progress back when a previous write returns after another session", async () => {
    const late = Promise.withResolvers<unknown>();
    api.setReviewState.mockReturnValue(late.promise);
    const { trigger, client } = mount();
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Skip" }));
    api.getOrCreateDailyReview.mockResolvedValue(batch([2, 2], 3n));
    await act(() => client.resetQueries({ queryKey: ["daily-review"] }));
    expect(await screen.findByRole("button", { name: "Review again" })).toBeVisible();
    await act(async () => late.resolve(batch([1, 0], 2n)));
    expect(screen.getByText("2 of 2 reviewed")).toBeVisible();
    expect(screen.queryByText("Body of memos/1")).toBeNull();
  });

  it("does not show content if an item lookup returns a newer batch without that entry", async () => {
    api.getReviewItem.mockResolvedValue({ review: batch([], 2n), memo: create(MemoSchema, { name: "memos/0", content: "removed" }) });
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("No earlier notes are available today.")).toBeVisible();
    expect(screen.queryByText("removed")).toBeNull();
  });

  it("lets readers retry a missing body without advancing progress", async () => {
    api.getReviewItem.mockResolvedValueOnce({ review: batch([0, 0]) });
    fireEvent.click(mount().trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    expect(api.setReviewState).not.toHaveBeenCalled();
  });

  it("hides yesterday’s card on focus without automatically opening a new batch", async () => {
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    api.getOrCreateDailyReview.mockClear();
    try {
      vi.setSystemTime(Date.now() + 86_400_000);
      fireEvent(window, new Event("focus"));
      expect(await screen.findByText("A new day has started. Reopen daily review.")).toBeVisible();
      expect(screen.queryByText("Body of memos/0")).toBeNull();
      expect(api.getOrCreateDailyReview).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("rejects a different server day before fetching a body", async () => {
    api.getOrCreateDailyReview.mockResolvedValue({ ...batch([0]), day: "1999-01-01" });
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("A new day has started. Reopen daily review.")).toBeVisible();
    expect(api.getReviewItem).not.toHaveBeenCalled();
  });

  it("cannot write after midnight", async () => {
    const { trigger } = mount();
    fireEvent.click(trigger);
    expect(await screen.findByText("Body of memos/0")).toBeVisible();
    api.setReviewState.mockRejectedValue(new ConnectError("expired", Code.FailedPrecondition));
    fireEvent.click(screen.getByRole("button", { name: "Mark as read" }));
    expect(await screen.findByText("A new day has started. Reopen daily review.")).toBeVisible();
    expect(screen.queryByText("Body of memos/0")).toBeNull();
    expect(api.setReviewState).toHaveBeenCalledTimes(1);
  });
});

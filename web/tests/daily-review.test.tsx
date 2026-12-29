import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useContext } from "react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DailyReviewDialog from "@/components/DailyReviewDialog";
import { ReviewAnnotationContext } from "@/components/MemoEditor/ReviewAnnotationContext";
import { getToday } from "@/lib/calendar-utils";
import { setSSEStatus } from "@/lib/sse-status";
import { MemoSchema } from "@/types/proto/api/memo_service_pb";
import { ReviewDaySchema, ReviewState } from "@/types/proto/api/review_service_pb";

const api = vi.hoisted(() => ({
  listRelatedMemos: vi.fn(),
  getOrCreateDailyReview: vi.fn(),
  getReviewItem: vi.fn(),
  setReviewState: vi.fn(),
}));
vi.mock("@/connect", () => ({ reviewServiceClient: api, memoServiceClient: api }));

vi.mock("@/components/MemoEditor", () => ({
  MemoEditor: ({ onCancel }: { onCancel: () => void }) => {
    const review = useContext(ReviewAnnotationContext)!;
    return (
      <>
        <input aria-label="Draft" />
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
        <button type="button" disabled={!review.expectedRevision} onClick={() => review.onConfirmed("memos/note", review.day)}>
          Save annotation
        </button>
        <button type="button" onClick={() => review.onConfirmed("memos/note", "2020-01-01")}>
          Check old submission
        </button>
      </>
    );
  },
}));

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
      <MemoryRouter>
        <DailyReviewDialog account="users/sample" />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const trigger = screen.getByRole("button", { name: "Daily review" });
  trigger.focus();
  return { trigger, client };
}

beforeEach(() => {
  vi.resetAllMocks();
  sessionStorage.clear();
  api.getOrCreateDailyReview.mockResolvedValue(batch([0, 0]));
  api.getReviewItem.mockImplementation(async ({ memo }) => ({
    review: await api.getOrCreateDailyReview(),
    memo: create(MemoSchema, { name: memo, content: "Body of " + memo, revision: "r1", tags: ["project/work"] }),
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

  it("shows inherited tags, keeps the draft on revalidation and requires approval of a changed source", async () => {
    const { trigger, client } = mount();
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Write annotation" }));
    expect(screen.getByText("Inherited tags · #project/work")).toBeVisible();
    const draft = screen.getByLabelText("Draft");
    fireEvent.change(draft, { target: { value: "local edits" } });
    api.getReviewItem.mockResolvedValue({
      review: batch([0, 0]),
      memo: create(MemoSchema, { name: "memos/0", content: "Updated", revision: "r2", tags: ["new"] }),
    });
    await act(() => client.resetQueries({ queryKey: ["daily-review"] }));
    expect(await screen.findByText("Inherited tags · #new")).toBeVisible();
    expect(draft).toHaveValue("local edits");
    expect(screen.getByText("Save annotation")).toBeDisabled();
    fireEvent.click(screen.getByText("Source checked"));
    expect(screen.getByText("Save annotation")).toBeEnabled();
    fireEvent.click(screen.getByText("Cancel"));
    expect(api.setReviewState).not.toHaveBeenCalled();
    expect(screen.queryByLabelText("Draft")).toBeNull();
  });

  it("hides an invalidated source while leaving the editor open", async () => {
    const { trigger, client } = mount();
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Write annotation" }));
    api.getOrCreateDailyReview.mockResolvedValue(batch([], 2n));
    await act(() => client.resetQueries({ queryKey: ["daily-review"] }));
    expect(await screen.findByText("The source is unavailable. Your draft is kept.")).toBeVisible();
    expect(screen.queryByText(/Body of memos/)).toBeNull();
    expect(screen.getByText("Save annotation")).toBeDisabled();
    expect(screen.getByLabelText("Draft")).toBeVisible();
    expect(api.setReviewState).not.toHaveBeenCalled();
  });

  it("only retries progress when the annotation succeeded, including after reopening", async () => {
    const { trigger } = mount();
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Write annotation" }));
    api.setReviewState.mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable));
    fireEvent.click(screen.getByText("Save annotation"));
    expect(await screen.findByText("Annotation saved. Progress pending.")).toBeVisible();
    expect(api.setReviewState).toHaveBeenCalledWith({ day, memo: "memos/0", state: ReviewState.READ });
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(trigger).toHaveFocus());
    fireEvent.click(trigger);
    const retry = await screen.findByRole("button", { name: "Retry" });
    const updated = batch([2, 0], 2n);
    api.setReviewState.mockResolvedValue(updated);
    api.getOrCreateDailyReview.mockResolvedValue(updated);
    fireEvent.click(retry);
    expect(await screen.findByText("Body of memos/1")).toBeVisible();
    expect(api.setReviewState).toHaveBeenCalledTimes(2);
  });

  it("never marks today's card after confirming yesterday's request", async () => {
    fireEvent.click(mount().trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Write annotation" }));
    fireEvent.click(screen.getByText("Check old submission"));
    expect(await screen.findByText("Annotations this session · 1")).toBeVisible();
    expect(api.setReviewState).not.toHaveBeenCalled();
  });

  it("keeps an empty batch empty without requesting content", async () => {
    api.getOrCreateDailyReview.mockResolvedValue(batch([]));
    fireEvent.click(mount().trigger);
    expect(await screen.findByText("No earlier notes are available today.")).toBeVisible();
    expect(api.getReviewItem).not.toHaveBeenCalled();
  });

  it("revalidates the day, card and open results once, preserving options until access is lost", async () => {
    const snapshot = batch([0, 0]);
    api.getReviewItem.mockResolvedValue({ review: snapshot, memo: create(MemoSchema, { name: "memos/0", content: "private body" }) });
    api.listRelatedMemos.mockResolvedValue({ memos: [{ name: "memos/related", snippet: "private result", sharedTags: [] }] });
    fireEvent.click(mount().trigger);
    fireEvent.click(await screen.findByRole("button", { name: "Find related" }));
    await screen.findByText("private result");
    const toggle = () => screen.getByRole("switch", { name: "Hide shared tags" });
    fireEvent.click(toggle());
    await screen.findByText("private result");
    api.listRelatedMemos.mockClear();
    const slow = Promise.withResolvers<unknown>();
    api.getOrCreateDailyReview.mockReturnValueOnce(slow.promise);
    fireEvent(document, new Event("visibilitychange"));
    fireEvent(window, new Event("focus"));
    await waitFor(() => expect(api.getOrCreateDailyReview).toHaveBeenCalledTimes(2));
    expect(screen.queryByText("private result")).toBeNull();
    expect(screen.queryByText("private body")).toBeNull();
    expect(api.getReviewItem).toHaveBeenCalledTimes(1);
    expect(api.listRelatedMemos).not.toHaveBeenCalled();
    await act(async () => slow.resolve(snapshot));
    expect(await screen.findByText("private result")).toBeVisible();
    expect(toggle()).toBeChecked();
    expect(api.getReviewItem).toHaveBeenCalledTimes(2);
    expect(api.listRelatedMemos).toHaveBeenCalledTimes(1);
    expect(api.listRelatedMemos.mock.calls[0][0].hideSharedTags).toBe(true);

    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      fireEvent(window, new Event("offline"));
      expect(screen.queryByText("private result")).toBeNull();
      expect(screen.getAllByText("Reconnect to continue reading.").length).toBeGreaterThan(0);
      api.getOrCreateDailyReview.mockResolvedValue(batch([], 2n));
      online.mockReturnValue(true);
      setSSEStatus("connecting");
      fireEvent(window, new Event("online"));
      fireEvent(window, new Event("focus"));
      await act(async () => new Promise(requestAnimationFrame));
      expect(api.getOrCreateDailyReview).toHaveBeenCalledTimes(2);
      act(() => setSSEStatus("connected"));
      await screen.findByText("No earlier notes are available today.");
      expect(screen.getAllByRole("dialog")).toHaveLength(1);
      expect(api.getOrCreateDailyReview).toHaveBeenCalledTimes(3);
      expect(api.listRelatedMemos).toHaveBeenCalledTimes(1);
    } finally {
      setSSEStatus("disconnected");
      online.mockRestore();
    }
  });

  it("reads the verified annotation source on demand and returns to the same entry without writing progress", async () => {
    api.getReviewItem.mockImplementation(async ({ showSource }) => ({
      review: batch([0, 0]),
      recentlySelected: true,
      memo: create(
        MemoSchema,
        showSource ? { name: "memos/base", content: "original body" } : { name: "memos/0", content: "my note", annotationOf: "memos/base" },
      ),
    }));
    fireEvent.click(mount().trigger);
    await screen.findByText("my note");
    expect(screen.getByText("Selected again to fill today’s review")).toBeVisible();
    expect(api.getReviewItem).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "View source" }));
    await screen.findByText("original body");
    expect(screen.queryByRole("button", { name: "Mark as read" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Back to annotation" }));
    await screen.findByText("my note");
    expect(api.getReviewItem.mock.calls.map(([r]) => r.memo)).toEqual(["memos/0", "memos/0", "memos/0"]);
    expect(api.listRelatedMemos).not.toHaveBeenCalled();
    expect(api.setReviewState).not.toHaveBeenCalled();
  });

  it("renders Markdown as text and discards external attachments", async () => {
    const text =
      "![remote](https://third.test/img) [site](https://third.test/) <img src='//third.test/'>\n\n<img src='//third.test/block'>\nkept";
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
    expect(screen.getByText(/Image hidden/)).toBeVisible();
    const article = screen.getByRole("article");
    expect(article).not.toHaveTextContent("third.test/img");
    expect(article).not.toHaveTextContent("<img");
    expect(article).toHaveTextContent("kept");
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

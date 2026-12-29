import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { AnnotationReviewDialog } from "@/components/AnnotationReviewDialog";
import type { MemoFilter } from "@/contexts/MemoFilterContext";
import { type Memo, MemoSchema } from "@/types/proto/api/memo_service_pb";

const queries = vi.hoisted(() => ({
  get: vi.fn(),
  list: vi.fn(),
  next: vi.fn(async () => {}),
  retry: vi.fn(async () => {}),
  filters: [] as MemoFilter[],
}));
vi.mock("@/hooks/useMemoQueries", () => ({ useMemo: queries.get, useInfiniteMemos: queries.list }));
vi.mock("@/components/MemoEditor/MemoMarkdown", () => ({ MemoMarkdown: ({ value }: { value: string }) => <p>{value}</p> }));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ userTagsSetting: { tags: { private: { blurContent: true } } } }) }));
vi.mock("@/contexts/MemoFilterContext", () => ({ useMemoFilterContext: () => ({ filters: queries.filters }) }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));

const note = (id: string, tags: string[] = []) => create(MemoSchema, { name: `memos/${id}`, content: id, tags });
const original = note("original", ["work", "reading"]);
const page = (memos: Memo[]) => ({
  data: { pages: [{ memos }] },
  isSuccess: true,
  hasNextPage: false,
  fetchNextPage: queries.next,
  refetch: queries.retry,
});
const open = (direct = false) =>
  render(<AnnotationReviewDialog open direct={direct} originalName={original.name} onOpenChange={vi.fn()} />);

beforeEach(() => {
  vi.clearAllMocks();
  queries.filters = [];
  queries.get.mockReturnValue({ data: original });
  queries.list.mockReturnValue(page([]));
});

describe("annotation review", () => {
  it("returns keyboard focus to the opening control when Escape dismisses the dialog", async () => {
    function Card() {
      const [shown, setShown] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setShown(true)}>
            Review this note
          </button>
          {shown && <AnnotationReviewDialog open originalName={original.name} onOpenChange={setShown} />}
        </>
      );
    }
    render(<Card />);
    const trigger = screen.getByRole("button", { name: "Review this note" });
    trigger.focus();
    fireEvent.click(trigger);
    const close = screen.getByRole("button", { name: "common.close" });
    await waitFor(() => expect(close).toHaveFocus());
    fireEvent.keyDown(close, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it("starts at the first tag, includes ordinary notes once, and switches to another tag or just the original's annotations", async () => {
    queries.list.mockImplementation((request: { annotationOf?: string; search?: { allTags: string[] } }) => {
      if (request.annotationOf) return page([note("direct annotation")]);
      if (request.search?.allTags.includes("reading")) return page([note("reading note")]);
      return page([original, note("ordinary note"), note("tagged annotation")]);
    });
    open();
    expect(screen.getAllByText("original")).toHaveLength(1);
    const records = within(screen.getByRole("list"));
    expect(records.getByText("ordinary note")).toBeVisible();
    expect(records.getByText("tagged annotation")).toBeVisible();
    expect(queries.list).toHaveBeenLastCalledWith(
      expect.objectContaining({ search: expect.objectContaining({ allTags: ["work"] }), orderBy: "create_time desc" }),
    );

    const scope = screen.getByRole("combobox", { name: "memo.annotation.scope" });
    fireEvent.click(scope);
    const reading = await screen.findByRole("option", { name: "#reading" });
    fireEvent.pointerDown(reading, { pointerType: "mouse" });
    fireEvent.click(reading);
    expect(await screen.findByText("reading note")).toBeVisible();
    fireEvent.click(scope);
    const direct = await screen.findByRole("option", { name: "memo.annotation.direct" });
    fireEvent.pointerDown(direct, { pointerType: "mouse" });
    fireEvent.click(direct);
    expect(await screen.findByText("direct annotation")).toBeVisible();
    expect(queries.list).toHaveBeenLastCalledWith(expect.objectContaining({ annotationOf: original.name }));
  });

  it("the count opens direct annotations, even if the original has tags", () => {
    queries.filters = [{ factor: "tagSearch", value: "reading" }];
    open(true);
    expect(queries.list).toHaveBeenLastCalledWith(expect.objectContaining({ annotationOf: original.name }));
  });

  it.each(["fitness/weight", "fitness"])("prioritizes the active tag %s for multi-tag originals", (activeTag) => {
    queries.filters = [{ factor: "tagSearch", value: activeTag }];
    queries.get.mockReturnValue({ data: note("original", ["work", "fitness/weight"]) });
    open();
    expect(screen.getByRole("combobox")).toHaveTextContent(`#${activeTag}`);
    expect(queries.list).toHaveBeenLastCalledWith(expect.objectContaining({ search: expect.objectContaining({ allTags: [activeTag] }) }));
  });

  it("supports untagged originals, empty results and explicit pagination", () => {
    queries.get.mockReturnValue({ data: note("original") });
    const view = open();
    expect(screen.queryByRole("combobox")).toBeNull();
    expect(screen.getByText("memo.annotation.empty")).toBeVisible();
    expect(queries.list).toHaveBeenLastCalledWith(expect.objectContaining({ annotationOf: original.name, pageSize: 12 }));
    queries.list.mockReturnValue({ ...page([note("first page")]), hasNextPage: true });
    view.rerender(<AnnotationReviewDialog open originalName={original.name} onOpenChange={vi.fn()} />);
    expect(queries.next).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "memo.load-more" }));
    expect(queries.next).toHaveBeenCalledOnce();
  });

  it("retries a failed next page without discarding the readable records", () => {
    queries.list.mockReturnValue({
      ...page([note("loaded note")]),
      isError: true,
      isFetchNextPageError: true,
      error: new Error("offline"),
    });
    open();
    expect(screen.getByText("loaded note")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "search.retry" }));
    expect(queries.next).toHaveBeenCalledOnce();
    expect(queries.retry).not.toHaveBeenCalled();
  });

  it("withholds sensitive contents until revealed and does not list related notes for a missing original", () => {
    queries.list.mockReturnValue(page([note("hidden contents", ["private"])]));
    const view = open();
    expect(screen.queryByText("hidden contents")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "memo.click-to-show-sensitive-content" }));
    expect(screen.getByText("hidden contents")).toBeVisible();
    queries.get.mockReturnValue({ isUnavailable: true });
    queries.list.mockClear();
    view.rerender(<AnnotationReviewDialog open originalName="memos/missing" onOpenChange={vi.fn()} />);
    expect(screen.getByText("memo.parent-unavailable")).toBeVisible();
    expect(screen.queryByText("hidden contents")).toBeNull();
    expect(queries.list).not.toHaveBeenCalled();
  });
});

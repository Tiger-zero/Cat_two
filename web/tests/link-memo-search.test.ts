import { create } from "@bufbuild/protobuf";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { createElement } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useLinkMemo } from "@/components/MemoEditor/edit/hooks/useLinkMemo";
import { LinkMemoDialog } from "@/components/MemoMetadata/Relation/LinkMemoDialog";
import { ListMemosRequest_View, MemoRelation_Type, MemoRelationSchema, MemoSchema } from "@/types/proto/api/memo_service_pb";

const mocks = vi.hoisted(() => ({
  listMemos: vi.fn(),
  owner: "users/alice",
  tags: {} as Record<string, { blurContent: boolean }>,
}));

vi.mock("@/connect", () => ({ memoServiceClient: { listMemos: mocks.listMemos } }));
vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({
    currentUser: mocks.owner ? { name: mocks.owner } : undefined,
    isUserSettingsInitialized: true,
    userTagsSetting: { tags: mocks.tags },
  }),
}));

const note = create(MemoSchema, { name: "memos/note", snippet: "![text](https://example.invalid/image.png)" });
const attachment = create(MemoSchema, { name: "memos/attachment" });
const linked = create(MemoSchema, { name: "memos/linked", snippet: "Already linked" });

function mount() {
  const onAddRelation = vi.fn();
  const existingRelations = [create(MemoRelationSchema, { relatedMemo: { name: linked.name } })];
  const hook = renderHook((isOpen: boolean) => useLinkMemo({ isOpen, currentMemoName: "memos/self", existingRelations, onAddRelation }), {
    initialProps: true,
  });
  return { ...hook, onAddRelation };
}

describe("useLinkMemo search filter", () => {
  beforeEach(() => {
    mocks.owner = "users/alice";
    mocks.tags = {};
    mocks.listMemos.mockReset().mockResolvedValue({ memos: [note] });
  });

  it.each(["meeting", 'say "hi"', "C:\\"])("sends %j as one literal search term with the owner filter", async (searchText) => {
    const { result } = mount();
    act(() => result.current.setSearchText(searchText));
    await waitFor(() => expect(result.current.filteredMemos).toEqual([note]));
    expect(mocks.listMemos).toHaveBeenCalledTimes(1);
    expect(mocks.listMemos).toHaveBeenCalledWith(
      expect.objectContaining({
        view: ListMemosRequest_View.SUMMARY,
        filter: 'creator == "users/alice"',
        search: { keywords: [searchText] },
      }),
      { signal: expect.anything() },
    );
  });

  it("never restores stale results after changing the keyword, closing or switching accounts", async () => {
    const { result, rerender } = mount();
    await waitFor(() => expect(result.current.filteredMemos).toEqual([note]));
    const late = Promise.withResolvers<unknown>();
    mocks.listMemos.mockReturnValueOnce(late.promise);
    act(() => result.current.setSearchText("new"));
    expect(result.current.filteredMemos).toEqual([]);
    await waitFor(() => expect(mocks.listMemos).toHaveBeenCalledTimes(2));
    const { signal } = mocks.listMemos.mock.calls[1][1];
    rerender(false);
    expect(signal.aborted).toBe(true);
    await act(async () => late.resolve({ memos: [linked] }));
    expect(result.current.filteredMemos).toEqual([]);

    mocks.owner = "users/bob";
    rerender(true);
    expect(result.current.searchText).toBe("");
    expect(result.current.filteredMemos).toEqual([]);
    await waitFor(() => expect(result.current.filteredMemos).toEqual([note]));
    expect(mocks.listMemos.mock.lastCall?.[0]).toMatchObject({ filter: 'creator == "users/bob"', search: undefined });
    mocks.owner = "";
    rerender(true);
    expect(result.current.filteredMemos).toEqual([]);
  });

  it("clears candidates immediately when privacy changes, including a failed recheck", async () => {
    const { result, rerender } = mount();
    await waitFor(() => expect(result.current.filteredMemos).toEqual([note]));
    mocks.tags = { private: { blurContent: true } };
    mocks.listMemos.mockRejectedValueOnce(new Error("denied"));
    rerender(true);
    expect(result.current.filteredMemos).toEqual([]);
    await waitFor(() => expect(result.current.isFetching).toBe(false));
    expect(mocks.listMemos).toHaveBeenCalledTimes(2);
    expect(result.current.hasError).toBe(true);
    expect(result.current.filteredMemos).toEqual([]);
  });

  it("does not expose full responses from a server that ignores SUMMARY", async () => {
    const full = create(MemoSchema, { name: note.name, snippet: "Hidden", creator: mocks.owner });
    mocks.listMemos.mockResolvedValueOnce({ memos: [full] });
    const { result } = mount();
    await waitFor(() => expect(result.current.isFetching).toBe(false));
    expect(result.current.hasError).toBe(true);
    expect(result.current.filteredMemos).toEqual([]);
  });

  it("renders inert snippets or resource names and links only selectable memos", async () => {
    mocks.listMemos.mockResolvedValue({ memos: [create(MemoSchema, { name: "memos/self" }), note, linked, attachment] });
    const { result, onAddRelation } = mount();
    await waitFor(() => expect(result.current.filteredMemos).toEqual([note, linked, attachment]));
    render(
      createElement(LinkMemoDialog, {
        ...result.current,
        open: true,
        onOpenChange: vi.fn(),
        onSearchChange: result.current.setSearchText,
        onSelectMemo: result.current.addMemoRelation,
      }),
    );
    expect(await screen.findByText(attachment.name)).toBeVisible();
    expect(document.querySelector("img")).toBeNull();
    fireEvent.click(screen.getByText(linked.snippet));
    expect(onAddRelation).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(note.snippet));
    expect(onAddRelation).toHaveBeenCalledWith(
      expect.objectContaining({
        type: MemoRelation_Type.REFERENCE,
        relatedMemo: expect.objectContaining({ name: note.name, snippet: note.snippet }),
      }),
    );
  });
});

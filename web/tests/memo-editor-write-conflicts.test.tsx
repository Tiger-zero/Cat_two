import { create, toJson } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { PropsWithChildren } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useAutoSave } from "@/components/MemoEditor/edit/hooks/useAutoSave";
import { useMemoSave } from "@/components/MemoEditor/edit/hooks/useMemoSave";
import { initialEditorState } from "@/components/MemoEditor/edit/initialState";
import { cacheService } from "@/components/MemoEditor/edit/services/cacheService";
import { EditorProvider, type EditorState, useEditorStore } from "@/components/MemoEditor/edit/state";
import { AttachmentSchema } from "@/types/proto/api/attachment_service_pb";
import { type Memo, MemoSchema, Visibility } from "@/types/proto/api/memo_service_pb";

const clients = vi.hoisted(() => ({ createMemo: vi.fn(), getMemo: vi.fn(), updateMemo: vi.fn(), createReviewAnnotation: vi.fn() }));
vi.mock("@/connect", () => ({ memoServiceClient: clients, reviewServiceClient: clients }));
vi.mock("@/contexts/NewMemoContext", () => ({ useNewMemo: () => ({ markNewMemo: vi.fn() }) }));
vi.mock("@/lib/toast", () => ({ toast: { add: vi.fn() }, showErrorToast: vi.fn() }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));

const draftKey = "users/1-new:home";

function mountEditor({
  memo,
  state,
  onEditConflict,
  reviewDraftRevision,
  reviewAnnotation,
}: {
  memo?: Memo;
  state: EditorState;
  onEditConflict?: () => void;
  reviewDraftRevision?: string;
  reviewAnnotation?: Parameters<typeof useMemoSave>[0]["reviewAnnotation"];
}) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const wrapper = ({ children }: PropsWithChildren) => (
    <QueryClientProvider client={queryClient}>
      <EditorProvider initialEditorState={state}>{children}</EditorProvider>
    </QueryClientProvider>
  );
  return renderHook(
    () => {
      const autosave = useAutoSave(draftKey, true, memo, undefined, undefined, reviewDraftRevision);
      const save = useMemoSave({
        memoName: memo?.name,
        onEditConflict,
        annotationOf: reviewAnnotation && "memos/source",
        reviewAnnotation,
        ...autosave,
      });
      return { save, editor: useEditorStore(), ...autosave };
    },
    { wrapper },
  );
}

describe("editor retries and concurrent writes", () => {
  beforeEach(() => {
    cacheService.clearAll();
    localStorage.clear();
    vi.resetAllMocks();
  });

  it.each([true, false])("checks a lost review creation with its original snapshot after reload (changed: %s)", async (changed) => {
    const attachment = create(AttachmentSchema, { name: "attachments/photo", filename: "photo.png" });
    cacheService.saveNow(draftKey, { content: "first draft", attachments: [attachment] });
    const reviewAnnotation = { day: "2026-12-24", expectedRevision: "r1", onConflict: vi.fn(), onConfirmed: vi.fn() };
    clients.createReviewAnnotation.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    const first = mountEditor({ state: initialEditorState({ draftKey }), reviewAnnotation });
    await act(() => first.result.current.save());
    expect(reviewAnnotation.onConfirmed).not.toHaveBeenCalled();
    const request = clients.createReviewAnnotation.mock.calls[0][0];
    expect(request).toMatchObject({
      day: reviewAnnotation.day,
      expectedRevision: "r1",
      create: {
        idempotent: true,
        memoId: expect.any(String),
        memo: {
          content: "first draft",
          annotationOf: "memos/source",
          creationChannel: "web",
          attachments: [{ name: "attachments/photo" }],
        },
      },
    });
    first.unmount();
    const memoName = "memos/" + request.create.memoId;
    clients.createReviewAnnotation.mockResolvedValueOnce({ memoName });
    const second = mountEditor({
      state: initialEditorState({ draftKey }),
      reviewAnnotation: { ...reviewAnnotation, day: "2026-12-25", expectedRevision: "r2" },
    });
    if (changed) {
      const { editor } = second.result.current;
      act(() => editor.dispatch(editor.actions.updateContent("second draft")));
    }
    await act(() => second.result.current.save());
    expect(clients.createReviewAnnotation.mock.calls[1][0]).toEqual(request);
    expect(clients.createMemo).not.toHaveBeenCalled();
    expect(reviewAnnotation.onConfirmed).toHaveBeenCalledWith(memoName, reviewAnnotation.day);
    expect(cacheService.load(draftKey)).toBe(changed ? "second draft" : "");
    expect(cacheService.loadDraft(draftKey).createAttempt).toBeUndefined();
  });

  it("checks a pending result even after clearing the draft, and never confirms a different resource", async () => {
    const reviewAnnotation = { day: "2026-12-24", expectedRevision: "r1", onConflict: vi.fn(), onConfirmed: vi.fn() };
    cacheService.saveNow(draftKey, { content: "original text", attachments: [] });
    clients.createReviewAnnotation.mockResolvedValue({ memoName: "memos/unrelated" });
    const { result } = mountEditor({ state: initialEditorState({ draftKey }), reviewAnnotation });
    await act(() => result.current.save());
    const { editor } = result.current;
    act(() => editor.dispatch(editor.actions.updateContent("")));
    await act(() => result.current.save());
    const calls = clients.createReviewAnnotation.mock.calls;
    expect(calls).toHaveLength(2);
    expect(calls[1]).toEqual(calls[0]);
    expect(reviewAnnotation.onConfirmed).not.toHaveBeenCalled();
    expect(cacheService.loadDraft(draftKey).createAttempt?.memo.content).toBe("original text");
  });

  it.each(["memos/source", "memos/other"])("never creates a fresh annotation from recovery (%s)", async (annotationOf) => {
    const reviewAnnotation = { day: "", onConflict: vi.fn(), onConfirmed: vi.fn() };
    const memo = create(MemoSchema, { content: "original", annotationOf });
    const review = { day: "2026-11-01", expectedRevision: "r1" };
    cacheService.saveNow(draftKey, { content: "edited", attachments: [], createAttempt: { id: "frozen", memo, review } });
    clients.createReviewAnnotation.mockRejectedValue(new ConnectError("expired", Code.FailedPrecondition));
    const { result } = mountEditor({ state: initialEditorState({ draftKey }), reviewAnnotation });
    await act(() => result.current.save());
    await act(() => result.current.save());
    if (annotationOf === "memos/source") {
      expect(clients.createReviewAnnotation).toHaveBeenCalledOnce();
      expect(clients.createReviewAnnotation).toHaveBeenCalledWith(expect.objectContaining(review));
      expect(reviewAnnotation.onConflict).toHaveBeenCalledOnce();
    } else {
      expect(clients.createReviewAnnotation).not.toHaveBeenCalled();
    }
    expect(clients.createMemo).not.toHaveBeenCalled();
    expect(reviewAnnotation.onConfirmed).not.toHaveBeenCalled();
    expect(cacheService.load(draftKey)).toBe("edited");
  });

  it("retains the draft and requests a source check on a rejected revision", async () => {
    cacheService.saveNow(draftKey, { content: "unsaved", attachments: [] });
    const reviewAnnotation = { day: "2026-12-24", expectedRevision: "r1", onConflict: vi.fn(), onConfirmed: vi.fn() };
    clients.createReviewAnnotation.mockRejectedValueOnce(new ConnectError("changed", Code.Aborted));
    const { result } = mountEditor({ state: initialEditorState({ draftKey }), reviewAnnotation });
    await act(() => result.current.save());
    expect(reviewAnnotation.onConflict).toHaveBeenCalledOnce();
    expect(reviewAnnotation.onConfirmed).not.toHaveBeenCalled();
    expect(cacheService.load(draftKey)).toBe("unsaved");
    expect(cacheService.loadDraft(draftKey).createAttempt).toBeUndefined();
  });

  it("retries the same create ID without client timestamps after a lost response and reload", async () => {
    const attachment = create(AttachmentSchema, { name: "attachments/a", filename: "a.txt" });
    cacheService.saveNow(draftKey, { content: "note being saved", attachments: [attachment] });
    clients.createMemo.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
    clients.createMemo.mockImplementationOnce(async ({ memoId, memo }: { memoId: string; memo: Memo }) => ({
      ...memo,
      name: `memos/${memoId}`,
    }));
    const first = mountEditor({ state: initialEditorState({ draftKey }) });
    await act(() => first.result.current.save());
    const request = clients.createMemo.mock.calls[0][0];
    expect(request).toMatchObject({ idempotent: true, memoId: expect.any(String), memo: { content: "note being saved" } });
    expect(request.memo.createTime).toBeUndefined();
    expect(request.memo.updateTime).toBeUndefined();
    expect(cacheService.loadDraft(draftKey).createAttempt?.id).toBe(request.memoId);
    first.unmount();

    const second = mountEditor({ state: initialEditorState({ draftKey }) });
    await act(() => second.result.current.save());
    expect(clients.createMemo.mock.calls[1][0]).toEqual(request);
    expect(cacheService.readRaw(draftKey)).toBeNull();
  });

  it.each([false, true])("recovers a legacy dated submission (already committed: %s)", async (committed) => {
    const id = "legacy-calendar-create";
    const draftDay = new Date("2026-09-03T02:00:00Z");
    const previousTime = timestampFromDate(draftDay);
    const memo = create(MemoSchema, {
      content: "calendar draft",
      visibility: Visibility.PRIVATE,
      createTime: previousTime,
      updateTime: previousTime,
    });
    localStorage.setItem(
      draftKey,
      JSON.stringify({
        kind: "memos.editor-cache",
        version: 4,
        content: memo.content,
        attachments: [],
        createAttempt: { id, submittedAt: draftDay.getTime(), memo: toJson(MemoSchema, memo) },
      }),
    );
    if (committed)
      clients.createMemo.mockRejectedValueOnce(new ConnectError("existing request has different timestamps", Code.AlreadyExists));
    clients.createMemo.mockResolvedValueOnce({ ...memo, name: `memos/${id}` });
    const editor = mountEditor({ state: initialEditorState({ draftKey }) });
    await act(() => editor.result.current.save());

    expect(clients.createMemo).toHaveBeenCalledTimes(committed ? 2 : 1);
    const first = clients.createMemo.mock.calls[0][0];
    expect(first).toMatchObject({ idempotent: true, memoId: id, memo: { content: memo.content } });
    expect(first.memo.createTime).toBeUndefined();
    expect(first.memo.updateTime).toBeUndefined();
    if (committed) {
      expect(clients.createMemo.mock.calls[1][0]).toEqual({
        ...first,
        memo: { ...memo, creationChannel: "web" },
      });
    }
    expect(cacheService.readRaw(draftKey)).toBeNull();
  });

  it("carries the server revision through to the PATCH and keeps the draft on a late conflict", async () => {
    const attachment = create(AttachmentSchema, { name: "attachments/a", filename: "a.txt" });
    const memo = create(MemoSchema, { name: "memos/a", content: "earlier body", revision: "revision-1", attachments: [attachment] });
    clients.getMemo.mockResolvedValue(memo);
    clients.updateMemo.mockRejectedValue(new ConnectError("memo changed", Code.Aborted));
    const onEditConflict = vi.fn();
    const { result } = mountEditor({ memo, state: initialEditorState({ memo, draftKey }), onEditConflict });
    act(() => result.current.editor.dispatch(result.current.editor.actions.updateContent("my unfinished edit")));
    await act(() => result.current.save());

    expect(clients.updateMemo).toHaveBeenCalledWith(expect.objectContaining({ expectedRevision: "revision-1" }));
    expect(onEditConflict).toHaveBeenCalledOnce();
    expect(cacheService.loadDraft(draftKey)).toMatchObject({
      content: "my unfinished edit",
      attachments: [attachment],
      baseRevision: "revision-1",
    });
  });

  it("still saves and reuses the in-memory ID when browser storage is unavailable", async () => {
    cacheService.saveNow(draftKey, { content: "draft", attachments: [] });
    const unavailable = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new DOMException("storage unavailable", "QuotaExceededError");
    });
    try {
      clients.createMemo.mockRejectedValue(new ConnectError("retry", Code.Unavailable));
      const editor = mountEditor({ state: initialEditorState({ draftKey }) });
      await act(() => editor.result.current.save());
      await act(() => editor.result.current.save());
      expect(clients.createMemo).toHaveBeenCalledTimes(2);
      expect(clients.createMemo.mock.calls[1][0]).toEqual(clients.createMemo.mock.calls[0][0]);
      editor.unmount();
    } finally {
      unavailable.mockRestore();
    }
  });

  it("keeps the recovered draft's staged-file identity after adopting the newer server revision", () => {
    cacheService.saveNow(draftKey, { content: "older draft", attachments: [], baseRevision: "revision-1" });
    const memo = create(MemoSchema, { name: "memos/a", content: "current body", revision: "revision-2" });
    const { result, unmount } = mountEditor({
      memo,
      reviewDraftRevision: "revision-1",
      state: initialEditorState({ memo, draftKey, reviewStaleDraft: true }),
    });
    expect(result.current.editor.getState().content).toBe("older draft");
    expect(result.current.getBaseRevision()).toBe("revision-2");
    expect(result.current.getFilesRevision()).toBe("revision-1");
    act(() => result.current.editor.dispatch(result.current.editor.actions.updateContent("merged draft")));
    act(() => {
      result.current.flushDraft();
    });
    expect(cacheService.loadDraft(draftKey)).toMatchObject({ baseRevision: "revision-2", stagedFilesRevision: "revision-1" });
    unmount();
    const reopened = mountEditor({ memo, state: initialEditorState({ memo, draftKey }) });
    expect(reopened.result.current.getFilesRevision()).toBe("revision-1");
  });

  it("uses the staged revision from a file-only draft when there is no saved text", () => {
    const memo = create(MemoSchema, { name: "memos/a", content: "current body", revision: "revision-2" });
    const editor = mountEditor({
      memo,
      reviewDraftRevision: "revision-1",
      state: initialEditorState({ memo, draftKey, reviewStaleDraft: true }),
    });
    expect(editor.result.current.editor.getState().content).toBe("current body");
    expect(editor.result.current.getFilesRevision()).toBe("revision-1");
    expect(editor.result.current.getBaseRevision()).toBe("revision-2");
  });

  it("keeps the other tab's draft and does not submit a stale copy", async () => {
    cacheService.saveNow(draftKey, { content: "draft", attachments: [] });
    const editor = mountEditor({ state: initialEditorState({ draftKey }) });
    cacheService.saveNow(draftKey, { content: "newer draft from another tab", attachments: [] });
    await act(() => editor.result.current.save());
    expect(clients.createMemo).not.toHaveBeenCalled();
    expect(cacheService.loadDraft(draftKey).content).toBe("newer draft from another tab");
  });
});

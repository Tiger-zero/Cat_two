import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { cacheService } from "@/components/MemoEditor/edit/services/cacheService";
import MemoHistoryDialog from "@/components/MemoHistoryDialog";
import { MemoSchema, MemoVersionSchema } from "@/types/proto/api/memo_service_pb";

const calls = vi.hoisted(() => ({
  listMemoVersions: vi.fn(),
  getMemoVersion: vi.fn(),
  update: vi.fn(),
  copy: vi.fn(),
  close: vi.fn(),
  edit: vi.fn(),
  staged: vi.fn(),
  error: vi.fn(),
}));
vi.mock("@/connect", () => ({ memoServiceClient: calls }));
vi.mock("@/hooks/useMemoQueries", () => ({ memoKeys: { all: ["memos"] }, useUpdateMemo: () => ({ mutateAsync: calls.update }) }));
vi.mock("@/components/MemoEditor/edit/services/stagedDraftFiles", () => ({ findFirstStagedDraftKey: calls.staged }));
vi.mock("@/lib/memo-editing-activity", () => ({ recordMemoEditingActivity: vi.fn() }));
vi.mock("@/lib/toast", () => ({ showErrorToast: calls.error, toast: { add: vi.fn() } }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key, translate: (key: string) => key }));
vi.mock("copy-to-clipboard", () => ({ default: calls.copy }));

const memo = create(MemoSchema, { name: "memos/a", creator: "users/1", content: "报价 25 元", revision: "15:3" });
const key = "users/1-edit:memos/a";
const old = create(MemoVersionSchema, {
  revision: 2n,
  snapshotTime: timestampFromDate(new Date("2026-12-27T16:00:00Z")),
  content: "报价 18 元",
  canRestore: true,
});
function open() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = (revision: string) => (
    <QueryClientProvider client={client}>
      <MemoHistoryDialog memo={{ ...memo, revision }} triggerRef={{ current: null }} onClose={calls.close} onEdit={calls.edit} />
    </QueryClientProvider>
  );
  const { rerender } = render(view(memo.revision));
  return { changeRevision: (revision: string) => rerender(view(revision)), client };
}

async function askToRestore() {
  fireEvent.click(await screen.findByRole("button", { name: "memo-history.restore" }));
  const dialog = within(await screen.findByRole("alertdialog"));
  expect(dialog.getByText("memo-history.scope")).toBeVisible();
  expect(calls.update).not.toHaveBeenCalled();
  return dialog.getByRole("button", { name: "memo-history.restore" });
}

beforeEach(() => {
  localStorage.clear();
  cacheService.clearAll();
  vi.resetAllMocks();
  calls.listMemoVersions.mockResolvedValue({ versions: [old], nextBeforeRevision: 0n });
  calls.getMemoVersion.mockResolvedValue(old);
  calls.copy.mockResolvedValue(true);
});

describe("memo history", () => {
  it("compares the selected text with the current content and confirms a revision-guarded body-only update", async () => {
    open();
    const confirm = await askToRestore();
    expect(document.querySelector("time")).toHaveTextContent("2026-12-28 00:00:00");
    expect([...document.querySelectorAll("mark")].map((node) => node.textContent).sort()).toEqual(["18", "25"]);
    fireEvent.click(confirm);
    await waitFor(() => expect(calls.close).toHaveBeenCalledOnce());
    expect(calls.update).toHaveBeenCalledWith({
      update: { name: memo.name, content: old.content },
      updateMask: ["content"],
      expectedRevision: memo.revision,
    });
  });

  it("uses the exclusive page cursor, fetches only the chosen version and allows only copying unbound attachment text", async () => {
    const detached = { ...old, revision: 1n, content: "![image](/file/attachments/deleted/a.jpg)", canRestore: false };
    calls.listMemoVersions.mockResolvedValueOnce({ versions: [old], nextBeforeRevision: 2n }).mockResolvedValue({ versions: [detached] });
    calls.getMemoVersion.mockResolvedValueOnce(old).mockResolvedValue(detached);
    open();
    fireEvent.click(await screen.findByRole("button", { name: "memo.load-more" }));
    fireEvent.click(await screen.findByRole("button", { name: /#1/ }));
    expect(await screen.findByText("memo-history.detached")).toBeVisible();
    expect(calls.listMemoVersions.mock.calls[1][0]).toMatchObject({ parent: memo.name, beforeRevision: 2n });
    expect(calls.getMemoVersion.mock.calls.at(-1)?.[0]).toEqual({ parent: memo.name, revision: 1n });
    expect(screen.queryByRole("button", { name: "memo-history.restore" })).toBeNull();
    expect(document.querySelector("img")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "memo.copy-content" }));
    expect(calls.copy).toHaveBeenCalledWith(detached.content);
  });

  it("requires the local draft to be handled in the editor before reading history", async () => {
    localStorage.setItem(key, "unsaved");
    open();
    fireEvent.click(await screen.findByRole("button", { name: "editor.draft.review" }));
    expect(calls.listMemoVersions).not.toHaveBeenCalled();
    expect(calls.edit).toHaveBeenCalledOnce();
    expect(localStorage.getItem(key)).toBe("unsaved");
  });

  it("also protects file-only drafts staged in IndexedDB", async () => {
    vi.stubGlobal("indexedDB", {});
    try {
      calls.staged.mockResolvedValue(key);
      open();
      await screen.findByText("memo-history.draft");
      expect(calls.staged).toHaveBeenCalledWith([key]);
      expect(calls.listMemoVersions).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("protects memory-only drafts and keeps a failed storage check distinct from absence", async () => {
    open();
    const confirm = await askToRestore();
    vi.stubGlobal("indexedDB", {});
    try {
      calls.staged.mockRejectedValue(new Error("storage unavailable"));
      fireEvent.click(confirm);
      await screen.findByText("memo-history.unavailable");
      expect(calls.update).not.toHaveBeenCalled();
      cacheService.preserveRecovery(key, { content: "local edits", attachments: [] }, { files: [], order: [] }, null);
      fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
      await screen.findByText("memo-history.draft");
      expect(calls.update).not.toHaveBeenCalled();
    } finally {
      cacheService.discardRecovery(key);
      vi.unstubAllGlobals();
    }
  });

  it("rechecks draft storage before restoring", async () => {
    open();
    const confirm = await askToRestore();
    localStorage.setItem(key, "another tab");
    fireEvent.click(confirm);
    await screen.findByText("memo-history.draft");
    expect(calls.update).not.toHaveBeenCalled();
    expect(localStorage.getItem(key)).toBe("another tab");
  });

  it("keeps the dialog open after a conflicting revision and invalidates an open confirmation when the card changes", async () => {
    calls.update.mockRejectedValue(new ConnectError("changed", Code.Aborted));
    const { changeRevision } = open();
    fireEvent.click(await askToRestore());
    await waitFor(() => expect(calls.error).toHaveBeenCalledWith("memo-history.conflict"));
    expect(calls.close).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await screen.findByRole("button", { name: "memo-history.restore" });
    fireEvent.click(screen.getByRole("button", { name: "memo-history.restore" }));
    await screen.findByRole("alertdialog");
    changeRevision("15:4");
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(calls.update).toHaveBeenCalledOnce();
  });

  it("hides previously loaded text when the memo becomes unavailable", async () => {
    const { client } = open();
    await screen.findByRole("button", { name: "memo-history.restore" });
    calls.listMemoVersions.mockRejectedValue(new ConnectError("gone", Code.NotFound));
    await client.invalidateQueries({ queryKey: ["memos"] });
    await waitFor(() => expect(screen.queryByRole("button", { name: "memo-history.restore" })).toBeNull());
    expect(document.querySelector("mark")).toBeNull();
  });
});

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useMemoActionHandlers } from "@/components/MemoActionMenu/hooks";
import type { Memo } from "@/types/proto/api/memo_service_pb";

const mocks = vi.hoisted(() => ({
  updateMemo: vi.fn(),
  deleteMemo: vi.fn(),
  copy: vi.fn(),
}));

vi.mock("copy-to-clipboard", () => ({ default: mocks.copy }));

vi.mock("@/hooks/useMemoQueries", () => ({
  memoKeys: {
    comments: (name: string) => ["memos", name, "comments"],
    detail: (name: string) => ["memos", name, "detail"],
  },
  useUpdateMemo: () => ({ mutateAsync: mocks.updateMemo }),
  useDeleteMemo: () => ({ mutateAsync: mocks.deleteMemo }),
}));

vi.mock("@/hooks/useUserQueries", () => ({
  userKeys: { stats: () => ["users", "stats"] },
}));

vi.mock("@/contexts/InstanceContext", () => ({
  useInstance: () => ({ profile: { instanceUrl: "" } }),
}));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

vi.mock("@/lib/toast", () => ({ toast: { add: vi.fn(), close: vi.fn() }, showErrorToast: vi.fn() }));

const createMemo = (parent = ""): Memo =>
  ({
    name: "memos/1",
    creator: "users/alice",
    content: "memo",
    parent,
  }) as Memo;

const renderActions = (parent = "", parentPage?: string, annotationOf = "") => {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidateQueries = vi.spyOn(queryClient, "invalidateQueries");
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={["/memos/1"]}>{children}</MemoryRouter>
    </QueryClientProvider>
  );

  const rendered = renderHook(
    () => {
      const location = useLocation();
      const handlers = useMemoActionHandlers({
        memo: { ...createMemo(parent), annotationOf },
        parentPage,
        setDeleteDialogOpen: vi.fn(),
      });
      return { handlers, pathname: location.pathname, search: location.search };
    },
    { wrapper },
  );
  return { ...rendered, invalidateQueries };
};

describe("Memo detail mutation navigation", () => {
  beforeEach(() => {
    mocks.updateMemo.mockReset().mockResolvedValue(undefined);
    mocks.deleteMemo.mockReset().mockResolvedValue(undefined);
    mocks.copy.mockReset();
  });

  it("returns to the full Space origin after deleting a memo detail", async () => {
    const origin = "/spaces/product?filter=tagSearch%3Awork%2CdisplayTime%3A2026-09-06";
    const { result } = renderActions("", origin);
    await act(() => result.current.handlers.confirmDeleteMemo());
    expect(result.current.pathname + result.current.search).toBe(origin);
  });

  it("returns directly to a global origin after deleting", async () => {
    const { result } = renderActions();

    await act(async () => {
      await result.current.handlers.confirmDeleteMemo();
    });

    await waitFor(() => expect(result.current.pathname).toBe("/"));
  });

  it("refreshes a parent memo after deleting one of its comments", async () => {
    const { result, invalidateQueries } = renderActions("memos/parent");

    await act(async () => {
      await result.current.handlers.confirmDeleteMemo();
    });

    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: ["memos", "memos/parent", "comments"] });
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: ["memos", "memos/parent", "detail"] });
  });

  it("refreshes the original note's annotation count after removing an annotation", async () => {
    const { result, invalidateQueries } = renderActions("", undefined, "memos/original");
    await act(() => result.current.handlers.confirmDeleteMemo());
    expect(invalidateQueries).toHaveBeenCalledWith({ queryKey: ["memos", "memos/original", "detail"] });
  });

  it.each([
    ["", "http://localhost:3000/memos/1"],
    ["memos/parent", "http://localhost:3000/memos/parent#1"],
  ])("copies a link that lands on the memo, or on the comment inside its parent (parent: %s)", (parent, link) => {
    const { result } = renderActions(parent);
    act(() => result.current.handlers.handleCopyLink());
    expect(mocks.copy).toHaveBeenCalledWith(link);
  });
});

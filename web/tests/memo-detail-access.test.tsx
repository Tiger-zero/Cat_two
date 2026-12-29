import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useTagNavigation } from "@/components/MemoEditor/view/useTagNavigation";
import { createMemoNavigationState } from "@/components/MemoView/navigation";
import { MemoFilterProvider, parseFilterQuery } from "@/contexts/MemoFilterContext";
import { memoKeys } from "@/hooks/useMemoQueries";
import MemoDetail from "@/pages/MemoDetail";
import { RequireAuthRoute } from "@/router/guards";
import { type Memo, MemoSchema } from "@/types/proto/api/memo_service_pb";

const state = vi.hoisted(() => ({
  currentUser: undefined as { name: string } | undefined,
  getMemo: vi.fn(),
  listRelatedMemos: vi.fn(),
  listMemoComments: vi.fn(),
  setMemoDetail: vi.fn(),
  toastError: vi.fn(),
}));
vi.mock("@/connect", () => ({ memoServiceClient: state }));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => ({ currentUser: state.currentUser, isInitialized: true }) }));
vi.mock("@/contexts/InstanceContext", () => ({ useInstance: () => ({ isInitialized: true }) }));
vi.mock("@/contexts/AppSidebarContext", () => ({ useAppSidebar: () => ({ setMemoDetail: state.setMemoDetail }) }));
vi.mock("@/components/MemoView", () => ({
  default: function Card({ memo, parentPage }: { memo: Memo; parentPage: string }) {
    const navigateToTag = useTagNavigation(parentPage);
    return (
      <article>
        {memo.content}
        <button type="button" onClick={() => navigateToTag("工作")}>
          #工作
        </button>
      </article>
    );
  },
}));
vi.mock("@/components/MemoView/MemoViewContext", () => ({ computeCommentAmount: () => 0 }));
vi.mock("@/components/MemoCommentSection", () => ({ default: () => null }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));
vi.mock("@/lib/toast", () => ({ toast: { add: state.toastError, close: vi.fn() }, showErrorToast: state.toastError }));

function SignInDestination() {
  const { search } = useLocation();
  return <div>Sign in to continue to {new URLSearchParams(search).get("redirect")}</div>;
}

function renderDetail(client: QueryClient, name = "memos/restored", from?: string) {
  const detail = (
    <MemoFilterProvider>
      <MemoDetail />
    </MemoFilterProvider>
  );
  const router = createMemoryRouter(
    [
      { element: <RequireAuthRoute />, children: [{ path: "/memos/:uid", element: detail }] },
      { path: "/", element: <div>List</div> },
      { path: "/auth", element: <SignInDestination /> },
      { path: "/404", element: <div>not found</div> },
    ],
    { initialEntries: from ? [from, { pathname: `/${name}`, state: createMemoNavigationState(from) }] : [`/${name}`] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}
const createClient = () => new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });

describe("memo detail access recovery", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.currentUser = { name: "users/alice" };
    state.listMemoComments.mockResolvedValue({ comments: [], nextPageToken: "" });
  });

  it("replaces the detail but keeps its list filters when following a related memo", async () => {
    const feed = "/?sort=oldest&filter=displayTime:2024-02-29,excludeAny:old,includeAny:first";
    state.getMemo.mockImplementation(async ({ name }) => create(MemoSchema, { name, content: name }));
    state.listRelatedMemos.mockResolvedValue({ memos: [{ name: "memos/b", snippet: "Related", sharedTags: [], reason: 1 }] });
    const router = renderDetail(createClient(), "memos/a", feed);
    await screen.findByText("memos/a");
    fireEvent.click(screen.getByRole("button", { name: "related-memos.title" }));
    fireEvent.click(await screen.findByRole("link", { name: /Related/ }));
    expect(await screen.findByText("memos/b")).toBeVisible();
    expect(screen.queryByText("memos/a")).toBeNull();
    expect(screen.getAllByRole("article")).toHaveLength(1);
    expect(router.state.location.state.from).toBe("/memos/a");
    fireEvent.click(screen.getByText("#工作"));
    expect(router.state.location.pathname).toBe("/");
    const params = new URLSearchParams(router.state.location.search);
    expect(params.get("sort")).toBe("oldest");
    expect(parseFilterQuery(params.get("filter"))).toEqual([
      { factor: "displayTime", value: "2024-02-29" },
      { factor: "excludeAny", value: "old" },
      { factor: "tagSearch", value: "工作" },
    ]);
    await act(() => router.navigate(-1));
    expect(router.state.location.pathname).toBe("/memos/b");
    await act(() => router.navigate(-1));
    expect(router.state.location.pathname).toBe("/memos/a");
    await act(() => router.navigate(1));
    fireEvent.click(screen.getByText("#工作"));
    expect(router.state.location.search).toBe(`?${params}`);
  });

  it.each(["fresh", "stale"])("revalidates a %s cached denial before showing a restored memo", async (freshness) => {
    const client = createClient();
    const name = "memos/restored";
    client.setQueryData(memoKeys.detail(name), null, { updatedAt: freshness === "fresh" ? Date.now() : 1 });
    let resolve!: (memo: Memo) => void;
    let signal!: AbortSignal;
    state.getMemo.mockImplementation((_, options) => {
      signal = options.signal;
      return new Promise<Memo>((done) => {
        resolve = done;
      });
    });
    renderDetail(client);
    await waitFor(() => expect(state.getMemo).toHaveBeenCalledOnce());
    expect(screen.queryByText("not found")).not.toBeInTheDocument();
    expect(signal.aborted).toBe(false);
    await act(async () => resolve(create(MemoSchema, { name, content: "Restored memo" })));
    expect(await screen.findByText("Restored memo")).toBeInTheDocument();
    expect(screen.queryByText("not found")).not.toBeInTheDocument();
    client.clear();
  });

  it.each([Code.PermissionDenied, Code.NotFound])("redirects only after revalidation confirms denial (%s)", async (code) => {
    const client = createClient();
    client.setQueryData(memoKeys.detail("memos/restored"), null, { updatedAt: 1 });
    let reject!: (error: Error) => void;
    state.getMemo.mockImplementation(
      () =>
        new Promise((_, fail) => {
          reject = fail;
        }),
    );
    renderDetail(client);
    await waitFor(() => expect(state.getMemo).toHaveBeenCalledOnce());
    expect(screen.queryByText("not found")).not.toBeInTheDocument();
    await act(async () => reject(new ConnectError("denied", code)));
    expect(await screen.findByText("not found")).toBeInTheDocument();
    client.clear();
  });

  it("does not treat a failed revalidation as a renewed denial", async () => {
    const client = createClient();
    client.setQueryData(memoKeys.detail("memos/restored"), null, { updatedAt: 1 });
    state.getMemo.mockRejectedValue(new ConnectError("offline", Code.Unavailable));
    renderDetail(client);
    await waitFor(() => expect(state.toastError).toHaveBeenCalled());
    expect(screen.queryByText("not found")).not.toBeInTheDocument();
    client.clear();
  });

  it("preserves the direct link for a guest without requesting memo data", async () => {
    state.currentUser = undefined;
    const client = createClient();
    renderDetail(client);
    expect(await screen.findByText("Sign in to continue to /memos/restored")).toBeInTheDocument();
    expect(state.getMemo).not.toHaveBeenCalled();
    expect(state.listMemoComments).not.toHaveBeenCalled();
    client.clear();
  });

  it("lets a signed-in user retry after a parent returns 401", async () => {
    const client = createClient();
    const comment = create(MemoSchema, { name: "memos/comment", content: "My comment", parent: "memos/private-parent" });
    state.getMemo.mockImplementation(({ name }) =>
      name === comment.name ? Promise.resolve(comment) : Promise.reject(new ConnectError("authentication required", Code.Unauthenticated)),
    );
    renderDetail(client, comment.name);
    expect(await screen.findByText("memo.parent-load-error")).toBeInTheDocument();
    expect(screen.getByText("My comment")).toBeInTheDocument();
    expect(screen.queryByText("not found")).not.toBeInTheDocument();
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "search.retry" })).toBeInTheDocument();
    expect(state.setMemoDetail).toHaveBeenLastCalledWith(
      expect.objectContaining({
        parentStatus: "error",
        parentMemo: undefined,
      }),
    );
    client.clear();
  });

  it("lets a signed-in user retry a transient parent error", async () => {
    const client = createClient();
    const comment = create(MemoSchema, { name: "memos/comment", content: "My comment", parent: "memos/parent" });
    let parentAvailable = false;
    state.getMemo.mockImplementation(({ name }) =>
      name === comment.name
        ? Promise.resolve(comment)
        : parentAvailable
          ? Promise.resolve(create(MemoSchema, { name, content: "Parent memo" }))
          : Promise.reject(new ConnectError("offline", Code.Unavailable)),
    );
    renderDetail(client, comment.name);
    const retry = await screen.findByRole("button", { name: "search.retry" });
    parentAvailable = true;
    fireEvent.click(retry);
    expect(await screen.findByRole("link", { name: "Parent memo" })).toBeInTheDocument();
    expect(screen.getByText("My comment")).toBeInTheDocument();
    client.clear();
  });
});

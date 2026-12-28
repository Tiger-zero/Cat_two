import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  type InfiniteData,
  type Mutation,
  type MutationKey,
  notifyManager,
  type QueryClient,
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useCallback, useSyncExternalStore } from "react";
import { memoServiceClient, reviewServiceClient } from "@/connect";
import { attachmentKeys } from "@/hooks/useAttachmentQueries";
import { userKeys } from "@/hooks/useUserQueries";
import { isFilterTooLong } from "@/lib/cel-filter";
import { DEFAULT_LIST_MEMOS_PAGE_SIZE } from "@/lib/constants";
import { shouldRetry } from "@/lib/query-client";
import { trashQueryKey } from "@/lib/trash";
import type { ListMemosRequest, ListMemosResponse, Memo, Reaction } from "@/types/proto/api/memo_service_pb";
import { ListMemoCommentsRequestSchema, ListMemosRequestSchema, MemoSchema } from "@/types/proto/api/memo_service_pb";
import { translate } from "@/utils/i18n";

// Query keys factory for consistent cache management
export const memoKeys = {
  all: ["memos"] as const,
  lists: () => [...memoKeys.all, "list"] as const,
  list: (filters: Partial<ListMemosRequest>) => [...memoKeys.lists(), filters] as const,
  details: () => [...memoKeys.all, "detail"] as const,
  detail: (name: string) => [...memoKeys.details(), name] as const,
  comments: (name: string) => [...memoKeys.all, "comments", name] as const,
  linkMetadata: (url: string) => [...memoKeys.all, "linkMetadata", url] as const,
};

export const memoDetailQueryOptions = (name: string) =>
  queryOptions({
    queryKey: memoKeys.detail(name),
    queryFn: async ({ client, signal }) => {
      try {
        return await memoServiceClient.getMemo({ name }, { signal });
      } catch (error) {
        if (!isMemoUnavailableError(error)) throw error;
        // Store a content-free result, replacing any formerly readable detail.
        // Remove copies and snippets so collection fallbacks cannot revive them.
        discardUnavailableMemo(client, name);
        return null;
      }
    },
    retry: shouldRetry,
    staleTime: 1000 * 10,
    // A previous denial cannot establish access on a new visit, even while fresh.
    refetchOnMount: (query) => (query.state.data === null ? "always" : true),
  });

export function isMemoUnavailableError(error: unknown): boolean {
  return error instanceof ConnectError && (error.code === Code.PermissionDenied || error.code === Code.NotFound);
}

function discardUnavailableMemo(client: QueryClient, name: string) {
  const stripRelations = (memo: Memo): Memo => {
    const relations = memo.relations.filter((relation) => relation.memo?.name !== name && relation.relatedMemo?.name !== name);
    return relations.length === memo.relations.length ? memo : { ...memo, relations };
  };
  for (const [key, data] of client.getQueriesData<unknown>({ queryKey: memoKeys.all })) {
    let next: unknown;
    if (isMemo(data)) next = data.name === name ? data : stripRelations(data);
    else next = mapMemoCollection(data, (memos) => filterMemos(memos, (memo) => memo.name !== name, stripRelations));
    if (next !== data) client.setQueryData(key, next);
  }
}

type MemoPatch = Partial<Memo> & Pick<Memo, "name">;

// The shapes a memo query holds: a memo list response (`memos`), a comment list
// response (`comments`), the infinite-query pages of either response, or one
// memo (a detail or a shared memo).

function isMemo(data: unknown): data is Memo {
  return typeof data === "object" && data !== null && typeof (data as { name?: unknown }).name === "string" && "content" in data;
}

function isMemoListResponse(data: unknown): data is ListMemosResponse {
  return typeof data === "object" && data !== null && Array.isArray((data as { memos?: unknown }).memos);
}

function isMemoCommentsResponse(data: unknown): data is { comments: Memo[] } {
  return typeof data === "object" && data !== null && Array.isArray((data as { comments?: unknown }).comments);
}

function isInfiniteData(data: unknown): data is InfiniteData<unknown> {
  return typeof data === "object" && data !== null && Array.isArray((data as { pages?: unknown }).pages);
}

function memosOfPage(page: unknown): Memo[] | undefined {
  if (isMemoListResponse(page)) return page.memos;
  if (isMemoCommentsResponse(page)) return page.comments;
  return undefined;
}

/** Replaces a page's memos, keeping the page's reference when the memos did not change. */
function withMemos<T>(page: T, memos: Memo[]): T {
  if (memosOfPage(page) === memos) return page;
  if (isMemoListResponse(page)) return { ...page, memos } as T;
  return { ...(page as object), comments: memos } as T;
}

/** Maps every page of memos in a collection query, keeping references where nothing changed. */
function mapMemoCollection<T>(data: T, map: (memos: Memo[]) => Memo[]): T {
  if (isInfiniteData(data)) {
    const pages = data.pages.map((page) => mapMemoCollection(page, map));
    return pages.some((page, index) => page !== data.pages[index]) ? ({ ...data, pages } as T) : data;
  }
  const memos = memosOfPage(data);
  return memos ? withMemos(data, map(memos)) : data;
}

function filterMemos(memos: Memo[], keep: (memo: Memo) => boolean, map: (memo: Memo) => Memo = (memo) => memo): Memo[] {
  const next = memos.filter(keep).map(map);
  return next.length === memos.length && next.every((memo, index) => memo === memos[index]) ? memos : next;
}

function patchMemos(memos: Memo[], update: MemoPatch): Memo[] {
  let changed = false;
  const next = memos.map((memo) => {
    if (memo.name !== update.name) return memo;
    changed = true;
    return { ...memo, ...update };
  });
  return changed ? next : memos;
}

function* memosInQueryData(data: unknown): Generator<Memo> {
  if (isMemo(data)) {
    yield data;
    return;
  }
  const pages = isInfiniteData(data) ? data.pages : [data];
  for (const page of pages) {
    const memos = memosOfPage(page);
    if (memos) yield* memos;
  }
}

function findMemoInQueryData(data: unknown, name: string): Memo | undefined {
  for (const memo of memosInQueryData(data)) {
    if (memo.name === name) return memo;
  }
  return undefined;
}

// Cat_two emits <row-id>:<counter> for the writable memo state. Compare counters
// only within a row. Earlier servers and other revision formats use fetch order.
function compareMemoRevisions(left: string, right: string): number {
  if (left === right) return 0;
  const first = /^(\d+):(\d+)$/.exec(left);
  const second = /^(\d+):(\d+)$/.exec(right);
  if (!first || !second || first[1] !== second[1]) return 0;
  const firstCounter = BigInt(first[2]);
  const secondCounter = BigInt(second[2]);
  return firstCounter > secondCounter ? 1 : firstCounter < secondCounter ? -1 : 0;
}

function findNewestMemo(queryClient: QueryClient, name: string, includeDetails: boolean, freshOnly = false): Memo | undefined {
  const freshnessThreshold = freshOnly ? Date.now() - 10_000 : 0;
  let found: { memo: Memo; updatedAt: number; detail: boolean } | undefined;
  for (const { state } of queryClient.getQueryCache().findAll({ queryKey: memoKeys.all })) {
    const detail = isMemo(state.data);
    if (!includeDetails && detail) continue;
    if (freshOnly && (state.isInvalidated || state.dataUpdatedAt < freshnessThreshold)) continue;
    const memo = findMemoInQueryData(state.data, name);
    if (!memo) continue;
    // Appending a list page changes its timestamp even when this memo was not
    // fetched. Prefer an actual newer revision before using the query timestamp.
    const order = found
      ? compareMemoRevisions(memo.revision, found.memo.revision) ||
        state.dataUpdatedAt - found.updatedAt ||
        Number(detail) - Number(found.detail)
      : 1;
    if (order > 0) found = { memo, updatedAt: state.dataUpdatedAt, detail };
  }
  return found?.memo;
}

/** Seeds a detail query from a cached list or comment page. A cached denial wins. */
export function findMemoInCollectionQueries(queryClient: QueryClient, name: string, freshOnly = false): Memo | undefined {
  if (queryClient.getQueryData(memoKeys.detail(name)) === null) return undefined;
  return findNewestMemo(queryClient, name, false, freshOnly);
}

/** The newest cached copy of a memo, or `null` if its detail query denied access. */
export function findMemoRecord(queryClient: QueryClient, name: string): Memo | null | undefined {
  if (queryClient.getQueryData(memoKeys.detail(name)) === null) return null;
  return findNewestMemo(queryClient, name, true);
}

function patchMemoInCollectionQueries(queryClient: QueryClient, update: MemoPatch) {
  queryClient.setQueriesData<unknown>({ queryKey: memoKeys.all }, (data: unknown) =>
    isMemo(data) ? data : mapMemoCollection(data, (memos) => patchMemos(memos, update)),
  );
}

/** Updates reactions wherever a memo is cached without replacing its other fields. */
export function updateMemoReactions(queryClient: QueryClient, name: string, update: (reactions: Reaction[]) => Reaction[]) {
  const current = findMemoRecord(queryClient, name);
  if (!current) return;
  const reactions = update(current.reactions);
  const patch = (memo: Memo) => (memo.name === name ? { ...memo, reactions } : memo);
  queryClient.setQueriesData<unknown>({ queryKey: memoKeys.all }, (data: unknown) =>
    isMemo(data) ? patch(data) : mapMemoCollection(data, (memos) => memos.map(patch)),
  );
}

/**
 * A memo by name, read from whatever query already holds it, with no request of its
 * own: a card in a list reads the list's copy and follows the list's refetches and the
 * mutations' optimistic patches. Returns `null` for a memo recorded as unavailable and
 * `undefined` for one no query holds.
 */
export function useMemoRecord(name: string): Memo | null | undefined {
  const queryClient = useQueryClient();
  const subscribe = useCallback(
    (onChange: () => void) => {
      // Queries can be added during another component's render. Defer these
      // notifications in the same way as React Query's own observers.
      const notify = notifyManager.batchCalls(onChange);
      return queryClient.getQueryCache().subscribe((event) => {
        if (event.query.queryKey[0] !== memoKeys.all[0]) return;
        if (event.query.queryKey[1] === "linkMetadata") return;
        if (event.query.queryKey[1] === "detail" && event.query.queryKey[2] !== name) return;
        if (event.type === "added" || event.type === "removed" || event.type === "updated") notify();
      });
    },
    [name, queryClient],
  );
  const getSnapshot = useCallback(() => findMemoRecord(queryClient, name), [queryClient, name]);
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}

/**
 * A memo by name for a surface that shows it: the copy a query already holds, or else
 * one fetch of the detail. Unlike `useMemo`, it never refetches on its own, so a list
 * of cards costs no requests beyond the list's.
 */
export function useMemoByName(name: string, options?: { enabled?: boolean }) {
  const record = useMemoRecord(name);
  const query = useQuery({
    ...memoDetailQueryOptions(name),
    enabled: (options?.enabled ?? true) && record === undefined,
  });
  const data = record ?? undefined;
  return {
    data,
    isUnavailable: record === null,
    isLoading: record === undefined && query.isLoading,
    error: record === undefined ? query.error : null,
  };
}

export function useMemos(request: Partial<ListMemosRequest> = {}) {
  return useQuery({
    queryKey: memoKeys.list(request),
    queryFn: async () => {
      const response = await memoServiceClient.listMemos(create(ListMemosRequestSchema, request as Record<string, unknown>));
      return response;
    },
  });
}

export function useInfiniteMemos(request: Partial<ListMemosRequest> = {}, options?: { enabled?: boolean }) {
  return useInfiniteQuery({
    queryKey: memoKeys.list(request),
    queryFn: async ({ pageParam, signal }) => {
      // History, calendar and sidebar changes can bypass the search form.
      if (isFilterTooLong(request.filter)) throw new ConnectError(translate("search.too-long"), Code.InvalidArgument);
      const response = await memoServiceClient.listMemos(
        create(ListMemosRequestSchema, {
          ...request,
          pageToken: pageParam || "",
        } as Record<string, unknown>),
        { signal },
      );
      return response;
    },
    initialPageParam: "",
    getNextPageParam: (lastPage) => lastPage.nextPageToken || undefined,
    staleTime: 1000 * 60,
    gcTime: 1000 * 60 * 5,
    enabled: options?.enabled ?? true,
  });
}

export function useMemo(name: string, options?: { enabled?: boolean }) {
  const query = useQuery({
    ...memoDetailQueryOptions(name),
    enabled: options?.enabled ?? true,
  });
  return { ...query, data: query.data ?? undefined, isUnavailable: query.data === null };
}

function isHTTPURL(url: string): boolean {
  try {
    const parsed = new URL(url);
    return parsed.protocol === "http:" || parsed.protocol === "https:";
  } catch {
    return false;
  }
}

export function useLinkMetadata(url: string, options?: { enabled?: boolean }) {
  const trimmedUrl = url.trim();

  return useQuery({
    queryKey: memoKeys.linkMetadata(trimmedUrl),
    queryFn: async () => {
      const metadata = await memoServiceClient.getLinkMetadata({ url: trimmedUrl });
      return metadata;
    },
    enabled: (options?.enabled ?? true) && isHTTPURL(trimmedUrl),
    staleTime: 1000 * 60 * 60 * 24,
    gcTime: 1000 * 60 * 60 * 24,
  });
}

/** Creates a memo, or a comment on `parent`; the server fills the comment's parent and relation. */
export function useCreateMemo(reviewing = false) {
  const queryClient = useQueryClient();

  return useMutation({
    ...(reviewing && { retry: false, networkMode: "always" as const, gcTime: 0 }),
    mutationFn: async ({
      memo,
      parent,
      id,
      review,
    }: {
      memo: Memo;
      parent?: string;
      id?: string;
      review?: { day: string; expectedRevision: string };
    }) => {
      const webMemo = { ...memo, creationChannel: "web" };
      if (review) {
        const { memoName } = await reviewServiceClient.createReviewAnnotation({
          ...review,
          create: { memo: webMemo, memoId: id, idempotent: true },
        });
        if (!id || memoName !== `memos/${id}`) throw new ConnectError("Unconfirmed review annotation", Code.Unknown);
        return { name: memoName, annotationOf: memo.annotationOf };
      }
      return parent
        ? await memoServiceClient.createMemoComment({ parent, comment: webMemo, commentId: id, idempotent: id ? true : undefined })
        : await memoServiceClient.createMemo({ memo: webMemo, memoId: id, idempotent: id ? true : undefined });
    },
    onSuccess: (newMemo, { parent, review }) => {
      if (!review) queryClient.setQueryData(memoKeys.detail(newMemo.name), newMemo);
      queryClient.invalidateQueries({ queryKey: memoKeys.lists() });
      if (newMemo.annotationOf) {
        queryClient.invalidateQueries({ queryKey: memoKeys.detail(newMemo.annotationOf) });
      }
      if (parent) {
        // The parent's comment list and its comment count.
        queryClient.invalidateQueries({ queryKey: memoKeys.comments(parent) });
        queryClient.invalidateQueries({ queryKey: memoKeys.detail(parent) });
      }
      queryClient.invalidateQueries({ queryKey: userKeys.stats() });
      // Creating a memo can bind previously unlinked attachments.
      queryClient.invalidateQueries({ queryKey: attachmentKeys.lists() });
    },
  });
}

/**
 * Resolves when the update made with `variables` is the oldest of its memo's updates still pending. A memo's updates
 * are sent one at a time, in the order they were made: sent together, two quick updates of one memo (pin then unpin)
 * can finish in either order, and the older reply would overwrite the newer change in the cache. React Query's
 * `scope` orders mutations the same way, but holds a queued one while the page is hidden, so an update made just
 * before leaving the tab would stay unsent until the return.
 */
function memoUpdateTurn(queryClient: QueryClient, mutationKey: MutationKey, variables: unknown): Promise<void> {
  const cache = queryClient.getMutationCache();
  // An update no longer in the cache (the client was cleared) has nothing left to wait for.
  const isTurn = () =>
    cache.findAll({ mutationKey, exact: true, status: "pending" }).findIndex((mutation) => mutation.state.variables === variables) <= 0;
  if (isTurn()) return Promise.resolve();
  return new Promise((resolve) => {
    const unsubscribe = cache.subscribe(() => {
      if (!isTurn()) return;
      unsubscribe();
      resolve();
    });
  });
}

/** What a memo update keeps while it is pending: the memo to roll back to, and its optimistic patch. */
type MemoUpdateContext = { previousMemo?: Memo; memoPatch?: MemoPatch };
type MemoUpdateVariables = { update: Partial<Memo>; updateMask: string[]; expectedRevision?: string; taskBaseContent?: string };

// A queued task can adopt the revision of its own locally committed predecessor.
// A refetch may contain someone else's edits and must never authorize this update.
const taskRevisions = new WeakMap<MemoUpdateVariables, string>();

/** Updates memo `name`; its updates share one queue. Only a caller with no memo to update yet passes `undefined`. */
export function useUpdateMemo(name: string | undefined) {
  const queryClient = useQueryClient();
  // A key per memo, which is what its queue is found by. A hook that moves to another memo detaches from its running
  // update, which would otherwise take on the new key and leave its memo's queue.
  const mutationKey = ["memo-update", name];
  // This memo's updates queued behind the one settling now, oldest first. That one still counts as pending and is the oldest.
  const queuedUpdates = () => queryClient.getMutationCache().findAll({ mutationKey, exact: true, status: "pending" }).slice(1);
  // Puts the queued updates on `base`, the memo as the update settling now leaves it: each takes the memo under it as
  // its rollback snapshot and adds its optimistic patch. A snapshot taken earlier holds the patches of the updates ahead
  // of it, saved or not, and none of their replies. Returns the memo with every queued patch on it.
  const rebaseQueued = (base: Memo, queued: Mutation[]) =>
    queued.reduce((memo, { state }) => {
      const context = state.context as MemoUpdateContext | undefined;
      if (!context?.memoPatch) return memo;
      context.previousMemo = memo;
      return { ...memo, ...context.memoPatch };
    }, base);
  // Refetches what an update changes outside the memo itself: the lists it belongs to, and its parent's comments.
  const invalidateAround = (memo: Memo) => {
    queryClient.invalidateQueries({ queryKey: memoKeys.lists() });
    if (memo.parent) {
      // The parent's comment list, and the parent itself, which carries the comment relation.
      queryClient.invalidateQueries({ queryKey: memoKeys.comments(memo.parent) });
      queryClient.invalidateQueries({ queryKey: memoKeys.detail(memo.parent) });
    }
  };

  return useMutation({
    mutationKey,
    mutationFn: async (variables: MemoUpdateVariables) => {
      await memoUpdateTurn(queryClient, mutationKey, variables);
      if (variables.taskBaseContent !== undefined) {
        const pending = queryClient.getMutationCache().findAll({ mutationKey, exact: true, status: "pending" });
        const context = pending.find((mutation) => mutation.state.variables === variables)?.state.context as MemoUpdateContext | undefined;
        if (context?.previousMemo?.content !== variables.taskBaseContent) {
          throw new ConnectError("task changed since it was read", Code.Aborted);
        }
      }
      const memo = await memoServiceClient.updateMemo({
        memo: create(MemoSchema, variables.update as Record<string, unknown>),
        updateMask: create(FieldMaskSchema, { paths: variables.updateMask }),
        expectedRevision: taskRevisions.get(variables) ?? (variables.expectedRevision || undefined),
      });
      return memo;
    },
    onMutate: async ({ update }): Promise<MemoUpdateContext> => {
      if (!update.name) {
        return {};
      }

      // Cancel outgoing refetches to prevent race conditions
      await queryClient.cancelQueries({ queryKey: memoKeys.all });

      // Snapshot previous value for rollback on error
      const previousMemo = findMemoRecord(queryClient, update.name) ?? undefined;
      const memoPatch: MemoPatch = { ...update, name: update.name };

      // Optimistically update the cache
      if (previousMemo) {
        queryClient.setQueryData(memoKeys.detail(update.name), { ...previousMemo, ...memoPatch });
      }
      patchMemoInCollectionQueries(queryClient, memoPatch);

      return { previousMemo, memoPatch };
    },
    onError: (_err, _variables, context) => {
      const queued = queuedUpdates();
      const previousMemo = context?.previousMemo;
      // Roll back to the memo before this update, with the patches of the updates queued behind it kept on top
      if (previousMemo) {
        const restored = rebaseQueued(previousMemo, queued);
        queryClient.setQueryData(memoKeys.detail(previousMemo.name), restored);
        patchMemoInCollectionQueries(queryClient, restored);
      }
      // A newer update queued behind this one refetches instead: a refetch sent now could answer after its reply.
      if (queued.length > 0) return;
      if (!previousMemo) {
        queryClient.invalidateQueries({ queryKey: memoKeys.all });
        return;
      }
      // The server's copy, in case it is what refused the update, and the refetches an update saved ahead of this one
      // left to it.
      queryClient.invalidateQueries({ queryKey: memoKeys.detail(previousMemo.name) });
      invalidateAround(previousMemo);
    },
    onSuccess: (updatedMemo, variables) => {
      const queued = queuedUpdates();
      const next = queued[0]?.state.variables as MemoUpdateVariables | undefined;
      const sentRevision = taskRevisions.get(variables) ?? variables.expectedRevision;
      if (
        next &&
        next.taskBaseContent === updatedMemo.content &&
        sentRevision &&
        updatedMemo.revision &&
        (next.expectedRevision === sentRevision || next.expectedRevision === variables.expectedRevision)
      ) {
        taskRevisions.set(next, updatedMemo.revision);
      }
      // Invalidate user stats
      queryClient.invalidateQueries({ queryKey: userKeys.stats() });
      // The updated memo may link or unlink attachments.
      queryClient.invalidateQueries({ queryKey: attachmentKeys.lists() });
      // Update cache with server response, under the patches of the updates queued behind this one
      const memo = rebaseQueued(updatedMemo, queued);
      queryClient.setQueryData(memoKeys.detail(updatedMemo.name), memo);
      patchMemoInCollectionQueries(queryClient, memo);
      // A newer update queued behind this one refetches instead: a refetch sent now could answer after its reply.
      if (queued.length > 0) return;
      invalidateAround(updatedMemo);
    },
  });
}

export function useDeleteMemo() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (name: string) => {
      await memoServiceClient.deleteMemo({ name });
      return name;
    },
    onSuccess: (name) => {
      // Remove from cache
      queryClient.removeQueries({ queryKey: memoKeys.detail(name) });
      // Invalidate lists
      queryClient.invalidateQueries({ queryKey: memoKeys.lists() });
      // Invalidate user stats
      queryClient.invalidateQueries({ queryKey: userKeys.stats() });
      // Memo deletion can remove or unlink associated attachments.
      queryClient.invalidateQueries({ queryKey: attachmentKeys.lists() });
      queryClient.invalidateQueries({ queryKey: trashQueryKey });
    },
  });
}

export function useMemoComments(name: string, options?: { enabled?: boolean; pageSize?: number }) {
  return useQuery({
    queryKey: [...memoKeys.comments(name), options?.pageSize ?? 0],
    queryFn: async () => {
      const response = await memoServiceClient.listMemoComments(
        create(ListMemoCommentsRequestSchema, {
          parent: name,
          pageSize: options?.pageSize ?? 0,
        }),
      );
      return response;
    },
    enabled: options?.enabled ?? true,
    staleTime: 1000 * 60, // 1 minute
  });
}

// useInfiniteMemoComments paginates through every comment via nextPageToken, instead of
// stopping at the server's default page size (the cause of comments being truncated to 10).
export function useInfiniteMemoComments(name: string, options?: { enabled?: boolean; pageSize?: number }) {
  const pageSize = options?.pageSize ?? DEFAULT_LIST_MEMOS_PAGE_SIZE;
  return useInfiniteQuery({
    queryKey: [...memoKeys.comments(name), "infinite", pageSize],
    queryFn: async ({ pageParam }) => {
      const response = await memoServiceClient.listMemoComments(
        create(ListMemoCommentsRequestSchema, {
          parent: name,
          pageSize,
          pageToken: pageParam || "",
        }),
      );
      return response;
    },
    initialPageParam: "",
    getNextPageParam: (lastPage) => lastPage.nextPageToken || undefined,
    select: (data) => data.pages.flatMap((page) => page.comments),
    enabled: options?.enabled ?? true,
    staleTime: 1000 * 60, // 1 minute
  });
}

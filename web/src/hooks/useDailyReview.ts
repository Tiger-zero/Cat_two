import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { reviewServiceClient } from "@/connect";
import { getToday } from "@/lib/calendar-utils";
import { hasConnectCode } from "@/lib/error";
import { getSSEStatus, subscribeSSEStatus } from "@/lib/sse-status";
import { type ReviewDay, ReviewState, type SetReviewStateRequest } from "@/types/proto/api/review_service_pb";
import { useToday } from "./useToday";

export const dailyReviewKey = ["daily-review"] as const;
export const reviewBatchKey = [...dailyReviewKey, "batch"] as const;
export const reviewOptions = { retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false };
type CheckedDay = { review: ReviewDay; validation: number };
const active = () => document.visibilityState === "visible" && navigator.onLine;

export function useReviewVisibility(queryKey: readonly string[] | undefined, opened?: string) {
  const client = useQueryClient();
  const [visible, setVisible] = useState(() => !queryKey || active());
  // Reset, rather than invalidate, so a previously readable card never
  // remains on screen while the server rechecks permissions.
  useEffect(() => {
    if (!queryKey) return;
    // Browsers often send visibility, online and focus together. Mask at once,
    // then start only the parent query before the next paint.
    let frame = 0;
    let fallback = 0;
    let unsubscribe: (() => void) | undefined;
    const cancel = () => {
      cancelAnimationFrame(frame);
      clearTimeout(fallback);
      unsubscribe?.();
      unsubscribe = undefined;
    };
    const resume = () => {
      cancel();
      if (!active()) return;
      if (!opened || getToday() === opened) void client.resetQueries({ queryKey });
      setVisible(true);
    };
    const refresh = () => {
      cancel();
      setVisible(false);
      if (!active()) return;
      frame = requestAnimationFrame(() => {
        // Let the reconnect reset finish while observers are disabled. A proxy
        // that stalls the event stream must not prevent an authenticated read.
        if (getSSEStatus() !== "connecting") return resume();
        unsubscribe = subscribeSSEStatus(resume);
        fallback = window.setTimeout(resume, 2000);
      });
    };
    document.addEventListener("visibilitychange", refresh);
    window.addEventListener("focus", refresh);
    window.addEventListener("online", refresh);
    window.addEventListener("offline", refresh);
    return () => {
      cancel();
      document.removeEventListener("visibilitychange", refresh);
      window.removeEventListener("focus", refresh);
      window.removeEventListener("online", refresh);
      window.removeEventListener("offline", refresh);
    };
  }, [client, opened, queryKey]);

  return queryKey ? visible : active();
}

export function useDailyReview(account: string) {
  const client = useQueryClient();
  const [opened] = useState(getToday);
  const key = [...reviewBatchKey, account, opened];
  const visible = useReviewVisibility(reviewBatchKey, opened);
  const [picked, pick] = useState<string>();
  const [source, setSource] = useState<{ entry: string; name: string }>();
  // Only a resource name survives a reload. Keep the two writes separate:
  // retrying progress must never create another annotation.
  const progressKey = `review-progress:${account}:${opened}`;
  const [pendingSource, setPendingSource] = useState(() => {
    try {
      return sessionStorage.getItem(progressKey);
    } catch {
      return null;
    }
  });
  const latest = useRef(0n);
  const validation = useRef(0);
  const newDay = useToday() !== opened;

  const day = useQuery({
    ...reviewOptions,
    queryKey: key,
    queryFn: async ({ signal }) => {
      if (getToday() !== opened) throw new ConnectError("Expired review", Code.FailedPrecondition);
      const result = await reviewServiceClient.getOrCreateDailyReview({}, { signal });
      signal.throwIfAborted();
      if (result.day !== opened) throw new ConnectError("Expired review", Code.FailedPrecondition);
      if (result.version < latest.current) throw new Error("Stale review");
      latest.current = result.version;
      // Only a progress refresh keeps a previously authorized batch. Privacy
      // resets clear it, so even an identical list must fetch a fresh body.
      const prior = client.getQueryData<CheckedDay>(key);
      return { review: result, validation: prior?.validation ?? ++validation.current };
    },
    enabled: visible && !newDay,
  });
  const batch = visible && !newDay && day.isSuccess ? day.data.review : undefined;
  const unsynced = batch?.items.find((item) => item.memo === pendingSource && item.state !== ReviewState.READ);
  const entry =
    unsynced ?? batch?.items.find((item) => item.memo === picked) ?? batch?.items.find((item) => item.state === ReviewState.UNSPECIFIED);

  useEffect(() => {
    if (!pendingSource || !batch || unsynced) return;
    setPendingSource(null);
    try {
      sessionStorage.removeItem(progressKey);
    } catch {
      // Session storage may be disabled.
    }
  }, [pendingSource, batch, unsynced, progressKey]);

  function accept(result: ReviewDay) {
    if (result.day !== batch?.day || result.version <= latest.current) return;
    latest.current = result.version;
    client.setQueryData<CheckedDay>(key, (old) =>
      old && old.review.day === result.day && old.review.version < result.version ? { ...old, review: result } : undefined,
    );
  }

  const sourceName = source && source.entry === entry?.memo ? source.name : undefined;
  // Only the batch participates in global resets. Its successful validation
  // starts one fresh read, even when the day and progress version are unchanged.
  const item = useQuery({
    ...reviewOptions,
    queryKey: ["review-item", account, opened, day.data?.validation, entry?.memo, sourceName],
    queryFn: async ({ signal }) => {
      if (!batch || !entry) return null;
      const { review, memo, recentlySelected } = await reviewServiceClient.getReviewItem(
        { day: batch.day, memo: entry.memo, showSource: !!sourceName },
        { signal },
      );
      signal.throwIfAborted();
      if (!review || review.day !== batch.day || review.version < latest.current) throw new Error("Stale review item");
      const included = review.items.some((i) => i.memo === entry.memo);
      if (review.version > batch.version) {
        accept(review);
        if (!included) return null;
      }
      if (memo?.name !== (sourceName ?? entry.memo) || !included) throw new Error("Unavailable review item");
      return { memo, recentlySelected };
    },
    enabled: !!entry && !unsynced,
  });

  const write = useMutation({
    mutationFn: (request: Pick<SetReviewStateRequest, "day" | "memo" | "state">) => reviewServiceClient.setReviewState(request),
    retry: false,
    networkMode: "always",
    onSuccess: (result) => {
      accept(result);
      pick(undefined);
    },
  });

  const error = day.error ?? (unsynced ? null : (item.error ?? write.error));
  const mark = (state: ReviewState, memo = entry?.memo) => {
    if (memo && !write.isPending && getToday() === opened) write.mutate({ day: opened, memo, state });
  };
  return {
    batch,
    entry,
    pick,
    error,
    online: visible,
    expired: newDay || hasConnectCode(error ?? write.error, Code.FailedPrecondition),
    memo: !error && !item.isFetching && entry ? item.data?.memo : undefined,
    recentlySelected: item.data?.recentlySelected,
    readingSource: !!sourceName,
    viewSource: (name?: string) => {
      if (entry && name) pick(entry.memo);
      setSource(entry && name ? { entry: entry.memo, name } : undefined);
    },
    checkedAt: item.dataUpdatedAt,
    mark,
    unsynced,
    annotationSaved: (source: string, day: string) => {
      pick(undefined);
      if (day !== opened || day !== getToday()) return;
      setPendingSource(source);
      try {
        sessionStorage.setItem(progressKey, source);
      } catch {
        // The live dialog still offers an in-memory retry.
      }
      mark(ReviewState.READ, source);
    },
    saving: write.isPending,
    retry: () => {
      write.reset();
      void client.resetQueries({ queryKey: reviewBatchKey });
    },
  };
}

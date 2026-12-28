import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { reviewServiceClient } from "@/connect";
import { getToday } from "@/lib/calendar-utils";
import { hasConnectCode } from "@/lib/error";
import { type ReviewDay, ReviewState, type SetReviewStateRequest } from "@/types/proto/api/review_service_pb";
import { useToday } from "./useToday";

export const dailyReviewKey = ["daily-review"] as const;
const reviewOptions = { retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false };
const active = () => document.visibilityState === "visible" && navigator.onLine;

export function useDailyReview(account: string) {
  const client = useQueryClient();
  const [opened] = useState(getToday);
  const key = [...dailyReviewKey, account, opened];
  const [visible, setVisible] = useState(active);
  const [picked, pick] = useState<string>();
  const latest = useRef(0n);
  const newDay = useToday() !== opened;

  // Reset, rather than invalidate, so a previously readable card never
  // remains on screen while the server rechecks permissions.
  useEffect(() => {
    const refresh = () => {
      const ready = active();
      setVisible(ready);
      if (ready && getToday() === opened) void client.resetQueries({ queryKey: dailyReviewKey });
    };
    document.addEventListener("visibilitychange", refresh);
    window.addEventListener("focus", refresh);
    window.addEventListener("online", refresh);
    window.addEventListener("offline", refresh);
    return () => {
      document.removeEventListener("visibilitychange", refresh);
      window.removeEventListener("focus", refresh);
      window.removeEventListener("online", refresh);
      window.removeEventListener("offline", refresh);
    };
  }, [client, opened]);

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
      return result;
    },
    enabled: visible && !newDay,
  });
  const batch = visible && !newDay && day.isSuccess && !day.isFetching ? day.data : undefined;
  const entry = batch?.items.find((item) => item.memo === picked) ?? batch?.items.find((item) => item.state === ReviewState.UNSPECIFIED);

  function accept(result: ReviewDay) {
    if (result.day !== batch?.day || result.version <= latest.current) return;
    latest.current = result.version;
    client.setQueryData<ReviewDay>(key, (old) => (old && old.day === result.day && old.version < result.version ? result : undefined));
  }

  const item = useQuery({
    ...reviewOptions,
    queryKey: [...key, batch?.day, batch?.version.toString(), entry?.memo],
    queryFn: async ({ signal }) => {
      if (!batch || !entry) return null;
      const { review, memo } = await reviewServiceClient.getReviewItem({ day: batch.day, memo: entry.memo }, { signal });
      signal.throwIfAborted();
      if (!review || review.day !== batch.day || review.version < latest.current) throw new Error("Stale review item");
      if (review.version > batch.version) {
        accept(review);
        return null;
      }
      if (memo?.name !== entry.memo || !review.items.some((i) => i.memo === entry.memo)) throw new Error("Unavailable review item");
      return memo;
    },
    enabled: !!entry,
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

  const error = day.error ?? item.error ?? write.error;
  return {
    batch,
    entry,
    pick,
    error,
    online: visible,
    expired: newDay || hasConnectCode(error, Code.FailedPrecondition),
    memo: !error && !item.isFetching && entry ? item.data : undefined,
    mark: (state: ReviewState) => {
      if (batch && entry && !write.isPending) write.mutate({ day: batch.day, memo: entry.memo, state });
    },
    saving: write.isPending,
    retry: () => {
      write.reset();
      void client.resetQueries({ queryKey: dailyReviewKey });
    },
  };
}

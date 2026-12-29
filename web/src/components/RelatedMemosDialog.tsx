import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@tanstack/react-query";
import { Button, Dialog, Spinner, Switch } from "@usememos/ui";
import { ArrowUpRightIcon, NetworkIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";
import { createMemoNavigationState } from "@/components/MemoView/navigation";
import { memoServiceClient } from "@/connect";
import { dailyReviewKey, reviewOptions, useReviewVisibility } from "@/hooks/useDailyReview";
import { useDevicePreferences } from "@/hooks/useDevicePreferences";
import { inAppTimeZone } from "@/lib/time-zone";
import { type Memo, RelatedMemo_Reason as Reason } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

// Share the live memo and privacy resets, without creating a daily review.
const relatedKey = [...dailyReviewKey, "related"] as const;
const reasons = {
  [Reason.REFERENCE]: "related-memos.reference",
  [Reason.ANNOTATION]: "related-memos.annotation",
  [Reason.SHARED_TAG]: "related-memos.shared",
} as const;

interface Props {
  memo?: Pick<Memo, "name" | "creator">;
  checkedAt?: number;
  fromReview?: boolean;
  listPage?: string;
}

function RelatedResults({ memo, fromReview, listPage, checkedAt }: Props) {
  const t = useTranslate();
  const [hideSharedTags, setHideSharedTags] = useState(false);
  const visible = useReviewVisibility(fromReview ? undefined : relatedKey);
  const query = useQuery({
    ...reviewOptions,
    queryKey: [...(fromReview ? ["review-related", checkedAt] : relatedKey), memo?.creator, memo?.name, hideSharedTags],
    queryFn: ({ signal }) => memoServiceClient.listRelatedMemos({ parent: memo?.name, hideSharedTags }, { signal }),
    enabled: visible && !!memo,
  });

  return (
    <>
      <label className="flex items-center justify-between gap-3 mu-body">
        {t("related-memos.hide")}
        <Switch aria-label={t("related-memos.hide")} checked={hideSharedTags} onCheckedChange={setHideSharedTags} />
      </label>
      {!visible ? (
        <p role="status">{t("daily-review.offline")}</p>
      ) : !memo || query.isPending || query.isFetching ? (
        <Spinner />
      ) : query.isError ? (
        <div role="alert" className="flex items-center justify-between gap-3 mu-body">
          {t("related-memos.unavailable")}
          <Button onClick={() => query.refetch()}>{t("common.retry")}</Button>
        </div>
      ) : !query.data.memos.length ? (
        <p role="status" className="mu-body text-mu-text-secondary">
          {t(hideSharedTags ? "related-memos.filtered" : "related-memos.empty")}
        </p>
      ) : (
        <ul className="min-h-0 max-h-[54dvh] divide-y divide-mu-line overflow-y-auto overscroll-contain">
          {query.data.memos.map(({ name, snippet, createTime, sharedTags, reason }) => {
            const created = createTime && timestampDate(createTime);
            const extraTags = sharedTags.map((tag) => `#${tag}`).filter((tag) => !snippet.includes(tag));
            return (
              <li key={name}>
                <Link
                  to={`/${name}`}
                  state={createMemoNavigationState(`/${memo.name}`, listPage)}
                  target={fromReview ? "_blank" : undefined}
                  rel={fromReview ? "noopener noreferrer" : undefined}
                  className="block space-y-1 rounded-mu-lg px-2 py-3 hover:bg-mu-well focus-visible:outline-offset-[-2px]"
                >
                  <div className="flex flex-wrap items-center gap-2 mu-caption text-mu-text-secondary">
                    {reason !== Reason.REASON_UNSPECIFIED && <span className="mu-label text-mu-text">{t(reasons[reason])}</span>}
                    {created && (
                      <time className="ms-auto tabular-nums" dateTime={created.toISOString()}>
                        {inAppTimeZone(created).format("YYYY-MM-DD HH:mm")}
                      </time>
                    )}
                    {fromReview && <ArrowUpRightIcon aria-label={t("related-memos.new-tab")} className="mu-icon" />}
                  </div>
                  <p className="mu-body wrap-anywhere">{snippet || t("common.no-content")}</p>
                  {extraTags.length > 0 && <p className="mu-caption text-mu-text-secondary wrap-anywhere">{extraTags.join(" ")}</p>}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </>
  );
}

export default function RelatedMemosDialog(props: Props) {
  const t = useTranslate();
  const [origin, setOrigin] = useState<string>();
  const open = !!origin && (!props.memo || origin === props.memo.name);
  if (origin && !open) setOrigin(undefined);
  if (!useDevicePreferences().relatedMemos) return null;
  return (
    <Dialog.Root open={open} onOpenChange={(next) => setOrigin(next ? props.memo?.name : undefined)}>
      {props.memo && (
        <Dialog.Trigger
          render={
            <Button variant="ghost" size="sm" icon={<NetworkIcon />}>
              {t("related-memos.title")}
            </Button>
          }
        />
      )}
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "34rem" } as React.CSSProperties}>
        <Dialog.Title>{t("related-memos.title")}</Dialog.Title>
        {open && <RelatedResults {...props} />}
        <Dialog.Footer>
          <Dialog.Close render={<Button>{t("related-memos.back")}</Button>} />
        </Dialog.Footer>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

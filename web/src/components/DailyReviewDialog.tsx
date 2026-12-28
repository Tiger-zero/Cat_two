import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button, Dialog, Spinner } from "@usememos/ui";
import { ArrowRightIcon, BookOpenIcon, CheckIcon, RotateCcwIcon } from "lucide-react";
import { useState } from "react";
import {
  SIDEBAR_ROW_CLASSES,
  SidebarRowIconSlot,
  sidebarRowStateAttributes,
  sidebarRowStateClasses,
} from "@/components/AppSidebar/SidebarRow";
import { AttachmentRows } from "@/components/MemoMetadata/Attachment";
import { useDailyReview } from "@/hooks/useDailyReview";
import { inAppTimeZone } from "@/lib/time-zone";
import { cn } from "@/lib/utils";
import { ReviewState } from "@/types/proto/api/review_service_pb";
import { useTranslate } from "@/utils/i18n";

function ReviewContent({ account }: { account: string }) {
  const t = useTranslate();
  const { batch, entry, pick, memo, mark, saving, expired, error, online, retry } = useDailyReview(account);
  if (expired || !online) return <p role="status">{t(expired ? "daily-review.expired" : "daily-review.offline")}</p>;
  if (error)
    return (
      <div role="alert" className="flex items-center justify-between gap-3">
        {t("daily-review.error")}
        <Button variant="neutral" onClick={retry}>
          {t("common.retry")}
        </Button>
      </div>
    );
  if (!batch || (entry && !memo))
    return (
      <div role="status" className="flex min-h-32 items-center justify-center gap-2 mu-body text-mu-text-secondary">
        <Spinner />
        {t("daily-review.loading")}
      </div>
    );
  if (!batch.totalCount)
    return (
      <p role="status" className="mu-body text-mu-text-secondary">
        {t("daily-review.empty")}
      </p>
    );
  const created = memo?.createTime && timestampDate(memo.createTime);
  const next = entry && batch.items[batch.items.indexOf(entry) + 1];
  const pending = entry?.state === ReviewState.UNSPECIFIED;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 mu-caption tabular-nums text-mu-text-secondary">
        {created && <time dateTime={created.toISOString()}>{inAppTimeZone(created).format("YYYY-MM-DD HH:mm")}</time>}
        {entry && !pending && <span>{t(entry.state === ReviewState.READ ? "daily-review.read" : "daily-review.skipped")}</span>}
        <span role="status" className={cn(entry && "ms-auto")}>
          {t("daily-review.progress", { processed: batch.processedCount, total: batch.totalCount })}
        </span>
      </div>
      {memo && entry ? (
        <>
          <article
            key={entry.memo}
            className="min-h-32 min-w-0 max-h-[54dvh] space-y-3 overflow-y-auto overscroll-contain border-y border-mu-line py-4"
          >
            {/* No Markdown embeds, relation previews or automatic requests to third parties. */}
            <div className="memo-text select-text whitespace-pre-wrap wrap-anywhere text-mu-text">{memo.content}</div>
            <AttachmentRows audio={[]} docs={memo.attachments.filter((attachment) => !attachment.externalLink)} />
          </article>
          <Dialog.Footer>
            {pending ? (
              <Button variant="ghost" disabled={saving} onClick={() => mark(ReviewState.SKIPPED)}>
                {t("daily-review.skip")}
              </Button>
            ) : (
              <Button variant="neutral" disabled={saving} onClick={() => pick(next?.memo)} icon={<ArrowRightIcon />}>
                {t("daily-review.next")}
              </Button>
            )}
            {entry.state !== ReviewState.READ && (
              <Button variant="primary" disabled={saving} onClick={() => mark(ReviewState.READ)} icon={<CheckIcon />}>
                {t("daily-review.mark-read")}
              </Button>
            )}
          </Dialog.Footer>
        </>
      ) : (
        <>
          <p className="mu-label">{t("daily-review.complete")}</p>
          <Dialog.Footer>
            <Button variant="neutral" icon={<RotateCcwIcon />} onClick={() => pick(batch.items[0]?.memo)}>
              {t("daily-review.again")}
            </Button>
            <Dialog.Close render={<Button>{t("common.close")}</Button>} />
          </Dialog.Footer>
        </>
      )}
    </>
  );
}

export default function DailyReviewDialog({ account }: { account: string }) {
  const t = useTranslate();
  const [open, setOpen] = useState(false);
  const state = open ? "checked" : "idle";
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger className={cn(SIDEBAR_ROW_CLASSES, sidebarRowStateClasses(state))} {...sidebarRowStateAttributes(state)}>
        <SidebarRowIconSlot icon={BookOpenIcon} />
        <span data-sidebar-label>{t("daily-review.title")}</span>
      </Dialog.Trigger>
      <Dialog.Popup closeLabel={t("common.close")} style={{ "--mu-dialog-width": "38rem" } as React.CSSProperties}>
        <Dialog.Title>{t("daily-review.title")}</Dialog.Title>
        {open && <ReviewContent account={account} />}
      </Dialog.Popup>
    </Dialog.Root>
  );
}

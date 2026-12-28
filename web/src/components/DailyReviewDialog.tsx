import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button, Dialog, Spinner } from "@usememos/ui";
import { ArrowRightIcon, BookOpenIcon, CheckIcon, PencilLineIcon, RotateCcwIcon } from "lucide-react";
import { type RefObject, useContext, useLayoutEffect, useRef, useState } from "react";
import {
  SIDEBAR_ROW_CLASSES,
  SidebarRowIconSlot,
  sidebarRowStateAttributes,
  sidebarRowStateClasses,
} from "@/components/AppSidebar/SidebarRow";
import AnnotationEditorDialog from "@/components/MemoActionMenu/AnnotationEditorDialog";
import { AttachmentRows } from "@/components/MemoMetadata/Attachment";
import RelatedMemosDialog from "@/components/RelatedMemosDialog";
import ReviewRuleDialog from "@/components/ReviewRuleDialog";
import { ReviewVisibilityContext } from "@/contexts/AppSidebarContext";
import { useDailyReview } from "@/hooks/useDailyReview";
import { inAppTimeZone } from "@/lib/time-zone";
import { cn } from "@/lib/utils";
import { ReviewState } from "@/types/proto/api/review_service_pb";
import { useTranslate } from "@/utils/i18n";

function ReviewContent({ account }: { account: string }) {
  // A saved annotation can appear in the underlying feed via SSE while the dialog is still open.
  const setReviewOpen = useContext(ReviewVisibilityContext)?.setOpen;
  useLayoutEffect(() => {
    setReviewOpen?.(true);
    return () => setReviewOpen?.(false);
  }, [setReviewOpen]);
  const review = useDailyReview(account);
  const { batch, memo, pick, annotationSaved, expired, retry } = review;
  const [target, setTarget] = useState<{ source: string; day: string }>();
  const [annotations, setAnnotations] = useState<string[]>([]);
  const trigger = useRef<HTMLButtonElement>(null);
  return (
    <>
      <ReviewCard
        review={review}
        count={annotations.length}
        trigger={trigger}
        annotate={() => {
          if (!memo || !batch) return;
          pick(memo.name);
          setTarget({ source: memo.name, day: batch.day });
        }}
      />
      {/* Revalidation may temporarily remove the card. Keep its editor and staged files mounted. */}
      {target && (
        <AnnotationEditorDialog
          memo={memo?.name === target.source ? memo : { name: target.source }}
          triggerRef={trigger}
          onClose={() => setTarget(undefined)}
          review={{
            account,
            day: target.day,
            expired,
            onConflict: retry,
            onConfirmed: (name, day) => {
              setTarget(undefined);
              setAnnotations((names) => (names.includes(name) ? names : [...names, name]));
              annotationSaved(target.source, day);
            },
          }}
        />
      )}
    </>
  );
}

function ReviewCard({
  review,
  count,
  trigger,
  annotate,
}: {
  review: ReturnType<typeof useDailyReview>;
  count: number;
  trigger: RefObject<HTMLButtonElement | null>;
  annotate: () => void;
}) {
  const t = useTranslate();
  const { batch, entry, pick, memo, mark, saving, expired, error, online, retry, unsynced } = review;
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
  if (unsynced)
    return (
      <div role="status" className="flex items-center justify-between gap-3">
        {t("review-annotation.sync")}
        <Button variant="primary" loading={saving} onClick={() => mark(ReviewState.READ, unsynced.memo)}>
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
  const read = batch.items.filter((item) => item.state === ReviewState.READ).length;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2 mu-caption tabular-nums text-mu-text-secondary">
        {created && <time dateTime={created.toISOString()}>{inAppTimeZone(created).format("YYYY-MM-DD HH:mm")}</time>}
        {memo && entry && <RelatedMemosDialog key={entry.memo} memo={memo} fromReview />}
        {entry && !pending && <span>{t(entry.state === ReviewState.READ ? "daily-review.read" : "daily-review.skipped")}</span>}
        {!entry && <span>{t("review-annotation.totals", { read, skipped: batch.processedCount - read })}</span>}
        {count > 0 && <span role="status">{t("review-annotation.count", { total: count })}</span>}
        <span role="status" className="ms-auto">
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
            <Button ref={trigger} variant="neutral" className="me-auto" icon={<PencilLineIcon />} disabled={saving} onClick={annotate}>
              {t("review-annotation.write")}
            </Button>
            {pending ? (
              <Button variant="ghost" disabled={saving} onClick={() => mark(ReviewState.SKIPPED)}>
                {t("daily-review.skip")}
              </Button>
            ) : (
              <Button
                variant={entry.state === ReviewState.READ ? "primary" : "neutral"}
                disabled={saving}
                onClick={() => pick(next?.memo)}
                icon={<ArrowRightIcon />}
              >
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
        <div className="flex items-center gap-3 pe-8">
          <Dialog.Title>{t("daily-review.title")}</Dialog.Title>
          <ReviewRuleDialog />
        </div>
        {open && <ReviewContent account={account} />}
      </Dialog.Popup>
    </Dialog.Root>
  );
}

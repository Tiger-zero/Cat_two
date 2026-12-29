import { timestampDate } from "@bufbuild/protobuf/wkt";
import { lineTable, sourceRange } from "@usememos/editor";
import { Button, Dialog, Spinner } from "@usememos/ui";
import { ArrowRightIcon, BookOpenIcon, CheckIcon, PencilLineIcon, RotateCcwIcon } from "lucide-react";
import { type RefObject, useContext, useLayoutEffect, useMemo, useRef, useState } from "react";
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
import { parseMemoAst, visitWithSource } from "@/lib/memo-ast";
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
      <ReviewHeader review={review} count={annotations.length} />
      <ReviewCard
        review={review}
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

// Keep the results dialog mounted, but without a memo or candidates, until
// the parent has verified the same entry and its current permissions.
function ReviewHeader({ review, count }: { review: ReturnType<typeof useDailyReview>; count: number }) {
  const t = useTranslate();
  const { entry, batch, memo, readingSource } = review;
  if (review.expired || review.error || review.unsynced || (batch && !batch.totalCount)) return null;
  const created = memo?.createTime && timestampDate(memo.createTime);
  const pending = entry?.state === ReviewState.UNSPECIFIED;
  const read = batch?.items.filter((item) => item.state === ReviewState.READ).length ?? 0;
  return (
    <div className="flex flex-wrap items-center gap-2 mu-caption tabular-nums text-mu-text-secondary">
      {created && <time dateTime={created.toISOString()}>{inAppTimeZone(created).format("YYYY-MM-DD HH:mm")}</time>}
      {!readingSource && (!batch || entry) && <RelatedMemosDialog memo={memo ?? undefined} fromReview checkedAt={review.checkedAt} />}
      {memo?.annotationOf && !readingSource && (
        <Button size="sm" variant="ghost" onClick={() => review.viewSource(memo.annotationOf)}>
          {t("daily-review.source")}
        </Button>
      )}
      {readingSource && (
        <Button size="sm" variant="neutral" onClick={() => review.viewSource()}>
          {t("daily-review.back")}
        </Button>
      )}
      {entry && !pending && <span>{t(entry.state === ReviewState.READ ? "daily-review.read" : "daily-review.skipped")}</span>}
      {batch && !entry && <span>{t("review-annotation.totals", { read, skipped: batch.processedCount - read })}</span>}
      {batch && count > 0 && <span role="status">{t("review-annotation.count", { total: count })}</span>}
      {batch && (
        <span role="status" className="ms-auto">
          {t("daily-review.progress", { processed: batch.processedCount, total: batch.totalCount })}
        </span>
      )}
    </div>
  );
}

function ReviewText({ content }: { content: string }) {
  const t = useTranslate();
  const text = useMemo(() => {
    if (!content.includes("![") && !/<img\b/i.test(content)) return content;
    const lines = lineTable(content);
    let result = "",
      offset = 0;
    const hide = ({ from, to }: { from: number; to: number }) => {
      if (from < offset) return;
      result += content.slice(offset, from) + t("daily-review.image");
      offset = to;
    };
    visitWithSource(parseMemoAst(content), (node, source) => {
      if (node.type === "htmlBlock" && node.source) {
        for (const match of node.value.matchAll(/<img\b[^<>]*>/gi)) {
          hide(sourceRange(lines, node.source, { from: match.index, to: match.index + match[0].length }));
        }
      } else if (source && (node.type === "image" || (node.type === "html" && /^<img\b/i.test(node.value))) && node.pos) {
        hide(sourceRange(lines, source, node.pos));
      }
    });
    return result + content.slice(offset);
  }, [content, t]);
  return <div className="memo-text select-text whitespace-pre-wrap wrap-anywhere text-mu-text">{text}</div>;
}

function ReviewCard({
  review,
  trigger,
  annotate,
}: {
  review: ReturnType<typeof useDailyReview>;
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
        {review.readingSource && <Button onClick={() => review.viewSource()}>{t("daily-review.back")}</Button>}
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
  const next = entry && batch.items[batch.items.indexOf(entry) + 1];
  const pending = entry?.state === ReviewState.UNSPECIFIED;
  return memo && entry ? (
    <>
      <article
        key={entry.memo}
        className="min-h-32 min-w-0 max-h-[54dvh] space-y-3 overflow-y-auto overscroll-contain border-y border-mu-line py-4"
      >
        {/* No Markdown embeds, relation previews or automatic requests to third parties. */}
        {!review.readingSource && (
          <p className="mu-caption text-mu-text-secondary">
            {t(review.recentlySelected ? "daily-review.repeat" : "daily-review.priority")}
          </p>
        )}
        <ReviewText content={memo.content} />
        <AttachmentRows audio={[]} docs={memo.attachments.filter((attachment) => !attachment.externalLink)} />
      </article>
      {!review.readingSource && (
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
      )}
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

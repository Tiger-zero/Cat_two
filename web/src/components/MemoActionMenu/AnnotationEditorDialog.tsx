import { Button, Dialog } from "@usememos/ui";
import { type RefObject, useEffect, useRef, useState } from "react";
import { MemoEditor } from "@/components/MemoEditor";
import { draftKeyFor } from "@/components/MemoEditor/edit/draftKey";
import { cacheService } from "@/components/MemoEditor/edit/services/cacheService";
import { findFirstStagedDraftKey } from "@/components/MemoEditor/edit/services/stagedDraftFiles";
import {
  type ReviewAnnotation,
  ReviewAnnotationContext,
  type ReviewSubmissionConflict,
} from "@/components/MemoEditor/ReviewAnnotationContext";
import { toast } from "@/lib/toast";
import type { Memo } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

interface Props {
  memo: Pick<Memo, "name"> & Partial<Pick<Memo, "content" | "tags" | "revision" | "snippet" | "creator">>;
  hideSourcePreview?: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
  review?: { account: string } & ((Pick<ReviewAnnotation, "day" | "onConfirmed" | "onConflict"> & { expired: boolean }) | { day?: never });
}

const reviewDraftKey = (account: string, source: string) =>
  cacheService.key(account, draftKeyFor({ kind: "annotation", source, review: true }));

// The owner can still open a previous review draft when its source isn't in today's batch.
// Leave the ordinary editor mounted, including its unsaved text and staged files.
function RecoverReviewDraft({ account, source }: { account: string; source: string }) {
  const t = useTranslate();
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [hasFiles, setHasFiles] = useState(false);
  const key = reviewDraftKey(account, source);
  const stored = cacheService.readRaw(key) || cacheService.recoveredFiles(key);
  useEffect(() => {
    if (open || stored || typeof indexedDB === "undefined") return;
    let active = true;
    void findFirstStagedDraftKey([key])
      .then((found) => {
        if (active) setHasFiles(!!found);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, [key, open, stored]);

  if (!open && !stored && !hasFiles) return null;
  return (
    <>
      <Button ref={trigger} className="self-start" variant="neutral" onClick={() => setOpen(true)}>
        {t("review-annotation.recover")}
      </Button>
      {open && <AnnotationEditorDialog memo={{ name: source }} review={{ account }} triggerRef={trigger} onClose={() => setOpen(false)} />}
    </>
  );
}

export default function AnnotationEditorDialog({ memo, hideSourcePreview, triggerRef, onClose, review }: Props) {
  const t = useTranslate();
  const cancelEditor = useRef<(() => void) | null>(null);
  const [restored] = useState(() => {
    if (!review) return;
    const key = reviewDraftKey(review.account, memo.name);
    const raw = cacheService.readForEditor(key);
    if (raw) return cacheService.loadDraft(key, raw).createAttempt?.review ? "pending" : "draft";
  });
  const [pending, setPending] = useState<boolean | ReviewSubmissionConflict>(restored === "pending");
  const [approved, approve] = useState(restored ? undefined : memo.revision);
  const checked = memo.revision && memo.revision === approved;
  const submission = review && {
    // Recovery has no active day or approved revision. It can only verify a stored request.
    day: review.day ?? "",
    expectedRevision: review.day && checked ? memo.revision : undefined,
    pending: !!pending,
    onPending: (conflict?: ReviewSubmissionConflict) => setPending(conflict ?? true),
    onConfirmed:
      review.day !== undefined
        ? review.onConfirmed
        : () => {
            toast.add({ title: t("review-annotation.confirmed"), type: "success" });
            onClose();
          },
    onConflict: () => {
      setPending(false);
      approve(undefined);
      if (review.day !== undefined) review.onConflict();
      else toast.add({ title: t("review-annotation.rejected"), type: "warning" });
    },
  };
  return (
    <Dialog.Root
      open
      onOpenChange={(open) => {
        if (!open) (cancelEditor.current ?? onClose)();
      }}
    >
      <Dialog.Popup
        sheet={false}
        closeLabel={t("common.close")}
        finalFocus={triggerRef}
        className="w-2xl max-w-[calc(100vw-2rem)] light:bg-mu-canvas"
        onKeyDownCapture={(event) => {
          if ((event.nativeEvent.isComposing || event.keyCode === 229) && event.key === "Enter") event.stopPropagation();
        }}
      >
        <Dialog.Title className="px-6 text-center">
          {t(review && !review.day ? "review-annotation.recover" : "memo.annotation.annotate")}
        </Dialog.Title>
        {review ? (
          <>
            {!review.day ? (
              <Dialog.Description>{t("review-annotation.copy")}</Dialog.Description>
            ) : memo.revision ? (
              <div className="space-y-2">
                <Dialog.Description className="max-h-28 overflow-auto whitespace-pre-wrap wrap-anywhere">
                  {t("memo.annotation.original")} · {memo.content || memo.name}
                </Dialog.Description>
                <p className="mu-caption text-mu-text-secondary wrap-anywhere">
                  {t("review-annotation.tags", { tags: memo.tags?.map((tag) => "#" + tag).join(" ") || t("review-annotation.no-tags") })}
                </p>
              </div>
            ) : (
              <Dialog.Description role="status">
                {t(review.expired ? "daily-review.expired" : "review-annotation.unavailable")}
              </Dialog.Description>
            )}
            {typeof pending === "object" ? (
              <div role="alert" className="space-y-2 mu-body">
                <p>{t("review-annotation.resolve")}</p>
                <div className="flex flex-wrap gap-2">
                  <Button
                    variant="neutral"
                    onClick={() => window.open(`/memos/${encodeURIComponent(pending.id)}`, "_blank", "noopener,noreferrer")}
                  >
                    {t("editor.draft.open-saved-memo")}
                  </Button>
                  <Button
                    variant="neutral"
                    onClick={() => {
                      if (pending.release()) onClose();
                    }}
                  >
                    {t("review-annotation.release")}
                  </Button>
                </div>
              </div>
            ) : pending ? (
              <p role="status" className="mu-body">
                {t("review-annotation.unconfirmed")}
              </p>
            ) : memo.revision && !checked ? (
              <div role="alert" className="flex items-center justify-between gap-3 mu-body">
                {t("review-annotation.check-source")}
                <Button variant="neutral" onClick={() => approve(memo.revision)}>
                  {t("review-annotation.approve")}
                </Button>
              </div>
            ) : null}
          </>
        ) : (
          <>
            <Dialog.Description className="truncate">
              {t("memo.annotation.from")} · {hideSourcePreview ? memo.name : memo.snippet || memo.name}
            </Dialog.Description>
            {memo.creator && !hideSourcePreview && <RecoverReviewDraft account={memo.creator} source={memo.name} />}
          </>
        )}
        <ReviewAnnotationContext value={submission}>
          <MemoEditor
            draft={{ annotationOf: memo.name }}
            frameless
            autoFocus
            className="rounded-mu-lg border border-mu-line bg-mu-surface p-3 light:bg-mu-canvas focus-within:border-mu-accent sm:p-4 [&_.memo-editor-root]:min-h-32"
            placeholder={t("memo.annotation.placeholder")}
            onCancel={onClose}
            onConfirm={review ? undefined : onClose}
            cancelRef={cancelEditor}
          />
        </ReviewAnnotationContext>
      </Dialog.Popup>
    </Dialog.Root>
  );
}

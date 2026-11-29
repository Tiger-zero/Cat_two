import { timestampDate } from "@bufbuild/protobuf/wkt";
import { ArrowUpRightIcon, MessageSquareTextIcon } from "lucide-react";
import { type ReactNode, Suspense, useState } from "react";
import { getAnnotationSource } from "@/components/MemoMetadata/Relation/relationHelpers";
import { useAuth } from "@/contexts/AuthContext";
import { isMemoBlurred } from "@/lib/tag";
import { inAppTimeZone } from "@/lib/time-zone";
import { useTranslate } from "@/utils/i18n";
import { lazyWithReload } from "@/utils/lazy";
import { useMemoViewContext } from "../MemoViewContext";

const ReviewDialog = lazyWithReload(() =>
  import("@/components/AnnotationReviewDialog").then((m) => ({ default: m.AnnotationReviewDialog })),
);

export function MemoAnnotationLinks({ children }: { children: ReactNode }) {
  const t = useTranslate();
  const { memo, isEditing, readonly, blurred, showBlurredContent } = useMemoViewContext();
  const { userTagsSetting } = useAuth();
  const [review, setReview] = useState<"source" | "direct" | null>(null);
  if (isEditing || readonly || (blurred && !showBlurredContent)) return children;

  const source = getAnnotationSource(memo);
  const count = memo.annotationCount;
  if (!source && !count) return children;

  const sourceDate = source?.createTime && inAppTimeZone(timestampDate(source.createTime)).format("YYYY-MM-DD");
  const snippet = source && !isMemoBlurred(source, userTagsSetting) ? source.snippet : "";
  const reviewName = review === "direct" ? memo.name : source?.name;

  return (
    <>
      {source && (
        <button
          type="button"
          className="mu-focus mb-1.5 inline-flex items-center gap-1.5 rounded-sm mu-label-sm text-mu-text-secondary"
          onClick={() => setReview("source")}
          aria-label={t("memo.annotation.review")}
          title={t("memo.annotation.review")}
        >
          {t("memo.annotation.from")}
          <span className="inline-flex size-4 items-center justify-center rounded-full bg-blue-600 text-white dark:bg-blue-500">
            <ArrowUpRightIcon aria-hidden size={12} />
          </span>
        </button>
      )}
      {children}
      {source && (sourceDate || snippet) && (
        <div className="mt-1.5 flex min-w-0 items-baseline gap-1.5 mu-caption text-mu-text-secondary">
          {sourceDate && (
            <time className="shrink-0" dateTime={sourceDate}>
              {sourceDate}
            </time>
          )}
          {snippet && <span className="truncate">{snippet}</span>}
        </div>
      )}
      {count > 0 && (
        <button
          type="button"
          className="mu-focus mt-1 inline-flex items-center gap-1 rounded-sm mu-caption text-mu-text-secondary hover:underline"
          onClick={() => setReview("direct")}
        >
          <MessageSquareTextIcon aria-hidden size={14} />
          {t("memo.annotation.count", { count })}
        </button>
      )}
      {review && reviewName && (
        <Suspense fallback={null}>
          <ReviewDialog open originalName={reviewName} direct={review === "direct"} onOpenChange={(open) => !open && setReview(null)} />
        </Suspense>
      )}
    </>
  );
}

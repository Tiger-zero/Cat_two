import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button, Dialog, Select, Spinner } from "@usememos/ui";
import { XIcon } from "lucide-react";
import { useRef, useState } from "react";
import { MemoMarkdown } from "@/components/MemoEditor/MemoMarkdown";
import { AttachmentRows } from "@/components/MemoMetadata/Attachment";
import MemoListError from "@/components/PagedMemoList/MemoListError";
import { useAuth } from "@/contexts/AuthContext";
import { useMemoFilterContext } from "@/contexts/MemoFilterContext";
import { buildMemoFilter } from "@/hooks/useMemoFilters";
import { useInfiniteMemos, useMemo } from "@/hooks/useMemoQueries";
import { isMemoBlurred } from "@/lib/tag";
import { inAppTimeZone } from "@/lib/time-zone";
import type { Memo } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";
import { filterInlineManagedAttachments } from "@/utils/managed-attachment";

interface ReviewProps {
  originalName: string;
  open: boolean;
  direct?: boolean;
  onOpenChange: (open: boolean) => void;
}

function ReviewNote({ memo }: { memo: Memo }) {
  const t = useTranslate();
  const { userTagsSetting } = useAuth();
  const [revealed, setRevealed] = useState(false);
  const created = memo.createTime && timestampDate(memo.createTime);
  const hidden = !revealed && isMemoBlurred(memo, userTagsSetting);

  return (
    <article className="memos-panel min-w-0 space-y-2 p-4 sm:p-5 light:bg-mu-canvas">
      {created && (
        <time dateTime={created.toISOString()} className="mu-caption tabular-nums text-mu-text-secondary">
          {inAppTimeZone(created).format("YYYY-MM-DD HH:mm")}
        </time>
      )}
      {hidden ? (
        <Button variant="neutral" onClick={() => setRevealed(true)}>
          {t("memo.click-to-show-sensitive-content")}
        </Button>
      ) : (
        <>
          {memo.content && (
            <div className="memo-text min-w-0 overflow-x-auto wrap-break-word">
              <MemoMarkdown
                value={memo.content}
                attachments={memo.attachments}
                toolbar={false}
                slashMenu={false}
                className="memo-content-root"
              />
            </div>
          )}
          <AttachmentRows audio={[]} docs={filterInlineManagedAttachments(memo.content, memo.attachments)} />
        </>
      )}
    </article>
  );
}

function ReviewContent({ original, direct }: { original: Memo; direct: boolean }) {
  const t = useTranslate();
  const { filters } = useMemoFilterContext();
  const activeTag = filters.findLast(
    ({ factor, value }) => factor === "tagSearch" && original.tags.some((tag) => tag === value || tag.startsWith(`${value}/`)),
  )?.value;
  const tags = activeTag && !original.tags.includes(activeTag) ? [activeTag, ...original.tags] : original.tags;
  // The empty value selects direct annotations. A memo tag is always nonempty.
  const [picked, setPicked] = useState<string | undefined>(direct ? "" : undefined);
  const scope = picked !== undefined && (picked === "" || tags.includes(picked)) ? picked : (activeTag ?? tags[0] ?? "");
  const query = useInfiniteMemos({
    pageSize: 12,
    orderBy: "create_time desc",
    ...(scope
      ? { filter: buildMemoFilter({ filters: [{ factor: "tagSearch", value: scope }], includePinned: false }) }
      : { annotationOf: original.name }),
  });
  const records = query.data?.pages.flatMap((page) => page.memos.filter((memo) => memo.name !== original.name)) ?? [];
  const options = [{ value: "", label: t("memo.annotation.direct") }, ...tags.map((tag) => ({ value: tag, label: `#${tag}` }))];

  return (
    <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain md:grid md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)] md:overflow-hidden">
      <section
        aria-label={t("memo.annotation.original")}
        className="min-w-0 space-y-4 border-b border-mu-line bg-mu-well/50 p-4 sm:p-6 md:overflow-y-auto md:border-e md:border-b-0"
      >
        <h3 className="mu-label">{t("memo.annotation.original")}</h3>
        <ReviewNote memo={original} />
      </section>
      <section aria-label={t("memo.annotation.scope")} className="min-w-0 space-y-4 bg-mu-well/25 p-4 sm:p-6 md:overflow-y-auto">
        {original.tags.length > 0 ? (
          <Select.Root value={scope} items={options} onValueChange={(value) => setPicked(value ?? "")}>
            <Select.Trigger aria-label={t("memo.annotation.scope")} className="max-w-full">
              <Select.Value className="truncate" />
            </Select.Trigger>
            <Select.Popup>
              {options.map((option) => (
                <Select.Item key={option.value} value={option.value}>
                  {option.label}
                </Select.Item>
              ))}
            </Select.Popup>
          </Select.Root>
        ) : (
          <h3 className="mu-label">{t("memo.annotation.direct")}</h3>
        )}
        {query.isPending && <Spinner />}
        {records.length > 0 && (
          <ol className="space-y-3">
            {records.map((memo) => (
              <li key={memo.name}>
                <ReviewNote memo={memo} />
              </li>
            ))}
          </ol>
        )}
        {query.isSuccess && !records.length && !query.hasNextPage && (
          <p className="mu-body text-mu-text-secondary">{t("memo.annotation.empty")}</p>
        )}
        {query.isError ? (
          <MemoListError error={query.error} onRetry={query.isFetchNextPageError ? () => query.fetchNextPage() : () => query.refetch()} />
        ) : query.hasNextPage ? (
          <Button variant="neutral" disabled={query.isFetching} onClick={() => void query.fetchNextPage()}>
            {t("memo.load-more")}
          </Button>
        ) : null}
      </section>
    </div>
  );
}

export function AnnotationReviewDialog({ originalName, open, direct = false, onOpenChange }: ReviewProps) {
  const t = useTranslate();
  const closeRef = useRef<HTMLButtonElement>(null);
  const original = useMemo(originalName, { enabled: open });

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Popup
        variant="bare"
        initialFocus={closeRef}
        className="flex h-[min(42rem,90dvh)] w-[min(58rem,calc(100vw-2rem))] flex-col overflow-hidden bg-mu-surface"
      >
        <header className="grid shrink-0 grid-cols-[1fr_auto_1fr] items-center gap-2 border-b border-mu-line px-4 py-3 sm:px-6">
          <Dialog.Title className="col-start-2 mu-title text-center">{t("memo.annotation.review")}</Dialog.Title>
          <Dialog.Close
            className="justify-self-end"
            render={<Button ref={closeRef} variant="ghost" size="sm" icon={<XIcon />} aria-label={t("common.close")} />}
          />
        </header>
        {original.data ? (
          <ReviewContent key={originalName} original={original.data} direct={direct} />
        ) : (
          <div className="p-6">
            {original.error ? (
              <MemoListError error={original.error} onRetry={() => original.refetch()} />
            ) : (
              <p role="status" className="mu-body text-mu-text-secondary">
                {t(original.isUnavailable ? "memo.parent-unavailable" : "memo.parent-loading")}
              </p>
            )}
          </div>
        )}
      </Dialog.Popup>
    </Dialog.Root>
  );
}

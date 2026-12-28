import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code } from "@connectrpc/connect";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { Button, Dialog, Spinner } from "@usememos/ui";
import copy from "copy-to-clipboard";
import { CopyIcon, RotateCcwIcon } from "lucide-react";
import { type RefObject, useEffect, useState } from "react";
import ConfirmDialog from "@/components/ConfirmDialog";
import { draftKeyFor } from "@/components/MemoEditor/edit/draftKey";
import { cacheService } from "@/components/MemoEditor/edit/services/cacheService";
import { findFirstStagedDraftKey } from "@/components/MemoEditor/edit/services/stagedDraftFiles";
import { memoServiceClient } from "@/connect";
import { memoKeys, useUpdateMemo } from "@/hooks/useMemoQueries";
import { hasConnectCode } from "@/lib/error";
import { recordMemoEditingActivity } from "@/lib/memo-editing-activity";
import { APP_DATE_TIME_FORMAT, inAppTimeZone } from "@/lib/time-zone";
import { showErrorToast, toast } from "@/lib/toast";
import type { Memo, MemoVersion } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

interface Props {
  memo: Memo;
  triggerRef: RefObject<HTMLButtonElement | null>;
  onEdit: () => void;
  onClose: () => void;
}

function HistoryError({ retry }: { retry: () => void }) {
  const t = useTranslate();
  return (
    <div role="alert" className="flex items-center justify-between gap-2 mu-body">
      {t("memo-history.unavailable")}
      <Button onClick={retry}>{t("common.retry")}</Button>
    </div>
  );
}

// Mark the changed span without a quadratic diff or rendering historical Markdown as live links.
function Comparison({ previous, current }: { previous: string; current: string }) {
  const t = useTranslate();
  const a = Array.from(previous);
  const b = Array.from(current);
  const limit = Math.min(a.length, b.length);
  let start = 0;
  let end = 0;
  while (start < limit && a[start] === b[start]) start++;
  while (end < limit - start && a.at(-1 - end) === b.at(-1 - end)) end++;

  return (
    <div className="grid min-h-0 flex-1 gap-4 sm:grid-rows-2">
      {[a, b].map((text, index) => {
        const title = t(index ? "memo-history.current" : "memo-history.previous");
        const stop = text.length - end;
        return (
          <section key={title} aria-label={title} className="flex min-h-0 flex-col gap-1.5">
            <h3 className="mu-label text-mu-text-secondary">{title}</h3>
            <div className="flex-1 overflow-y-auto whitespace-pre-wrap rounded-mu-lg bg-mu-well/60 p-3 mu-body wrap-anywhere">
              {text.length ? text.slice(0, start).join("") : t("memo-history.no-text")}
              {start < stop && <mark className="bg-mu-primary/15 text-inherit">{text.slice(start, stop).join("")}</mark>}
              {text.slice(stop).join("")}
            </div>
          </section>
        );
      })}
    </div>
  );
}

interface HistoryProps extends Pick<Props, "memo" | "onClose"> {
  checkDraft: () => Promise<boolean>;
}

function VersionPreview({ memo, version, checkDraft, onClose }: HistoryProps & { version: MemoVersion }) {
  const t = useTranslate();
  const [confirming, setConfirming] = useState(false);
  const update = useUpdateMemo(memo.name);
  const restore = async () => {
    if (await checkDraft()) return;
    recordMemoEditingActivity();
    try {
      await update.mutateAsync({
        update: { name: memo.name, content: version.content },
        expectedRevision: memo.revision,
        updateMask: ["content"],
      });
      toast.add({ title: t("memo-history.restored"), type: "success" });
      onClose();
    } catch (error) {
      showErrorToast(t(hasConnectCode(error, Code.Aborted) ? "memo-history.conflict" : "common.error-occurred"));
    }
  };

  return (
    <>
      <Comparison previous={version.content} current={memo.content} />
      {!version.canRestore && <p className="mu-body text-mu-text-secondary">{t("memo-history.detached")}</p>}
      <div className="flex flex-wrap justify-end gap-2">
        <Button
          icon={<CopyIcon />}
          onClick={async () => {
            if (await copy(version.content).catch(() => false)) toast.add({ title: t("message.copied"), type: "success" });
            else showErrorToast(t("setting.mcp-connection.copy-failed"));
          }}
        >
          {t("memo.copy-content")}
        </Button>
        {version.canRestore && (
          <Button
            variant="primary"
            icon={<RotateCcwIcon />}
            disabled={version.content === memo.content || update.isPending}
            onClick={() => setConfirming(true)}
          >
            {t("memo-history.restore")}
          </Button>
        )}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t("memo-history.confirm")}
        description={t("memo-history.scope")}
        confirmLabel={t("memo-history.restore")}
        cancelLabel={t("common.cancel")}
        onConfirm={restore}
      />
    </>
  );
}

function History(props: HistoryProps) {
  const t = useTranslate();
  const { creator, name: parent, revision } = props.memo;
  const key = [...memoKeys.all, "history", creator, parent, revision];
  const [picked, setPicked] = useState<bigint>();
  const list = useInfiniteQuery({
    queryKey: key,
    queryFn: ({ pageParam, signal }) => memoServiceClient.listMemoVersions({ parent, beforeRevision: pageParam }, { signal }),
    initialPageParam: 0n,
    getNextPageParam: (page) => page.nextBeforeRevision || undefined,
    gcTime: 0,
  });
  const versions = list.data?.pages.flatMap((page) => page.versions) ?? [];
  const selected = versions.find((version) => version.revision === picked) ?? versions[0];
  const detail = useQuery({
    queryKey: [...key, selected?.revision.toString()],
    queryFn: ({ signal }) => memoServiceClient.getMemoVersion({ parent, revision: selected.revision }, { signal }),
    enabled: !!selected,
    gcTime: 0,
  });

  if (list.isError) return <HistoryError retry={list.isFetchNextPageError ? () => list.fetchNextPage() : list.refetch} />;
  if (list.isPending) return <Spinner />;
  if (!selected) return <p className="mu-body text-mu-text-secondary">{t("memo-history.empty")}</p>;
  return (
    <div className="grid min-h-0 gap-4 sm:h-[min(24rem,60dvh)] sm:grid-cols-[13rem_1fr]">
      <div className="flex max-h-32 flex-col gap-1 overflow-y-auto sm:max-h-none sm:border-e sm:border-mu-line sm:pe-3">
        {versions.map(({ revision: id, snapshotTime }) => (
          <Button
            key={id}
            variant={id === selected.revision ? "primary" : "ghost"}
            aria-pressed={id === selected.revision}
            onClick={() => setPicked(id)}
          >
            <time className="tabular-nums">{snapshotTime && inAppTimeZone(timestampDate(snapshotTime)).format(APP_DATE_TIME_FORMAT)}</time>
            <span className="ms-2 mu-caption">#{id.toString()}</span>
          </Button>
        ))}
        {list.hasNextPage && (
          <Button disabled={list.isFetching} onClick={() => list.fetchNextPage()}>
            {t("memo.load-more")}
          </Button>
        )}
      </div>
      <div className="flex min-h-0 min-w-0 flex-col gap-3">
        {detail.isError ? (
          <HistoryError retry={detail.refetch} />
        ) : detail.data ? (
          <VersionPreview key={selected.revision} version={detail.data} {...props} />
        ) : (
          <Spinner />
        )}
      </div>
    </div>
  );
}

export default function MemoHistoryDialog({ memo, triggerRef, onClose, onEdit }: Props) {
  const t = useTranslate();
  const key = cacheService.key(memo.creator, draftKeyFor({ kind: "edit", name: memo.name }));
  const draft = useQuery({
    queryKey: ["edit-draft", key],
    queryFn: async () => {
      if (localStorage.getItem(key) !== null || cacheService.recoveredFiles(key)) return true;
      return typeof indexedDB !== "undefined" && !!(await findFirstStagedDraftKey([key]));
    },
    networkMode: "always",
    staleTime: 0,
    gcTime: 0,
  });
  const { refetch } = draft;
  useEffect(() => {
    const changed = (event: StorageEvent) => {
      if (event.key === key || event.key === null) void refetch();
    };
    window.addEventListener("storage", changed);
    return () => window.removeEventListener("storage", changed);
  }, [key, refetch]);

  return (
    <Dialog.Root open onOpenChange={(open) => !open && onClose()}>
      <Dialog.Popup sheet={false} closeLabel={t("common.close")} finalFocus={triggerRef} className="w-3xl max-w-[calc(100vw-2rem)]">
        <Dialog.Title>{t("memo-history.title")}</Dialog.Title>
        <Dialog.Description>{t("memo-history.scope")}</Dialog.Description>
        {draft.isError ? (
          <HistoryError retry={refetch} />
        ) : draft.isPending ? (
          <Spinner />
        ) : draft.data ? (
          <>
            <p className="mu-body">{t("memo-history.draft")}</p>
            <Dialog.Footer>
              <Button
                variant="primary"
                onClick={() => {
                  onClose();
                  onEdit();
                }}
              >
                {t("editor.draft.review")}
              </Button>
            </Dialog.Footer>
          </>
        ) : (
          <History
            key={memo.revision}
            memo={memo}
            onClose={onClose}
            checkDraft={async () => {
              const result = await refetch();
              return !result.isSuccess || result.data;
            }}
          />
        )}
      </Dialog.Popup>
    </Dialog.Root>
  );
}

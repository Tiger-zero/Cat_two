import { Dialog } from "@usememos/ui";
import { type RefObject, useRef } from "react";
import { MemoEditor } from "@/components/MemoEditor";
import type { Memo } from "@/types/proto/api/memo_service_pb";
import { useTranslate } from "@/utils/i18n";

interface Props {
  memo: Memo;
  hideSourcePreview?: boolean;
  triggerRef: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
}

export default function AnnotationEditorDialog({ memo, hideSourcePreview, triggerRef, onClose }: Props) {
  const t = useTranslate();
  const cancelEditor = useRef<(() => void) | null>(null);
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
      >
        <Dialog.Title className="px-6 text-center">{t("memo.annotation.annotate")}</Dialog.Title>
        <Dialog.Description className="truncate">
          {t("memo.annotation.from")} · {hideSourcePreview ? memo.name : memo.snippet || memo.name}
        </Dialog.Description>
        <MemoEditor
          draft={{ annotationOf: memo.name }}
          frameless
          autoFocus
          className="rounded-mu-lg border border-mu-line bg-mu-surface p-3 light:bg-mu-canvas focus-within:border-mu-accent sm:p-4 [&_.memo-editor-root]:min-h-32"
          placeholder={t("memo.annotation.placeholder")}
          onCancel={onClose}
          onConfirm={onClose}
          cancelRef={cancelEditor}
        />
      </Dialog.Popup>
    </Dialog.Root>
  );
}

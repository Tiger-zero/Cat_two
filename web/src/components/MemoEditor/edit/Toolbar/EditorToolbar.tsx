import { Button, Tooltip } from "@usememos/ui";
import { CircleAlertIcon, HashIcon } from "lucide-react";
import { type FC, useContext, useId } from "react";
import { useTranslate } from "@/utils/i18n";
import { primaryModifierGlyph } from "@/utils/platform";
import { ReviewAnnotationContext } from "../../ReviewAnnotationContext";
import { validationService } from "../services";
import { useEditorSelector } from "../state";
import type { EditorToolbarProps } from "../types";
import FormattingControls from "./FormattingControls";
import InsertMenu from "./InsertMenu";

export const EditorToolbar: FC<EditorToolbarProps> = ({
  editorRef,
  onSave,
  onCancel,
  memoName,
  parentMemoName,
  onAudioRecorderClick,
  onToggleFocusMode,
  sourceMode,
  onInsertImages,
  onDrawingClick,
}) => {
  const t = useTranslate();
  const review = useContext(ReviewAnnotationContext);
  // Subscribe to narrow/derived slices so typing (which only changes content)
  // doesn't re-render the toolbar or the heavy InsertMenu it hosts. `valid`
  // flips only on empty↔non-empty / loading transitions, not per keystroke.
  const valid = useEditorSelector((s) => validationService.canSave(s, review?.pending).valid);
  const blockedReason = useEditorSelector((s) => validationService.canSave(s, review?.pending).reason);
  const blockedReasonDetail = useEditorSelector((s) => validationService.canSave(s, review?.pending).detail);
  const isSaving = useEditorSelector((s) => s.ui.isLoading.saving);
  const drawingSaveError = useEditorSelector((s) => s.drawingSaveError);
  const isUploading = useEditorSelector((s) => s.ui.isLoading.uploading);
  const isRestoringDraft = useEditorSelector((s) => s.ui.isLoading.loading);
  const blockedMessage =
    review && !review.expectedRevision && !review.pending
      ? t("review-annotation.check-source")
      : valid || isSaving
        ? undefined
        : blockedReason
          ? t(blockedReason, blockedReasonDetail ? { url: blockedReasonDetail } : undefined)
          : t("editor.validation.cannot-save");
  // The verb names what the host does with the memo: update, comment, or save.
  const commitLabel = review?.pending
    ? t("review-annotation.verify")
    : memoName
      ? t("common.update")
      : parentMemoName
        ? t("editor.comment")
        : t("editor.save");
  const loadingLabel = memoName ? t("editor.updating") : parentMemoName ? t("editor.commenting") : t("editor.saving");

  const blockedReasonId = useId();
  const commitButton = (
    <Tooltip.Root disabled={isSaving}>
      <Tooltip.Trigger
        render={
          <Button
            variant="primary"
            icon={drawingSaveError ? <CircleAlertIcon /> : undefined}
            onClick={onSave}
            disabled={Boolean(blockedMessage)}
            focusableWhenDisabled
            loading={isSaving}
            loadingLabel={loadingLabel}
            aria-describedby={blockedMessage ? blockedReasonId : undefined}
            aria-keyshortcuts="Meta+Enter Control+Enter"
          />
        }
      >
        {commitLabel}
      </Tooltip.Trigger>
      {/* The save shortcut shows in the tooltip, so the primary action reads as a plain verb. */}
      <Tooltip.Popup side="top" shortcut={blockedMessage ? undefined : `${primaryModifierGlyph()} Enter`}>
        {blockedMessage ?? (drawingSaveError ? t(drawingSaveError) : commitLabel)}
      </Tooltip.Popup>
      {blockedMessage && (
        <span id={blockedReasonId} className="mu-visually-hidden">
          {blockedMessage}
        </span>
      )}
    </Tooltip.Root>
  );

  return (
    // md controls with mu-compact: 14px labels and 16px icons at 28px, the sidebar's height.
    // The portaled menus use the regular md row.
    <div className="mu-compact flex w-full min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-1 border-t border-mu-line/75 pt-2">
      <div className="flex min-w-0 flex-wrap items-center gap-1">
        <InsertMenu
          isUploading={isUploading}
          isSaving={isSaving || isRestoringDraft}
          memoName={memoName}
          onAudioRecorderClick={onAudioRecorderClick}
          onToggleFocusMode={onToggleFocusMode}
          sourceMode={sourceMode}
          onInsertImages={onInsertImages}
          onDrawingClick={onDrawingClick}
        />
        <Tooltip.Root>
          <Tooltip.Trigger
            render={
              <Button
                type="button"
                variant="ghost"
                icon={<HashIcon />}
                aria-label={t("editor.insert-menu.insert-tag")}
                disabled={isSaving || isRestoringDraft}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => editorRef.current?.startTag()}
              />
            }
          />
          <Tooltip.Popup>{t("editor.insert-menu.insert-tag")}</Tooltip.Popup>
        </Tooltip.Root>
        <FormattingControls editorRef={editorRef} disabled={isSaving || isRestoringDraft} sourceMode={sourceMode.isSourceMode} />
      </div>

      <div className="ms-auto flex shrink-0 items-center gap-1">
        {onCancel && (
          <Button variant="ghost" onClick={onCancel} disabled={isSaving}>
            {t("common.cancel")}
          </Button>
        )}

        {(!review || review.day || review.pending) && commitButton}
      </div>
    </div>
  );
};

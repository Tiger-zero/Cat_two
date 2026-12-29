import { equals } from "@bufbuild/protobuf";
import { useCallback, useEffect, useRef, useState } from "react";
import { AttachmentSchema } from "@/types/proto/api/attachment_service_pb";
import { type Memo, MemoRelationSchema } from "@/types/proto/api/memo_service_pb";
import { matchesMemoDraftRevision, memoDraftRevision } from "../draftRevision";
import { cacheService, type EditorDraft, memoService } from "../services";
import { hasDraftContent, type MemoCreateAttempt } from "../services/cacheService";
import { snapshotDraftFiles } from "../services/stagedDraftFiles";
import { createInitialState, type EditorState, useEditorStore } from "../state";

function draftFromState({ content, metadata, timestamps, attachmentOrder }: EditorState, baseRevision?: string): EditorDraft {
  const draft: EditorDraft = { content, attachments: metadata.attachments };
  if (baseRevision) draft.baseRevision = baseRevision;
  if (metadata.relations.length || baseRevision) draft.relations = metadata.relations;
  if (attachmentOrder.length) draft.attachmentOrder = attachmentOrder;
  if (baseRevision && timestamps.updateTime) draft.updateTime = timestamps.updateTime.valueOf();
  return draft;
}

const sameDraft = (left: EditorDraft, right: EditorDraft): boolean =>
  left.content === right.content &&
  left.baseRevision === right.baseRevision &&
  left.stagedFilesRevision === right.stagedFilesRevision &&
  left.createAttempt === right.createAttempt &&
  left.updateTime === right.updateTime &&
  (left.attachmentOrder?.length ?? 0) === (right.attachmentOrder?.length ?? 0) &&
  (left.attachmentOrder?.every((key, index) => key === right.attachmentOrder?.[index]) ?? true) &&
  left.attachments.length === right.attachments.length &&
  left.attachments.every((attachment, index) => {
    const other = right.attachments[index];
    return other !== undefined && equals(AttachmentSchema, attachment, other);
  }) &&
  (left.relations?.length ?? 0) === (right.relations?.length ?? 0) &&
  (left.relations?.every((relation, index) => {
    const other = right.relations?.[index];
    return other !== undefined && equals(MemoRelationSchema, relation, other);
  }) ??
    true);

function baselineFor(memo: Memo): EditorDraft {
  return draftFromState({ ...createInitialState(), ...memoService.fromMemo(memo) }, memoDraftRevision(memo));
}

/** Persists document state without rerendering the editor shell on every keystroke. */
export const useAutoSave = (
  key: string,
  enabled = true,
  memo?: Memo,
  onStorageError?: () => void,
  initialDraftRaw?: string | null,
  reviewDraftRevision?: string,
) => {
  const store = useEditorStore();
  const initialDraftRef = useRef<EditorDraft | undefined>(undefined);
  initialDraftRef.current ??= cacheService.loadDraft(
    key,
    initialDraftRaw === undefined ? cacheService.readForEditor(key) : initialDraftRaw,
  );
  const baselineRef = useRef<EditorDraft | null | undefined>(undefined);
  const fileRevisionRef = useRef<string | undefined>(undefined);
  if (baselineRef.current === undefined) {
    const baseline = memo ? baselineFor(memo) : null;
    const storedRevision = initialDraftRef.current.baseRevision;
    if (memo && baseline && storedRevision) {
      const matches = matchesMemoDraftRevision(memo, storedRevision);
      if (matches) baseline.baseRevision = storedRevision;
      if (matches) fileRevisionRef.current = initialDraftRef.current.stagedFilesRevision ?? storedRevision;
    }
    if (reviewDraftRevision) fileRevisionRef.current = reviewDraftRevision;
    baselineRef.current = baseline;
  }
  const attemptRef = useRef(memo ? undefined : initialDraftRef.current.createAttempt);
  const getFilesRevision = useCallback(() => fileRevisionRef.current ?? baselineRef.current?.baseRevision, []);
  const readDraft = useCallback(() => {
    const baseRevision = baselineRef.current?.baseRevision;
    const filesRevision = getFilesRevision();
    return {
      ...draftFromState(store.getState(), baseRevision),
      stagedFilesRevision: filesRevision !== baseRevision ? filesRevision : undefined,
      createAttempt: attemptRef.current,
    };
  }, [getFilesRevision, store]);
  const [reviewConflict, setReviewConflict] = useState(false);
  const expected = useRef<string | null>(null);
  const preserveDraft = useCallback(() => {
    const { localFiles, attachmentOrder } = store.getState();
    cacheService.preserveRecovery(key, readDraft(), snapshotDraftFiles(localFiles, attachmentOrder, getFilesRevision()), expected.current);
  }, [getFilesRevision, key, readDraft, store]);
  const onDiscard = useRef<(() => void) | undefined>(undefined);
  const onFlush = useRef<(() => boolean) | undefined>(undefined);
  const onRecordAttempt = useRef<((attempt?: MemoCreateAttempt) => boolean) | undefined>(undefined);

  useEffect(() => {
    if (!enabled) return;
    const base = cacheService.recoveryBase(key);
    expected.current = base !== undefined ? base : initialDraftRaw === undefined ? cacheService.readRaw(key) : initialDraftRaw;
    const storedBase = cacheService.loadDraft(key, expected.current).baseRevision;
    let latest = readDraft();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let hasDraft =
      expected.current !== null &&
      (Boolean(reviewDraftRevision) || baselineRef.current === null || storedBase === baselineRef.current?.baseRevision);
    let changed = false;
    let discarded = false;
    let storageFailed = false;

    const reportWrite = (stored: string | null | undefined) => {
      if (stored === undefined) {
        if (!storageFailed) onStorageError?.();
        storageFailed = true;
        return false;
      }
      expected.current = stored;
      hasDraft = stored !== null;
      changed = false;
      storageFailed = false;
      return true;
    };
    const flushDraft = () => {
      clearTimeout(timer);
      if (!changed || discarded) return true;
      if (cacheService.recoveredFiles(key)) {
        preserveDraft();
        changed = false;
        return true;
      }
      const baseline = baselineRef.current;
      if (!baseline || !sameDraft(latest, baseline)) {
        if (!reportWrite(cacheService.saveNow(key, latest, expected.current))) preserveDraft();
        return true;
      }
      return hasDraft ? reportWrite(cacheService.clear(key, expected.current)) : true;
    };
    const unsubscribe = store.subscribe(() => {
      const state = store.getState();
      if (
        attemptRef.current &&
        !attemptRef.current.review &&
        !state.content.trim() &&
        !state.metadata.attachments.length &&
        !state.localFiles.length
      ) {
        attemptRef.current = undefined;
      }
      const draft = readDraft();
      if (sameDraft(draft, latest)) return;
      latest = draft;
      // An existing memo's editor closes after reset. A new composer stays open,
      // but resetting it after save should not create an empty recovery draft.
      if (discarded && (baselineRef.current || !hasDraftContent(draft))) return;
      discarded = false;
      changed = true;
      clearTimeout(timer);
      timer = setTimeout(flushDraft, 500);
    });

    onDiscard.current = () => {
      discarded = true;
      const submittedReview = attemptRef.current?.review;
      attemptRef.current = undefined;
      clearTimeout(timer);
      if (cacheService.recoveredFiles(key)) {
        cacheService.discardRecovery(key);
        if (!submittedReview) return;
      }
      if (hasDraft && cacheService.clear(key, expected.current) === null) reportWrite(null);
    };
    onFlush.current = flushDraft;
    onRecordAttempt.current = (attempt) => {
      const previous = attemptRef.current;
      attemptRef.current = attempt;
      latest = readDraft();
      discarded = false;
      changed = true;
      clearTimeout(timer);
      const review = attempt?.review || previous?.review;
      if (!review && cacheService.recoveredFiles(key)) {
        preserveDraft();
        changed = false;
        return true;
      }
      const result = cacheService.saveSubmission(key, latest, expected.current);
      if (result.kind === "saved") {
        reportWrite(result.raw);
        if (review && cacheService.recoveredFiles(key)) {
          setReviewConflict(false);
          if (store.getState().localFiles.length) preserveDraft();
          else cacheService.discardRecovery(key);
        }
        return true;
      }
      if (!attempt?.review) reportWrite(undefined);
      // Never allow an uncommitted review ID to become a replayable request.
      if (review && result.kind === "conflict") setReviewConflict(true);
      if (review || result.kind === "conflict") {
        attemptRef.current = previous;
        latest = readDraft();
      }
      preserveDraft();
      return !review && result.kind === "unavailable";
    };
    const handleVisibilityChange = () => {
      if (document.visibilityState === "hidden") flushDraft();
    };
    window.addEventListener("pagehide", flushDraft);
    document.addEventListener("visibilitychange", handleVisibilityChange);

    return () => {
      unsubscribe();
      onDiscard.current = undefined;
      onFlush.current = undefined;
      onRecordAttempt.current = undefined;
      flushDraft();
      window.removeEventListener("pagehide", flushDraft);
      document.removeEventListener("visibilitychange", handleVisibilityChange);
    };
  }, [store, key, enabled, onStorageError, initialDraftRaw, reviewDraftRevision, preserveDraft, readDraft]);

  const discardDraft = useCallback(() => onDiscard.current?.(), []);
  const flushDraft = useCallback(
    (currentMarkdown?: string) => {
      if (currentMarkdown !== undefined && currentMarkdown !== store.getState().content) {
        store.dispatch(store.actions.updateContent(currentMarkdown));
      }
      return onFlush.current?.() ?? false;
    },
    [store],
  );
  const getCreateAttempt = useCallback(() => attemptRef.current, []);
  const recordCreateAttempt = useCallback((attempt?: MemoCreateAttempt) => onRecordAttempt.current?.(attempt) ?? false, []);

  const getBaseRevision = useCallback(() => baselineRef.current?.baseRevision, []);
  const rebaseDraft = useCallback((updated: Memo) => {
    baselineRef.current = baselineFor(updated);
  }, []);

  return {
    discardDraft,
    reviewConflict,
    flushDraft,
    getBaseRevision,
    getFilesRevision,
    getCreateAttempt,
    recordCreateAttempt,
    rebaseDraft,
    preserveDraft,
  };
};

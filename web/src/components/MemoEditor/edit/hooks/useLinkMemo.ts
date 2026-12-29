import { create } from "@bufbuild/protobuf";
import { useEffect, useMemo, useState } from "react";
import { memoServiceClient } from "@/connect";
import { useAuth } from "@/contexts/AuthContext";
import { useDebouncedEffect } from "@/hooks/useDebouncedEffect";
import { DEFAULT_LIST_MEMOS_PAGE_SIZE } from "@/lib/constants";
import { buildMemoCreatorFilter } from "@/lib/resource-names";
import {
  ListMemosRequest_View,
  type Memo,
  type MemoRelation,
  MemoRelation_Type,
  MemoRelationSchema,
} from "@/types/proto/api/memo_service_pb";

interface UseLinkMemoParams {
  isOpen: boolean;
  currentMemoName?: string;
  existingRelations: MemoRelation[];
  onAddRelation: (relation: MemoRelation) => void;
}

export const useLinkMemo = ({ isOpen, currentMemoName, existingRelations, onAddRelation }: UseLinkMemoParams) => {
  const { currentUser, isUserSettingsInitialized, userTagsSetting } = useAuth();
  const owner = isOpen && isUserSettingsInitialized ? currentUser?.name : undefined;
  const [searchText, setSearchText] = useState("");
  useEffect(() => setSearchText(""), [owner]);

  // Drop the old query immediately, including during the debounce or a privacy recheck.
  const search = useMemo(
    () => (owner ? { owner, searchText, tags: userTagsSetting?.tags } : undefined),
    [owner, searchText, userTagsSetting?.tags],
  );
  const [submitted, setSubmitted] = useState<typeof search>();
  useDebouncedEffect(() => setSubmitted(search), 300, [search]);
  const active = submitted === search ? search : undefined;
  const [candidates, setCandidates] = useState<Memo[] | null>();

  useEffect(() => {
    if (!active) return setCandidates(undefined);
    const controller = new AbortController();
    const finish = (memos: Memo[] | null) => {
      if (!controller.signal.aborted) setCandidates(memos);
    };
    void memoServiceClient
      .listMemos(
        {
          view: ListMemosRequest_View.SUMMARY,
          pageSize: DEFAULT_LIST_MEMOS_PAGE_SIZE,
          filter: buildMemoCreatorFilter(active.owner),
          search: active.searchText ? { keywords: [active.searchText] } : undefined,
        },
        { signal: controller.signal },
      )
      .then(
        // Older servers ignore the view and return full memos, without checking blur rules.
        ({ memos }) => finish(memos.some((memo) => memo.creator) ? null : memos),
        () => finish(null),
      );
    return () => controller.abort();
  }, [active]);

  const isFetching = !!owner && (!active || candidates === undefined);
  const filteredMemos = active && candidates ? candidates.filter((memo) => memo.name !== currentMemoName) : [];
  const linkedMemoNames = useMemo(() => new Set(existingRelations.map((r) => r.relatedMemo?.name)), [existingRelations]);

  const isAlreadyLinked = (memoName: string): boolean => linkedMemoNames.has(memoName);

  const addMemoRelation = ({ name, snippet }: Memo) =>
    onAddRelation(create(MemoRelationSchema, { type: MemoRelation_Type.REFERENCE, relatedMemo: { name, snippet } }));

  return {
    searchText,
    setSearchText,
    isFetching,
    hasError: !!active && candidates === null,
    filteredMemos,
    addMemoRelation,
    isAlreadyLinked,
  };
};

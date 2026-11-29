import { isMemoBlurred } from "@/lib/tag";
import { APP_TIME_ZONE, inAppTimeZone } from "@/lib/time-zone";
import type { Memo, MemoRelation, MemoRelation_MemoRef } from "@/types/proto/api/memo_service_pb";
import { MemoRelation_Type } from "@/types/proto/api/memo_service_pb";

import type { UserSetting_TagsSetting } from "@/types/proto/api/user_service_pb";

export type RelationDirection = "referencing" | "referenced";

export const isReferenceRelation = (relation: MemoRelation): boolean => relation.type === MemoRelation_Type.REFERENCE;

export const getAnnotationSource = (memo: Memo) =>
  memo.relations?.find((relation) => relation.type === MemoRelation_Type.ANNOTATION && relation.memo?.name === memo.name)?.relatedMemo;

export const getEditorReferenceRelations = (relations: MemoRelation[], memoName?: string): MemoRelation[] => {
  return relations.filter(
    (relation) => isReferenceRelation(relation) && (!memoName || !relation.memo?.name || relation.memo.name === memoName),
  );
};

export const getRelationBuckets = (relations: MemoRelation[], currentMemoName?: string) => {
  return relations.reduce(
    (groups, relation) => {
      if (!isReferenceRelation(relation)) {
        return groups;
      }

      if (relation.memo?.name === currentMemoName && relation.relatedMemo?.name !== currentMemoName) {
        groups.referencing.push(relation);
      } else if (relation.memo?.name !== currentMemoName && relation.relatedMemo?.name === currentMemoName) {
        groups.referenced.push(relation);
      }

      return groups;
    },
    {
      referencing: [] as MemoRelation[],
      referenced: [] as MemoRelation[],
    },
  );
};

export const getRelationMemo = (relation: MemoRelation, direction: RelationDirection) => {
  return direction === "referencing" ? relation.relatedMemo : relation.memo;
};

export const getRelationMemoName = (relation: MemoRelation, direction: RelationDirection): string => {
  return getRelationMemo(relation, direction)?.name ?? "";
};

/** Ordinary reference records carry no reliable tag list until the related note has loaded. */
export function referenceSnippet(
  reference: MemoRelation_MemoRef,
  resolved: MemoRelation_MemoRef | null | undefined,
  settings: UserSetting_TagsSetting | undefined,
): string {
  if (resolved) return isMemoBlurred(resolved, settings) ? resolved.name : resolved.snippet;
  if (resolved === null || Object.values(settings?.tags ?? {}).some((tag) => tag.blurContent)) return reference.name;
  return reference.snippet;
}

/** The links that point to this memo, shown read-only while it's edited. */
export const getEditorBacklinkRelations = (relations: MemoRelation[], memoName?: string): MemoRelation[] =>
  memoName ? getRelationBuckets(relations, memoName).referenced : [];

/** A related memo's date on its row: month and day, with the year when it isn't this year. */
export const formatRelationDate = (date: Date, locale: string): string =>
  date.toLocaleDateString(locale, {
    timeZone: APP_TIME_ZONE,
    month: "short",
    day: "numeric",
    year: inAppTimeZone(date).year() === inAppTimeZone().year() ? undefined : "numeric",
  });

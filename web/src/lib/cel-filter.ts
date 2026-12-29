import type { MemoSearch } from "@/types/proto/api/memo_service_pb";

const MAX_FILTER_SIZE = 8192;
export const FILTER_TOO_LONG = `filter exceeds ${MAX_FILTER_SIZE} code points`;

// Reject oversized input early. Go checks the final expression after escaping and expansion.
export const isFilterTooLong = (expression = "", search?: MemoSearch) => {
  const values = search ? [...search.keywords, ...search.allTags, ...search.includeAny, ...search.excludeAny] : [];
  return Array.from(expression + values.join("")).length > MAX_FILTER_SIZE;
};

export const combineCELFilters = (...filters: Array<string | undefined>): string | undefined => {
  const conditions = filters.filter((filter): filter is string => Boolean(filter));
  return conditions.length === 0 ? undefined : conditions.map((filter) => `(${filter})`).join(" && ");
};

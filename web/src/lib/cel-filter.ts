// Match the CEL parser limit in filter/engine.go, measured in Unicode code points.
export const isFilterTooLong = (expression = "") => Array.from(expression).length > 8192;

export const combineCELFilters = (...filters: Array<string | undefined>): string | undefined => {
  const conditions = filters.filter((filter): filter is string => Boolean(filter));
  return conditions.length === 0 ? undefined : conditions.map((filter) => `(${filter})`).join(" && ");
};

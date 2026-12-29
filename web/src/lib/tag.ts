import type { UserSetting_TagMetadata, UserSetting_TagsSetting } from "@/types/proto/api/user_service_pb";

// Cache compiled regexes to avoid re-compiling on every tag render.
const compiledPatternCache = new Map<string, RegExp | null>();

/** Merge exact tag counts without inheriting Object prototype keys. */
export const mergeTagCounts = (...sources: Array<Record<string, number> | undefined>): Record<string, number> => {
  const result = Object.create(null) as Record<string, number>;
  for (const source of sources) {
    for (const [tag, count] of Object.entries(source ?? {})) result[tag] = (result[tag] ?? 0) + count;
  }
  return result;
};

const getCompiledPattern = (pattern: string): RegExp | null => {
  if (compiledPatternCache.has(pattern)) {
    return compiledPatternCache.get(pattern)!;
  }
  let re: RegExp | null = null;
  try {
    re = new RegExp(`^(?:${pattern})$`);
  } catch {
    // Invalid pattern — cache as null so we skip it without retrying.
  }
  compiledPatternCache.set(pattern, re);
  return re;
};

/**
 * Finds the first matching TagMetadata for a given tag name by treating each
 * key in tagsSetting.tags as an anchored regex pattern (^pattern$).
 *
 * Lookup order:
 * 1. Exact key match (O(1) fast path, backward-compatible).
 * 2. Iterate all keys and test as anchored regex — first match wins.
 */
export const findTagMetadata = (tag: string, tagsSetting: UserSetting_TagsSetting): UserSetting_TagMetadata | undefined => {
  // Fast path: exact match.
  if (Object.hasOwn(tagsSetting.tags, tag)) {
    return tagsSetting.tags[tag];
  }

  // Regex path: treat each key as an anchored pattern.
  for (const [pattern, metadata] of Object.entries(tagsSetting.tags)) {
    const re = getCompiledPattern(pattern);
    if (re?.test(tag)) {
      return metadata;
    }
  }

  return undefined;
};

const regexSyntax = /[.*+?^${}()|[\]\\]/;

export interface TagRule {
  key: string;
  paths?: string[];
  prefix?: string;
}

const MAX_RULES = 128;
const MAX_PATHS = 8192;

// Resolve display regexes with the same JS matcher used by the editor.
// Only the server can count distinct memos across multiple matching branches.
export function planTagRuleCounts(rules: string[], tagCounts?: Record<string, number>) {
  const local = Object.create(null) as Record<string, number>;
  const batches: TagRule[][] = [];
  if (!tagCounts) return { local, batches };

  let tags: string[] | undefined;
  let pathCount = 0;
  for (const key of rules) {
    if (!regexSyntax.test(key)) {
      local[key] = Object.hasOwn(tagCounts, key) ? tagCounts[key] : 0;
      continue;
    }
    let rule: TagRule;
    const prefix = key.slice(0, -2);
    if (key.endsWith(".*") && !regexSyntax.test(prefix)) {
      rule = { key, prefix };
    } else {
      const pattern = getCompiledPattern(key);
      tags ??= Object.keys(tagCounts).sort();
      const matches = new Set(tags.filter((tag) => tag === key || pattern?.test(tag)));
      const paths = [...matches].filter((tag) => {
        for (let i = tag.indexOf("/"); i >= 0; i = tag.indexOf("/", i + 1)) {
          if (matches.has(tag.slice(0, i))) return false;
        }
        return true;
      });
      if (paths.length < 2) {
        local[key] = paths.length ? tagCounts[paths[0]] : 0;
        continue;
      }
      // Splitting a single union would count the same memo more than once.
      if (paths.length > MAX_PATHS) continue;
      rule = { key, paths };
    }
    const size = rule.paths?.length ?? 0;
    let batch = batches.at(-1);
    if (!batch || batch.length === MAX_RULES || pathCount + size > MAX_PATHS) {
      batch = [];
      batches.push(batch);
      pathCount = 0;
    }
    batch.push(rule);
    pathCount += size;
  }
  return { local, batches };
}

/**
 * Returns true if the given string is a valid, ReDoS-safe JavaScript regex pattern.
 *
 * Rejects patterns with nested quantifiers (e.g. `(a+)+`) which can cause
 * catastrophic backtracking in JavaScript's regex engine.
 */
export const isValidTagPattern = (pattern: string): boolean => {
  if (!pattern) return false;
  try {
    new RegExp(pattern);
  } catch {
    return false;
  }
  // Reject nested quantifiers: a quantified group whose body itself contains
  // a quantifier — the classic ReDoS shape e.g. (a+)+, (a*b?)+, (x|y+)+.
  if (/\((?:[^()]*[*+?{][^()]*)\)[*+?{]/.test(pattern)) {
    return false;
  }
  return true;
};

/** Whether any of the memo's tags is set to blur its content for this user. */
export const isMemoBlurred = (memo: { tags: string[] }, tagsSetting: UserSetting_TagsSetting | undefined): boolean =>
  tagsSetting !== undefined && memo.tags.some((tag) => findTagMetadata(tag, tagsSetting)?.blurContent === true);

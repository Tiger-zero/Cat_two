import { describe, expect, it } from "vitest";
import { planTagRuleCounts } from "@/lib/tag";

describe("planTagRuleCounts", () => {
  const counts = { universidade: 2, "universidade/sts": 1 };

  it("uses local branch counts for exact, unmatched, and single matches, including prototype-shaped and invalid regex keys", () => {
    const result = planTagRuleCounts(["universidade", "toString", "C++", "a+", "x|y", "__proto__"], {
      ...counts,
      "C++": 1,
      aaa: 2,
      ["__proto__"]: 4,
    });
    expect(result.batches).toEqual([]);
    expect(result.local).toEqual({ universidade: 2, toString: 0, "C++": 1, "a+": 2, "x|y": 0, ["__proto__"]: 4 });
    expect(Object.getPrototypeOf(result.local)).toBeNull();
    expect(planTagRuleCounts(["universidade"], undefined).local).toEqual({});
  });

  it.each(["universidade", "universidade/", ""])("uses one compact literal prefix for %j, preserving the empty prefix", (prefix) => {
    const key = `${prefix}.*`;
    expect(planTagRuleCounts([key], counts).batches).toEqual([[{ key, prefix }]]);
  });

  it("combines literal and anchored JS regex matches, omitting branches covered by parents", () => {
    const result = planTagRuleCounts(["a+", "a[xy].*", "(?=a)ax|b"], { aaa: 2, "a+": 1, baaa: 1, ay: 1, ax: 2, "ax/x": 1, b: 1 });
    expect(result.batches).toEqual([
      [
        { key: "a+", paths: ["a+", "aaa"] },
        { key: "a[xy].*", paths: ["ax", "ay"] },
        { key: "(?=a)ax|b", paths: ["ax", "b"] },
      ],
    ]);
  });

  it("batches by rule and path limits, keeping a large union together and omitting only oversized unions", () => {
    const tags = Object.fromEntries(Array.from({ length: 8192 }, (_, i) => [`😀${i}`, 1]));
    const { batches, local } = planTagRuleCounts([".+", "😀.+", "a|b"], { ...tags, a: 1, b: 1 });
    expect(batches.map((batch) => batch.map(({ key }) => key))).toEqual([["😀.+"], ["a|b"]]);
    expect(batches[0][0].paths).toHaveLength(8192);
    expect(local[".+"]).toBeUndefined();
    const rules = Array.from({ length: 129 }, (_, i) => `x${i}.*`);
    expect(planTagRuleCounts(rules, counts).batches.map((batch) => batch.length)).toEqual([128, 1]);
  });
});

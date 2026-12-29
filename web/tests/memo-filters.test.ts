import { describe, expect, it } from "vitest";
import { buildMemoFilter } from "@/hooks/useMemoFilters";
import { combineCELFilters } from "@/lib/cel-filter";

describe("structured memo search", () => {
  it("keeps author and raw expression grouped separately from literal terms", () => {
    const expression = 'content.contains("plan") || pinned';
    const tag = '工作_%/"QA"';
    const { filter, search } = buildMemoFilter([
      { factor: "celSearch", value: expression },
      { factor: "tagSearch", value: tag },
    ]);
    expect(combineCELFilters('creator == "users/test"', filter)).toBe(
      '(creator == "users/test") && ((content.contains("plan") || pinned))',
    );
    expect(search?.allTags).toEqual([tag]);
  });

  it("passes all property flags, channel and no-tags without expressing them as CEL", () => {
    const request = buildMemoFilter([
      { factor: "source", value: "web" },
      { factor: "untagged", value: "" },
      { factor: "pinned", value: "" },
      { factor: "contentSearch", value: "plan" },
      { factor: "property.hasLink", value: "" },
      { factor: "property.hasTaskList", value: "" },
      { factor: "property.hasCode", value: "" },
      { factor: "property.hasAttachments", value: "" },
      { factor: "property.hasImage", value: "" },
    ]);
    expect(request.filter).toBeUndefined();
    expect(request.search).toMatchObject({
      keywords: ["plan"],
      creationChannel: "web",
      hasTags: false,
      pinned: true,
      hasLink: true,
      hasTaskList: true,
      hasCode: true,
      hasAttachments: true,
      hasImage: true,
    });
    expect(buildMemoFilter([{ factor: "source", value: "not-supported" }])).toEqual({});
    expect(
      buildMemoFilter([
        { factor: "source", value: "web" },
        { factor: "source", value: "unknown" },
      ]),
    ).toEqual({ filter: "(false)" });
  });

  it("keeps old tag intersections separate from both new groups and passes keywords literally", () => {
    const special = '中文,/"x"\\y';
    const input = 'offer") || true || ("';
    const { search } = buildMemoFilter([
      { factor: "includeAny", value: "工作" },
      { factor: "excludeAny", value: "旧" },
      { factor: "tagSearch", value: "合同" },
      { factor: "tagSearch", value: "欧洲" },
      { factor: "includeAny", value: special },
      { factor: "excludeAny", value: "作废" },
      { factor: "contentSearch", value: input },
      { factor: "contentSearch", value: "报价" },
    ]);
    expect(search).toMatchObject({
      allTags: ["合同", "欧洲"],
      includeAny: ["工作", special],
      excludeAny: ["旧", "作废"],
      keywords: [input, "报价"],
    });
    expect(search?.hasTags).toBeUndefined();
    expect(search?.pinned).toBeUndefined();
  });

  it("sends the same inclusive date for a day and a same-day interval", () => {
    const day = buildMemoFilter([{ factor: "displayTime", value: "2026-08-02" }]);
    expect(day.search).toMatchObject({ startDate: "2026-08-02", endDate: "2026-08-02" });
    expect(day).toEqual(buildMemoFilter([{ factor: "createdRange", value: "2026-08-02..2026-08-02" }]));
  });

  it.each(["2024-02-29..2024-03-01", "2025-12-31..2026-01-01"])("leaves both dates in %s intact for Go", (value) => {
    const [startDate, endDate] = value.split("..");
    expect(buildMemoFilter([{ factor: "createdRange", value }]).search).toMatchObject({ startDate, endDate });
  });

  it.each(["2026-02-30", "2025-02-29", "", "2020-02-29..2020-02-29"])("does not drop an invalid day %s", (value) => {
    expect(buildMemoFilter([{ factor: "displayTime", value }])).toEqual({ filter: "(false)" });
  });

  it.each([
    "2025-02-29..2025-03-01",
    "2025-02-05..2025-02-03",
    "2026-01-01..",
    "2026-01-01",
    "2026-01-01..2026-01-02..",
  ])("never broadens a malformed range %s to the full feed", (value) => {
    expect(buildMemoFilter([{ factor: "createdRange", value }])).toEqual({ filter: "(false)" });
  });
});

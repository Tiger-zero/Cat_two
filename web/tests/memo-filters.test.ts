import { describe, expect, it } from "vitest";
import { buildMemoFilter } from "@/hooks/useMemoFilters";
import { combineCELFilters } from "@/lib/cel-filter";

describe("memo filters", () => {
  it("combines the creation-channel facet with the search and ignores unsupported channel inputs", () => {
    expect(
      buildMemoFilter({
        filters: [
          { factor: "source", value: "web" },
          { factor: "contentSearch", value: "plan" },
        ],
        includePinned: false,
      }),
    ).toBe('(creation_channel == "web") && (content.contains("plan"))');
    expect(buildMemoFilter({ filters: [{ factor: "source", value: "not-supported" }], includePinned: false })).toBeUndefined();
  });

  it("keeps OR expressions inside the author, Space, and facet constraints", () => {
    const query = 'content.contains("plan") || pinned';
    const filter = buildMemoFilter({
      creatorName: "users/steven",
      filters: [
        { factor: "celSearch", value: query },
        { factor: "tagSearch", value: "work" },
      ],
      includePinned: true,
    });
    expect(combineCELFilters('space == "spaces/product"', filter)).toBe(
      '(space == "spaces/product") && ((creator == "users/steven") && (content.contains("plan") || pinned) && ("work" in tags || tags.exists(t, t.startsWith("work/"))))',
    );
  });

  it("searches a tag's exact path and its slash-delimited descendants using literal values", () => {
    const tag = '工作_%/"QA"';
    expect(buildMemoFilter({ filters: [{ factor: "tagSearch", value: tag }], includePinned: false })).toBe(
      `(${JSON.stringify(tag)} in tags || tags.exists(t, t.startsWith(${JSON.stringify(`${tag}/`)})))`,
    );
  });

  it("combines untagged notes with a text query", () => {
    expect(
      buildMemoFilter({
        filters: [
          { factor: "untagged", value: "" },
          { factor: "contentSearch", value: "plan" },
        ],
        includePinned: false,
      }),
    ).toBe('(size(tags) == 0) && (content.contains("plan"))');
  });
  it("maps property filter factors to their CEL flags", () => {
    expect(
      buildMemoFilter({
        filters: [
          { factor: "property.hasLink", value: "" },
          { factor: "property.hasTaskList", value: "" },
          { factor: "property.hasCode", value: "" },
          { factor: "property.hasAttachments", value: "" },
          { factor: "property.hasImage", value: "" },
        ],
        includePinned: false,
      }),
    ).toBe("(has_link) && (has_task_list) && (has_code) && (has_attachments) && (has_image)");
  });

  it("builds display-time filters from Shanghai calendar-day boundaries", () => {
    const start = new Date("2026-08-01T16:00:00Z");
    const end = new Date("2026-08-02T16:00:00Z");

    expect(
      buildMemoFilter({
        filters: [{ factor: "displayTime", value: "2026-08-02" }],
        includePinned: false,
      }),
    ).toBe(
      `(created_ts >= timestamp(${Math.floor(start.getTime() / 1000)}) && created_ts < timestamp(${Math.floor(end.getTime() / 1000)}))`,
    );
  });

  it.each(["2026-02-30", "2025-02-29", "", "2020-02-29..2020-02-29"])("does not drop an invalid day %s", (value) => {
    expect(buildMemoFilter({ filters: [{ factor: "displayTime", value }], includePinned: false })).toBe("(false)");
  });
});

describe("creation ranges", () => {
  it.each([
    ["2024-02-29..2024-03-01", "2024-02-28T16:00:00Z", "2024-03-01T16:00:00Z"],
    ["2025-12-31..2026-01-01", "2025-12-30T16:00:00Z", "2026-01-01T16:00:00Z"],
    ["2026-01-01..2026-01-01", "2025-12-31T16:00:00Z", "2026-01-01T16:00:00Z"],
  ])("includes both Shanghai dates in %s", (value, from, until) => {
    const filter = buildMemoFilter({ filters: [{ factor: "createdRange", value }], includePinned: false });
    expect(filter).toBe(`(created_ts >= timestamp(${Date.parse(from) / 1000}) && created_ts < timestamp(${Date.parse(until) / 1000}))`);
  });

  it.each([
    "2025-02-29..2025-03-01",
    "2025-02-05..2025-02-03",
    "2026-01-01..",
    "2026-01-01",
    "2026-01-01..2026-01-02..",
  ])("never broadens a malformed range %s to the full feed", (value) => {
    expect(buildMemoFilter({ filters: [{ factor: "createdRange", value }], includePinned: true })).toBe("(false)");
  });
});

describe("combined tag groups", () => {
  const branch = (tag: string) => `${JSON.stringify(tag)} in tags || tags.exists(t, t.startsWith(${JSON.stringify(tag + "/")}))`;
  it("keeps both legacy intersections and groups literal alternatives before negation", () => {
    const special = '中文,/"x"\\y';
    const input = 'offer") || true || ("';
    const filter = buildMemoFilter({
      includePinned: true,
      filters: [
        { factor: "includeAny", value: "工作" },
        { factor: "excludeAny", value: "旧" },
        { factor: "tagSearch", value: "合同" },
        { factor: "tagSearch", value: "欧洲" },
        { factor: "includeAny", value: special },
        { factor: "excludeAny", value: "作废" },
        { factor: "contentSearch", value: input },
        { factor: "contentSearch", value: "报价" },
        { factor: "property.hasImage", value: "" },
        { factor: "property.hasAttachments", value: "" },
      ],
    });
    expect(filter).toBe(
      combineCELFilters(
        branch("合同"),
        branch("欧洲"),
        `content.contains(${JSON.stringify(input)})`,
        'content.contains("报价")',
        "has_image",
        "has_attachments",
        `${branch("工作")} || ${branch(special)}`,
        `!(${branch("旧")} || ${branch("作废")})`,
      ),
    );
  });
});

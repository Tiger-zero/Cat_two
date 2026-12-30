import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { estimateMemoCardHeight } from "@/components/PagedMemoList/memoCardHeight";
import { AttachmentSchema } from "@/types/proto/api/attachment_service_pb";
import { MemoRelation_MemoRefSchema, MemoRelation_Type, MemoRelationSchema, MemoSchema } from "@/types/proto/api/memo_service_pb";

const buildAttachment = (overrides: MessageInitShape<typeof AttachmentSchema>) =>
  create(AttachmentSchema, {
    name: "attachments/test",
    filename: "test.bin",
    type: "application/octet-stream",
    ...overrides,
  });

const buildCommentRelation = (memoName: string, index: number) =>
  create(MemoRelationSchema, {
    type: MemoRelation_Type.COMMENT,
    memo: create(MemoRelation_MemoRefSchema, { name: `memos/comment-${index}` }),
    relatedMemo: create(MemoRelation_MemoRefSchema, { name: memoName }),
  });

const buildMemo = (overrides: MessageInitShape<typeof MemoSchema> = {}) =>
  create(MemoSchema, {
    name: "memos/main",
    content: "hello",
    attachments: [],
    relations: [],
    ...overrides,
  });

describe("estimateMemoCardHeight", () => {
  it("wraps Chinese characters at full width and accounts for the 27px line height", () => {
    // After padding and actions, 160px fit ten Chinese characters or twenty average Latin letters.
    const estimate = (content: string) => estimateMemoCardHeight(buildMemo({ content }), { columnWidth: 268 });
    expect(estimate("记".repeat(40)) - estimate("a".repeat(40))).toBe(2 * 27);
    expect(estimate("记".repeat(40))).toBe(estimate("笔记\n笔记\n笔记\n笔记"));
    expect(estimate("笔记".repeat(100))).toBe(estimate("笔记".repeat(10_000)));
  });

  it("adjusts wrapping and line height when the reader chooses larger text", () => {
    const memo = buildMemo({ content: "记".repeat(40) });
    const regular = estimateMemoCardHeight(memo, { columnWidth: 268 });
    const large = estimateMemoCardHeight(memo, { columnWidth: 268, fontSize: 20 });
    expect(large - regular).toBe(5 * 31 - 4 * 27);
  });

  it("accounts for visual attachments before images have loaded", () => {
    const plain = buildMemo();
    const withImage = buildMemo({
      attachments: [
        buildAttachment({
          name: "attachments/image",
          filename: "image.png",
          type: "image/png",
        }),
      ],
    });

    expect(estimateMemoCardHeight(withImage, { columnWidth: 320 })).toBeGreaterThan(
      estimateMemoCardHeight(plain, { columnWidth: 320 }) + 100,
    );
  });

  it("does not count an inline managed image again as an attachment gallery", () => {
    const image = buildAttachment({ name: "attachments/image", filename: "image.png", type: "image/png" });
    const inline = buildMemo({ content: "![image](/file/attachments/image)", attachments: [image] });
    const external = buildMemo({ content: "![image](https://example.com/image.png)", attachments: [image] });

    expect(estimateMemoCardHeight(inline, { columnWidth: 320 })).toBeLessThan(estimateMemoCardHeight(external, { columnWidth: 320 }));
  });

  it("estimates the visible comment preview height and caps it at three comments", () => {
    const oneComment = buildMemo({ relations: [buildCommentRelation("memos/main", 1)] });
    const threeComments = buildMemo({
      relations: [1, 2, 3].map((index) => buildCommentRelation("memos/main", index)),
    });
    const fiveComments = buildMemo({
      relations: [1, 2, 3, 4, 5].map((index) => buildCommentRelation("memos/main", index)),
    });

    expect(estimateMemoCardHeight(threeComments, { columnWidth: 320 })).toBeGreaterThan(
      estimateMemoCardHeight(oneComment, { columnWidth: 320 }),
    );
    expect(estimateMemoCardHeight(fiveComments, { columnWidth: 320 })).toBe(estimateMemoCardHeight(threeComments, { columnWidth: 320 }));
  });
});

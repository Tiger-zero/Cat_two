import { CLAMP_PREVIEW_HEIGHT_PX, CLAMP_TRIGGER_HEIGHT_PX } from "@/components/ClampedSection";
import { getAnnotationSource } from "@/components/MemoMetadata/Relation/relationHelpers";
import { DEFAULT_MEMO_FONT_SIZE } from "@/hooks/useDevicePreferences";
import type { Attachment } from "@/types/proto/api/attachment_service_pb";
import type { Memo } from "@/types/proto/api/memo_service_pb";
import { MemoRelation_Type } from "@/types/proto/api/memo_service_pb";
import { getAttachmentType, isMotionAttachment } from "@/utils/attachment";
import { filterInlineManagedAttachments } from "@/utils/managed-attachment";
import { buildAttachmentVisualItems } from "@/utils/media-item";

interface EstimateMemoCardHeightOptions {
  columnWidth: number;
  fontSize?: number;
}

// Desktop card padding and border, plus the timestamp link’s transparent focus border.
const CARD_VERTICAL_PADDING = 26;
const CARD_ACTION_HEIGHT = 28;
const CARD_TIMESTAMP_HEIGHT = 22;
const CARD_FOOTER_GAP = 2;
const CARD_SECTION_GAP = 10;
const SHOW_MORE_BUTTON_HEIGHT = 28;

// Desktop inline padding plus the top-right controls and their gap beside the text.
const CONTENT_HORIZONTAL_PADDING = 108;
const WIDE_CHARACTER = /[\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\uff01-\uff60]/;

const MARKDOWN_IMAGE_HEIGHT = 220;
const SINGLE_IMAGE_HEIGHT = 260;
const SINGLE_VIDEO_ASPECT_RATIO = 9 / 16;
const TWO_VISUAL_ITEMS_HEIGHT = 240;
const MOSAIC_VISUAL_ITEMS_HEIGHT = 288;
const SIX_VISUAL_ITEMS_HEIGHT = 320;
const ATTACHMENT_SECTION_HEADER_HEIGHT = 36;
const ATTACHMENT_SECTION_PADDING = 16;
const ATTACHMENT_SECTION_GAP = 8;
const AUDIO_ATTACHMENT_ROW_HEIGHT = 92;
const DOCUMENT_ATTACHMENT_ROW_HEIGHT = 64;

const REACTION_ROW_HEIGHT = 28;
const COMMENT_PREVIEW_HEADER_HEIGHT = 20;
const COMMENT_PREVIEW_ROW_HEIGHT = 44;
const COMMENT_PREVIEW_VERTICAL_PADDING = 20;
const MAX_VISIBLE_COMMENT_PREVIEWS = 3;

const estimateWrappedTextHeight = (content: string, columnWidth: number, fontSize: number): number => {
  const lineHeight = fontSize + 11; // Same leading as --memos-note-line-height.
  const textWidth = Math.max(1, columnWidth - CONTENT_HORIZONTAL_PADDING);
  // Count CJK characters as two cells. Stop once the compact preview will fold,
  // so resizing a column never needs to scan an entire long document for line breaks.
  const cellsPerLine = Math.max(2, Math.floor(textWidth / (fontSize / 2)));
  let lineCount = 1;
  let used = 0;
  for (let i = 0; i < content.length && lineCount * lineHeight <= CLAMP_TRIGGER_HEIGHT_PX; i++) {
    if (content[i] === "\n") {
      lineCount++;
      used = 0;
      continue;
    }
    const cells = WIDE_CHARACTER.test(content.charAt(i)) ? 2 : 1;
    if (used + cells > cellsPerLine) {
      lineCount++;
      used = 0;
    }
    used += cells;
  }
  return lineCount * lineHeight;
};

const countMarkdownImages = (content: string): number => {
  const markdownImages = content.match(/!\[[^\]]*]\([^)]+\)/g)?.length ?? 0;
  const htmlImages = content.match(/<img\s/gi)?.length ?? 0;
  return markdownImages + htmlImages;
};

const isVisualAttachment = (attachment: Attachment): boolean => {
  const type = getAttachmentType(attachment);
  return type === "image/*" || type === "video/*" || isMotionAttachment(attachment);
};

const isAudioAttachment = (attachment: Attachment): boolean => getAttachmentType(attachment) === "audio/*";

const estimateVisualGalleryHeight = (visualAttachments: Attachment[], columnWidth: number): number => {
  const count = buildAttachmentVisualItems(visualAttachments).length;
  if (count === 0) return 0;
  if (count === 1) {
    const type = getAttachmentType(visualAttachments[0]!);
    return type === "video/*" ? Math.round(columnWidth * SINGLE_VIDEO_ASPECT_RATIO) : SINGLE_IMAGE_HEIGHT;
  }
  if (count === 2) return TWO_VISUAL_ITEMS_HEIGHT;
  if (count <= 4) return MOSAIC_VISUAL_ITEMS_HEIGHT;
  return SIX_VISUAL_ITEMS_HEIGHT;
};

const estimateAttachmentSectionHeight = (attachments: Attachment[], columnWidth: number): number => {
  if (attachments.length === 0) return 0;

  const visual = attachments.filter(isVisualAttachment);
  const audio = attachments.filter(isAudioAttachment);
  const docs = attachments.filter((attachment) => !isVisualAttachment(attachment) && !isAudioAttachment(attachment));
  const contentParts = [
    estimateVisualGalleryHeight(visual, columnWidth),
    audio.length > 0 ? audio.length * AUDIO_ATTACHMENT_ROW_HEIGHT + Math.max(0, audio.length - 1) * ATTACHMENT_SECTION_GAP : 0,
    docs.length > 0 ? docs.length * DOCUMENT_ATTACHMENT_ROW_HEIGHT + Math.max(0, docs.length - 1) * ATTACHMENT_SECTION_GAP : 0,
  ].filter((height) => height > 0);

  const contentHeight =
    contentParts.reduce((total, height) => total + height, 0) + Math.max(0, contentParts.length - 1) * ATTACHMENT_SECTION_GAP;
  return ATTACHMENT_SECTION_HEADER_HEIGHT + ATTACHMENT_SECTION_PADDING + contentHeight;
};

const countCommentRelations = (memo: Memo): number =>
  (memo.relations ?? []).filter((relation) => relation.type === MemoRelation_Type.COMMENT && relation.relatedMemo?.name === memo.name)
    .length;

const estimateCommentPreviewHeight = (memo: Memo): number => {
  const visibleCommentCount = Math.min(countCommentRelations(memo), MAX_VISIBLE_COMMENT_PREVIEWS);
  if (visibleCommentCount === 0) return 0;
  return COMMENT_PREVIEW_VERTICAL_PADDING + COMMENT_PREVIEW_HEADER_HEIGHT + visibleCommentCount * COMMENT_PREVIEW_ROW_HEIGHT;
};

const estimateCompactBodyHeight = (
  memo: Memo,
  { columnWidth, fontSize = DEFAULT_MEMO_FONT_SIZE }: EstimateMemoCardHeightOptions,
): number => {
  const content = memo.content ?? "";
  const collapsed = CLAMP_PREVIEW_HEIGHT_PX + SHOW_MORE_BUTTON_HEIGHT;
  const textHeight = estimateWrappedTextHeight(content, columnWidth, fontSize);
  if (textHeight > CLAMP_TRIGGER_HEIGHT_PX) return collapsed;
  const contentHeight = textHeight + countMarkdownImages(content) * MARKDOWN_IMAGE_HEIGHT;
  if (contentHeight > CLAMP_TRIGGER_HEIGHT_PX) return collapsed;
  if (!memo.attachments?.length) return contentHeight;
  const attachmentHeight = estimateAttachmentSectionHeight(filterInlineManagedAttachments(content, memo.attachments), columnWidth);
  const bodyHeight = contentHeight + attachmentHeight + (attachmentHeight > 0 ? CARD_SECTION_GAP : 0);
  return bodyHeight > CLAMP_TRIGGER_HEIGHT_PX ? collapsed : bodyHeight;
};

export const estimateMemoCardHeight = (memo: Memo, options: EstimateMemoCardHeightOptions): number => {
  const compactBodyHeight = estimateCompactBodyHeight(memo, options);
  const reactionHeight = (memo.reactions ?? []).length > 0 ? CARD_SECTION_GAP + REACTION_ROW_HEIGHT : 0;

  const footerHeight = memo.createTime ? CARD_FOOTER_GAP + CARD_TIMESTAMP_HEIGHT : 0;
  const annotationHeight =
    (getAnnotationSource(memo) ? 2 * CARD_ACTION_HEIGHT : 0) + (memo.annotationCount > 0 ? CARD_TIMESTAMP_HEIGHT : 0);
  return (
    CARD_VERTICAL_PADDING +
    Math.max(CARD_ACTION_HEIGHT, compactBodyHeight + reactionHeight + annotationHeight) +
    estimateCommentPreviewHeight(memo) +
    footerHeight
  );
};

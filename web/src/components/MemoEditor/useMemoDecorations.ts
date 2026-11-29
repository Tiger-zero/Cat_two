import type { Editor, TagsOptions } from "@usememos/editor";
import { useEffect, useMemo, useRef } from "react";
import { useAuth } from "@/contexts/AuthContext";
import { memoMentionOptions, memoTagOptions } from "@/lib/memo-markdown";

export interface MemoDecorations {
  /** `tags()` class, attributes and click: inline tints in the viewer's custom tag colors. */
  readonly tags: Pick<TagsOptions, "class" | "attributes" | "onClick">;
  /** `mentions()` class, attributes and click: the primary color for the signed-in owner. */
  readonly mentions: Pick<TagsOptions, "class" | "attributes" | "onClick">;
}

export interface MemoDecorationHandlers {
  /** A tag was clicked to be followed, without its `#`. */
  onTagClick?: (tag: string) => void;
  /** The signed-in owner’s mention was clicked, without its `@`. Other names remain plain text. */
  onMentionClick?: (username: string) => void;
}

/**
 * What a memo's tags and mentions look like wherever a memo is shown, and what a click on
 * them does. In this single-account instance, only the signed-in username resolves.
 */
export function useMemoDecorations(editor: Editor | null, editable: boolean, handlers: MemoDecorationHandlers = {}): MemoDecorations {
  const { userTagsSetting, currentUser } = useAuth();
  const username = currentUser?.username;
  const tagsSettingRef = useRef(userTagsSetting);
  tagsSettingRef.current = userTagsSetting;
  const usernameRef = useRef(username);
  usernameRef.current = username;
  const handlersRef = useRef({ ...handlers, editable });
  handlersRef.current = { ...handlers, editable };
  const tagsInteractive = !editable && Boolean(handlers.onTagClick);

  useEffect(() => {
    if (!editor || !tagsInteractive) return;
    let pressedTag: HTMLElement | null = null;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (editor.isEditable || event.defaultPrevented || event.isComposing || event.altKey || event.ctrlKey || event.metaKey) return;
      const tag = event.target;
      if (!(tag instanceof HTMLElement) || !tag.matches('[data-tag][role="button"]')) return;
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      event.stopPropagation();
      if (event.repeat) return;
      if (event.key === "Enter") tag.click();
      else pressedTag = tag;
    };
    const handleKeyUp = (event: KeyboardEvent) => {
      if (event.key !== " ") return;
      const tag = pressedTag;
      pressedTag = null;
      if (!tag || event.target !== tag || editor.isEditable) return;
      event.preventDefault();
      event.stopPropagation();
      tag.click();
    };
    const handleFocusOut = () => {
      pressedTag = null;
    };
    editor.root.addEventListener("keydown", handleKeyDown);
    editor.root.addEventListener("keyup", handleKeyUp);
    editor.root.addEventListener("focusout", handleFocusOut);
    return () => {
      editor.root.removeEventListener("keydown", handleKeyDown);
      editor.root.removeEventListener("keyup", handleKeyUp);
      editor.root.removeEventListener("focusout", handleFocusOut);
    };
  }, [editor, tagsInteractive]);

  const decorated = useRef({ username, userTagsSetting, tagsInteractive });
  useEffect(() => {
    const changed =
      decorated.current.username !== username ||
      decorated.current.userTagsSetting !== userTagsSetting ||
      decorated.current.tagsInteractive !== tagsInteractive;
    decorated.current = { username, userTagsSetting, tagsInteractive };
    if (changed) editor?.redecorate();
  }, [editor, username, userTagsSetting, tagsInteractive]);

  return useMemo(
    () => ({
      tags: {
        ...memoTagOptions(
          () => tagsSettingRef.current,
          () => !handlersRef.current.editable && Boolean(handlersRef.current.onTagClick),
        ),
        onClick: ({ match }) => {
          const onTagClick = handlersRef.current.onTagClick;
          if (!onTagClick) return false;
          onTagClick(match.slice(1));
          return true;
        },
      },
      mentions: {
        ...memoMentionOptions((mentioned) => usernameRef.current === mentioned),
        onClick: ({ match }) => {
          const username = match.slice(1);
          const onMentionClick = handlersRef.current.onMentionClick;
          if (!onMentionClick || usernameRef.current !== username) return false;
          onMentionClick(username);
          return true;
        },
      },
    }),
    [],
  );
}

# Themes

Color and font tokens come from `@usememos/ui` (read `web/node_modules/@usememos/ui/llms.txt`,
then its color.md). Every token is a CSS variable named `--mu-<name>`; the Tailwind utilities for them
carry an `mu-` prefix (`bg-mu-surface`, `text-mu-text-secondary`).

- **Light** uses a neutral `#FAFAFA` canvas for the home page, sidebar, calendar and trash.
  White cards and the composer use a 1px `#D6D6D6` border without a shadow.
  Use `--mu-primary` (`#306B3D`) for text and `--memos-control-fill` (`#398346`) for solid controls.
  Light tags and selected rows use dark green text on `#EAF4E8`. Custom tag tints take precedence.
  The settings dialog scopes its own text and divider colors in `components/Settings/settings.css`.
  **Dark** uses `#121212` for the canvas, sidebar and shared surfaces, with lighter green actions.
  Both themes use a borderless desktop home sidebar. When a wallpaper is set, the account,
  statistics, and tags show it through the sidebar. The calendar panel stays opaque.
  Both use the same component roles and are selected by `data-theme="light" | "dark"` on `<html>`.
  The settings radio group, account menu and sidebar share `useChangeTheme` for immediate feedback,
  ordered updates and rollback on failure. `utils/theme.ts` sets the attribute from the saved preference (`default`, `default-dark`, `paper` or
  `system`, kept as they are in the account setting and in localStorage) and the OS scheme.
- **Paper** (`paper.css`) is memos' app theme: a `[data-theme="paper"]` rule that must set every name in
  the package's `themeTokens` (29 colors), with every text pair at 4.5:1 or more.
  `tests/paper-theme.test.ts` checks both. Its primary stays ink, warm rather than a brand hue.
- Both the ten-week and month views use `#EBEDEC` for empty dates. Recorded dates use
  `#ACD6AB` in Light or `#ACDFC6` in Dark and Paper. Future dates and padding outside the month
  are dimmed. Selection adds an outline. Hover or keyboard focus reveals the date and count
  below the month controls. With `prefers-contrast: more`, recorded days also get a 1px
  inner border (`#306B3D` in Light, `#288460` otherwise). Sorting the feed keeps the creation-day counts and date filter intact.
- `default.css` defines the Light and Dark overrides, the package's text fonts, and the wordmark's serif.
  Sidebar, selected rows, composer focus, inline memo tags and calendar states have dedicated roles, with
  semantic fallbacks for forced colors. The `memos-panel` utility in `index.css` uses the same
  surface and edge tokens across notes, the editor and settings.

See the [desktop design and palette](../../../.agents/skills/cat-two-ui-development/references/desktop-visual-design.md)
for design references, swatches and contrast checks.

There is no `.dark` or `.light` class; `color-scheme` comes from the theme rule, and the memo editor
follows it.

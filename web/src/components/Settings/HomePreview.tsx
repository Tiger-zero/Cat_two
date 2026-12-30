import { cn } from "@/lib/utils";
import type { Appearance } from "@/utils/theme";

// Use the real theme tokens inside each miniature, even when the surrounding dialog changes theme.
export default function HomePreview({
  theme,
  wallpaper = false,
  split = false,
}: {
  theme: Appearance;
  wallpaper?: boolean;
  split?: boolean;
}) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 166 86"
      data-theme={theme}
      className={cn("absolute inset-0 size-full", !wallpaper && "bg-mu-canvas", split && "[clip-path:inset(0_0_0_50%)]")}
    >
      <rect x="14" y="6" width="44" height="74" rx="4" fill="var(--mu-canvas)" fillOpacity={wallpaper ? 0.87 : 1} />
      <circle cx="21" cy="16" r="3" fill="var(--mu-primary)" />
      <g stroke="var(--mu-text-secondary)" strokeWidth="3" strokeLinecap="round" opacity="0.82">
        <path d="M28 16h16M67 16h25" />
      </g>
      <g fill="none" strokeWidth="4" strokeDasharray="4 2">
        <path d="M18 28h34M18 34h34M18 40h34M18 46h34" stroke="var(--mu-text)" opacity="0.13" />
        <path d="M18 28h10M30 34h10M42 40h10M24 46h4M48 46h4" stroke="var(--mu-primary)" opacity="0.65" />
      </g>
      <g fill="var(--mu-surface)" stroke="var(--mu-line)">
        <rect x="66" y="23" width="80" height="12" rx="3" />
        <rect x="66" y="39" width="80" height="15" rx="3" />
        <rect x="66" y="58" width="80" height="15" rx="3" />
      </g>
      <path
        d="M18 55h28M18 62h28M18 69h19M73 45h32M73 49h47M73 64h24M73 68h47"
        stroke="var(--mu-text-secondary)"
        strokeWidth="2"
        opacity="0.5"
      />
      <rect x="123" y="27" width="17" height="4" rx="2" fill="var(--mu-primary)" opacity="0.78" />
    </svg>
  );
}

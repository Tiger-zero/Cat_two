import { useEffect, useState } from "react";

interface LoginWallpaper {
  imageUrl: string;
  title: string;
  copyright: string;
  nextRefreshAt: string;
}

const RETRY_DELAY = 60_000;
const ROTATION_INTERVAL = 8 * 60 * 60_000;

export function useLoginWallpaper(enabled: boolean) {
  const [wallpaper, setWallpaper] = useState<LoginWallpaper | null>(null);
  useEffect(() => {
    setWallpaper(null);
    if (!enabled) return;

    const controller = new AbortController();
    let timer: number;
    let due = 0;
    let loading = false;
    let disabled = false;
    let displayedUrl: string | undefined;
    async function refresh() {
      if (loading || disabled || controller.signal.aborted) return;
      loading = true;
      window.clearTimeout(timer);
      let delay = RETRY_DELAY;
      try {
        const response = await fetch("/auth/wallpaper", { signal: controller.signal, cache: "no-store", credentials: "omit" });
        if (response.status === 404) {
          // The administrator may have turned the wallpaper off since the last rotation.
          disabled = true;
          displayedUrl = undefined;
          if (!controller.signal.aborted) setWallpaper(null);
          return;
        }
        if (!response.ok) return;
        const next: LoginWallpaper = await response.json();
        if (!next.imageUrl?.startsWith("/auth/wallpaper/image?")) return;
        if (next.imageUrl !== displayedUrl) {
          const image = new Image();
          image.src = next.imageUrl;
          await image.decode();
        }
        if (controller.signal.aborted) return;
        displayedUrl = next.imageUrl;
        setWallpaper(next);
        const remaining = Date.parse(next.nextRefreshAt) - Date.now();
        if (remaining > 0) delay = Math.min(remaining, ROTATION_INTERVAL);
      } catch {
        // Keep the last loaded image during a temporary network or decode failure.
      } finally {
        loading = false;
        if (!controller.signal.aborted && !disabled) {
          due = Date.now() + delay;
          timer = window.setTimeout(refresh, delay);
        }
      }
    }
    const checkOnReturn = () => {
      if (document.visibilityState === "visible" && Date.now() >= due) void refresh();
    };
    void refresh();
    document.addEventListener("visibilitychange", checkOnReturn);
    window.addEventListener("online", refresh);
    return () => {
      controller.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", checkOnReturn);
      window.removeEventListener("online", refresh);
    };
  }, [enabled]);
  return enabled ? wallpaper : null;
}

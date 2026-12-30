import { useEffect, useLayoutEffect } from "react";
import { useAuth } from "@/contexts/AuthContext";
import { useDevicePreferences } from "@/hooks/useDevicePreferences";
import { useUpdateUserGeneralSetting } from "@/hooks/useUserQueries";
import { handleError } from "@/lib/error";
import { showErrorToast } from "@/lib/toast";
import { getAppliedTheme, getInitialTheme, getThemeWithFallback, loadTheme, resolveTheme, setupSystemThemeListener } from "@/utils/theme";

// The palette is global. Keep a single sequence across the sidebar, menu and settings, even if a picker unmounts during a save.
let pending: { account: string; confirmed: string; revision: number } | undefined;

export function useChangeTheme() {
  const { currentUser, refetchSettings, isUserSettingsInitialized } = useAuth();
  const account = currentUser?.name;
  const { mutateAsync, isPending } = useUpdateUserGeneralSetting(account, "theme");

  const ready = !account || isUserSettingsInitialized;
  const changeTheme = async (theme: string) => {
    if (!ready) return;
    const stored = getInitialTheme();
    const applied = getAppliedTheme();
    // Storage is shared between tabs, but each tab applies the palette to its own document.
    if (stored === theme && applied === resolveTheme(theme)) return;
    const previous = applied === resolveTheme(stored) ? stored : applied;
    loadTheme(theme);
    if (!account) return;

    const sequence = pending?.account === account ? pending : { account, confirmed: previous, revision: 0 };
    pending = sequence;
    const revision = ++sequence.revision;
    const isLatest = () => pending === sequence && sequence.revision === revision;
    try {
      // React Query serializes these writes per account. Only the last choice should refresh or restore the UI.
      await mutateAsync({ generalSetting: { theme }, updateMask: ["theme"] });
      sequence.confirmed = theme;
    } catch (error) {
      if (!isLatest()) return;
      const current = getInitialTheme();
      if (current === theme) loadTheme(sequence.confirmed);
      else if (getAppliedTheme() !== resolveTheme(current)) loadTheme(current);
      handleError(error, showErrorToast);
    }
    if (!isLatest()) return;
    try {
      await refetchSettings();
    } catch (error) {
      handleError(error, showErrorToast);
    } finally {
      if (isLatest()) pending = undefined;
    }
  };

  return { changeTheme, isPending, ready };
}

export const useUserTheme = () => {
  const { currentUser, userGeneralSetting } = useAuth();
  const { fontSize } = useDevicePreferences();

  useLayoutEffect(() => {
    const { style } = document.documentElement;
    style.setProperty("--memos-note-font-size", `${fontSize}px`);
    return () => {
      style.removeProperty("--memos-note-font-size");
    };
  }, [fontSize]);

  useEffect(() => {
    if (pending && pending.account !== currentUser?.name) pending = undefined;
    if (!userGeneralSetting || pending) return;
    const theme = getThemeWithFallback(userGeneralSetting.theme);
    if (theme !== getInitialTheme() || getAppliedTheme() !== resolveTheme(theme)) loadTheme(theme);
  }, [currentUser?.name, userGeneralSetting?.theme]);

  // The stored choice can be ahead of a signed-in refresh or only exist in this browser.
  useEffect(() => {
    return setupSystemThemeListener(() => {
      if (getInitialTheme() === "system") loadTheme("system");
    });
  }, []);
};

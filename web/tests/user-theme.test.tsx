import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { useChangeTheme, useUserTheme } from "@/hooks/useUserTheme";
import { loadTheme } from "@/utils/theme";

const account = vi.hoisted(() => ({
  currentUser: undefined as { name: string } | undefined,
  userGeneralSetting: undefined as { theme: string } | undefined,
  isUserSettingsInitialized: true,
  refetchSettings: vi.fn(),
  save: vi.fn(),
}));
vi.mock("@/contexts/AuthContext", () => ({ useAuth: () => account }));
vi.mock("@/hooks/useUserQueries", () => ({ useUpdateUserGeneralSetting: () => ({ mutateAsync: account.save }) }));

describe("theme preferences", () => {
  afterEach(() => {
    account.currentUser = undefined;
    account.userGeneralSetting = undefined;
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it("uses the newest choice during an account refresh and follows the system while saving", async () => {
    const saved = Promise.withResolvers<void>();
    account.currentUser = { name: "users/alice" };
    account.userGeneralSetting = { theme: "paper" };
    account.save.mockReturnValueOnce(saved.promise);
    let dark = false;
    const changes = new EventTarget();
    vi.stubGlobal("matchMedia", () => ({
      get matches() {
        return dark;
      },
      addEventListener: changes.addEventListener.bind(changes),
      removeEventListener: changes.removeEventListener.bind(changes),
    }));

    const { result, rerender } = renderHook(() => {
      useUserTheme();
      return useChangeTheme();
    });
    expect(document.documentElement).toHaveAttribute("data-theme", "paper");
    const save = result.current.changeTheme("system");
    account.userGeneralSetting = { theme: "default" };
    rerender();
    dark = true;
    changes.dispatchEvent(new Event("change"));
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    expect(localStorage.getItem("memos-theme")).toBe("system");

    const changed = vi.fn();
    window.addEventListener("memos:theme-change", changed);
    try {
      await act(async () => {
        saved.resolve();
        await save;
      });
      account.userGeneralSetting = { theme: "system" };
      rerender();
      expect(changed).not.toHaveBeenCalled();
    } finally {
      window.removeEventListener("memos:theme-change", changed);
    }
  });

  it.each(["system", "default-dark"])("respects local changes after starting with %s", (initialTheme) => {
    let dark = false;
    const changes = new EventTarget();
    vi.stubGlobal("matchMedia", () => ({
      get matches() {
        return dark;
      },
      addEventListener: changes.addEventListener.bind(changes),
      removeEventListener: changes.removeEventListener.bind(changes),
    }));
    loadTheme(initialTheme);
    renderHook(() => useUserTheme());

    loadTheme("paper");
    dark = true;
    changes.dispatchEvent(new Event("change"));
    expect(document.documentElement).toHaveAttribute("data-theme", "paper");
    expect(localStorage.getItem("memos-theme")).toBe("paper");

    loadTheme("system");
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    dark = false;
    changes.dispatchEvent(new Event("change"));
    expect(document.documentElement).toHaveAttribute("data-theme", "light");
    expect(localStorage.getItem("memos-theme")).toBe("system");
  });
});

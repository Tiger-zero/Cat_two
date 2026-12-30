import { act, fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { DEVICE_PREFERENCES_KEY, updateDevicePreferences } from "@/hooks/useDevicePreferences";
import { User_Role } from "@/types/proto/api/user_service_pb";

const mocks = vi.hoisted(() => ({
  mutate: vi.fn(),
  refetchSettings: vi.fn(),
  currentUser: { name: "users/alice", role: 0 },
}));

vi.mock("@/contexts/AuthContext", () => ({
  useAuth: () => ({
    currentUser: mocks.currentUser,
    userGeneralSetting: {
      locale: "en",
      theme: "system",
      saveMediaMetadata: false,
    },
    refetchSettings: mocks.refetchSettings,
  }),
}));

vi.mock("@/hooks/useUserQueries", () => ({
  useUpdateUserGeneralSetting: () => ({ mutate: mocks.mutate, isPending: false }),
}));

vi.mock("@/components/Settings/HomeWallpaperSetting", () => ({ default: () => <li>Home wallpaper</li> }));
vi.mock("@/components/Settings/LoginWallpaperSetting", () => ({ default: () => <li>Sign-in wallpaper</li> }));

vi.mock("@/utils/i18n", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/i18n")>()),
  loadLocale: vi.fn(),
  useTranslate: () => (key: string) => key,
}));

vi.mock("@/utils/theme", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/theme")>()),
  loadTheme: vi.fn(),
}));

import PreferencesSection from "@/components/Settings/PreferencesSection";

describe("PreferencesSection", () => {
  beforeEach(() => {
    mocks.mutate.mockReset();
    mocks.currentUser.role = User_Role.USER;
    localStorage.clear();
  });

  it("includes personal wallpaper controls for every account and the sign-in setting for administrators", () => {
    const { rerender } = render(<PreferencesSection />);
    const wallpapers = screen.getByRole("list", { name: "setting.preference.wallpaper.settings" });
    expect(wallpapers).toHaveTextContent("Home wallpaper");
    expect(wallpapers).not.toHaveTextContent("Sign-in wallpaper");
    mocks.currentUser.role = User_Role.ADMIN;
    rerender(<PreferencesSection />);
    expect(wallpapers).toHaveTextContent("Sign-in wallpaper");
  });

  it("updates the account setting with the save_media_metadata field mask", () => {
    render(<PreferencesSection />);

    fireEvent.click(screen.getByRole("switch", { name: "setting.preference.save-media-metadata" }));

    expect(mocks.mutate).toHaveBeenCalledOnce();
    expect(mocks.mutate.mock.calls[0][0]).toEqual({
      generalSetting: { saveMediaMetadata: true },
      updateMask: ["save_media_metadata"],
    });
  });

  it("toggles device preferences in this browser without touching the account setting", () => {
    render(<PreferencesSection />);

    fireEvent.click(screen.getByRole("switch", { name: "memo.link-preview" }));
    fireEvent.click(screen.getByRole("switch", { name: "setting.preference.double-click-edit" }));

    fireEvent.click(screen.getByRole("switch", { name: "setting.preference.memo-history" }));
    fireEvent.click(screen.getByRole("switch", { name: "setting.preference.related-memos" }));
    expect(JSON.parse(localStorage.getItem(DEVICE_PREFERENCES_KEY) ?? "null")).toEqual({
      fontSize: 16,
      linkPreview: false,
      doubleClickEdit: false,
      memoHistory: false,
      relatedMemos: false,
    });
    expect(mocks.mutate).not.toHaveBeenCalled();

    act(() => updateDevicePreferences({ linkPreview: true }));
    expect(screen.getByRole("switch", { name: "memo.link-preview" })).toBeChecked();
  });
});

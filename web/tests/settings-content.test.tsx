import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import SettingsContent from "@/components/Settings/SettingsContent";
import { User_Role } from "@/types/proto/api/user_service_pb";

const user = vi.hoisted(() => ({ role: 0 }));
vi.mock("@/hooks/useCurrentUser", () => ({ default: () => user }));
vi.mock("@/utils/i18n", () => ({ useTranslate: () => (key: string) => key }));
vi.mock("@/components/Settings/MyAccountSection", () => ({ default: () => <p>Account</p> }));
vi.mock("@/components/Settings/PreferencesSection", () => ({ default: () => <p>Preferences</p> }));
vi.mock("@/components/Settings/MCPConnectionSection", () => ({ default: () => <p>Connections</p> }));
vi.mock("@/components/Settings/StorageSection", () => ({ default: () => <p>Storage</p> }));

function openSettings(width: number, initialSection: string | null = null, role = User_Role.ADMIN) {
  user.role = role;
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: width >= Number(query.match(/(\d+)px/)?.[1]),
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }));
  return render(<SettingsContent initialSection={initialSection} />);
}

describe("settings panes", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("keeps the full navigation at 700px and resets only the detail scroll when switching sections", () => {
    openSettings(700, "resource-stats");
    const nav = screen.getByRole("navigation");
    expect(within(nav).getAllByRole("button")).toHaveLength(11);
    expect(screen.getByText("Storage")).toBeVisible();
    nav.scrollTop = 64;
    screen.getByRole("region").scrollTop = 80;
    fireEvent.click(within(nav).getByText("setting.preference.label"));
    expect(screen.getByRole("region").scrollTop).toBe(0);
    expect(nav.scrollTop).toBe(64);
    expect(screen.queryByRole("button", { name: "setting.back-to-list" })).toBeNull();
  });

  it("opens the directory first on narrow screens, then moves focus into and back from the section", () => {
    openSettings(699);
    expect(screen.queryByRole("region")).toBeNull();
    const preferences = screen.getByRole("button", { name: "setting.preference.label" });
    fireEvent.click(preferences);
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.getByText("Preferences")).toBeVisible();
    const back = screen.getByRole("button", { name: "setting.back-to-list" });
    expect(back).toHaveFocus();
    fireEvent.click(back);
    expect(screen.queryByRole("region")).toBeNull();
    expect(preferences).toHaveFocus();
  });

  it("opens a narrow legacy link directly without losing its return entry", () => {
    openSettings(390, "access-token");
    expect(screen.getByText("Connections")).toBeVisible();
    expect(screen.queryByRole("navigation")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "setting.back-to-list" }));
    expect(screen.getByRole("button", { name: "setting.mcp-connection.label" })).toHaveFocus();
  });

  it("keeps administrator sections out of both the directory and linked content for other roles", () => {
    openSettings(800, "storage", User_Role.USER);
    expect(screen.getByText("Account")).toBeVisible();
    expect(screen.queryByText("Storage")).toBeNull();
    expect(within(screen.getByRole("navigation")).getAllByRole("button")).toHaveLength(6);
  });
});

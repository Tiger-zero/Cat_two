import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import InstanceSection from "@/components/Settings/InstanceSection";
import LoginWallpaperSetting from "@/components/Settings/LoginWallpaperSetting";
import MyAccountSection from "@/components/Settings/MyAccountSection";
import { SettingList } from "@/components/Settings/SettingList";
import { InstanceSetting_Key } from "@/types/proto/api/instance_service_pb";
import { type User, User_Role, UserSchema } from "@/types/proto/api/user_service_pb";

const instance = vi.hoisted(() => ({
  generalSetting: {
    additionalScript: "legacy script source",
    customProfile: undefined,
    disallowChangeNickname: true,
    disallowChangeUsername: false,
    disallowPasswordAuth: false,
    disallowUserRegistration: true,
    weekStartDayOffset: 0,
  },
  fetchSetting: vi.fn(),
  updateSetting: vi.fn(),
}));
const account = vi.hoisted(() => ({ user: undefined as User | undefined, update: vi.fn() }));

vi.mock("@/contexts/InstanceContext", () => ({
  useInstance: () => instance,
}));

vi.mock("@/hooks/useTwoFactor", () => ({ useTwoFactorStatus: () => ({ data: { enabled: false } }) }));
vi.mock("@/hooks/useCurrentUser", () => ({ default: () => account.user }));
vi.mock("@/hooks/useUserQueries", () => ({ useUpdateUser: () => ({ mutateAsync: account.update, reset: vi.fn() }) }));

vi.mock("@/components/Settings/UserStatsSection", () => ({ default: () => null }));
vi.mock("@/components/Settings/TwoFactorSection", () => ({ default: () => null }));
vi.mock("@/components/UpdateAccountDialog", () => ({ default: () => null }));
vi.mock("@/components/UpdateCustomizedProfileDialog", () => ({ default: () => null }));

vi.mock("@/utils/i18n", () => ({
  useTranslate: () => (key: string) => key,
}));

describe("<InstanceSection> access setting", () => {
  beforeEach(() => {
    account.user = create(UserSchema, { name: "users/admin", displayName: "Administrator", role: User_Role.ADMIN });
    account.update.mockReset().mockResolvedValue(undefined);
    instance.fetchSetting.mockReset().mockResolvedValue(undefined);
    instance.updateSetting.mockReset().mockResolvedValue(undefined);
  });

  it("opens the existing password dialog for the signed-in administrator", async () => {
    render(<InstanceSection />);

    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "setting.account.change-password" }));

    const dialog = within(await screen.findByRole("dialog", { name: "setting.account.change-password (Administrator)" }));
    fireEvent.change(dialog.getByLabelText("two-factor.current-password"), { target: { value: "old-password" } });
    fireEvent.change(dialog.getByPlaceholderText("auth.new-password"), { target: { value: "replacement-password" } });
    fireEvent.change(dialog.getByPlaceholderText("auth.repeat-new-password"), { target: { value: "replacement-password" } });
    fireEvent.click(dialog.getByRole("button", { name: "common.save" }));

    await waitFor(() =>
      expect(account.update).toHaveBeenCalledWith({
        user: { name: "users/admin", password: "replacement-password" },
        updateMask: ["password"],
        currentPassword: "old-password",
        otpCode: "",
      }),
    );
    expect(instance.updateSetting).not.toHaveBeenCalled();
  });

  it("keeps the only account editable without offering an account deletion action", () => {
    render(<MyAccountSection />);
    expect(screen.getByRole("button", { name: "common.edit" })).toBeVisible();
    expect(screen.getByRole("button", { name: "setting.account.change-password" })).toBeVisible();
    expect(screen.queryByRole("button", { name: /delete/i })).not.toBeInTheDocument();
  });

  it("omits the administrator password entry for a regular account", () => {
    account.user = create(UserSchema, { name: "users/member", role: User_Role.USER });
    render(<InstanceSection />);

    expect(screen.queryByRole("button", { name: "setting.account.change-password" })).not.toBeInTheDocument();
  });

  it("leaves general settings editable without altering the retired access fields", async () => {
    render(<InstanceSection />);

    const save = screen.getByRole("button", { name: "common.save" });
    expect(save).toBeDisabled();
    fireEvent.click(screen.getByRole("combobox"));
    const monday = await screen.findByRole("option", { name: "setting.instance.monday" });
    fireEvent.pointerDown(monday, { pointerType: "mouse" });
    fireEvent.click(monday);
    expect(save).toBeEnabled();
    fireEvent.click(save);

    await waitFor(() => expect(instance.updateSetting).toHaveBeenCalledTimes(1));
    const setting = instance.updateSetting.mock.calls[0][0];
    expect(setting.name).toBe("instance/settings/GENERAL");
    expect(setting.value.case).toBe("generalSetting");
    expect(setting.value.value.weekStartDayOffset).toBe(1);
    expect(instance.updateSetting.mock.calls[0][1]).toEqual(["general_setting.week_start_day_offset"]);
    expect(instance.fetchSetting).toHaveBeenCalledWith(InstanceSetting_Key.GENERAL);
  });

  it("disables the default sign-in wallpaper without overwriting other general settings", async () => {
    render(
      <SettingList>
        <LoginWallpaperSetting />
      </SettingList>,
    );
    const toggle = screen.getByRole("switch", { name: "setting.preference.login-wallpaper" });
    expect(toggle).toBeChecked();
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(instance.updateSetting).toHaveBeenCalledWith(
        expect.objectContaining({
          name: "instance/settings/GENERAL",
          value: { case: "generalSetting", value: expect.objectContaining({ disableLoginWallpaper: true }) },
        }),
        ["general_setting.disable_login_wallpaper"],
      ),
    );
  });

  it("groups calendar settings and their save button before administrator access", () => {
    render(<InstanceSection />);

    const groupHeadings = screen.getAllByRole("heading", { level: 2 });
    expect(groupHeadings.map((heading) => heading.textContent)).toEqual(["common.basic", "setting.instance.access-title"]);

    const weekStartDay = screen.getByText("setting.instance.week-start-day");
    const accessHeading = screen.getByRole("heading", { level: 2, name: "setting.instance.access-title" });
    expect(weekStartDay.compareDocumentPosition(accessHeading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const save = screen.getByRole("button", { name: "common.save" });
    expect(save.compareDocumentPosition(accessHeading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });
});

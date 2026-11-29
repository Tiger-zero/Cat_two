import { Button } from "@usememos/ui";
import { KeyRoundIcon, PenLineIcon } from "lucide-react";
import useCurrentUser from "@/hooks/useCurrentUser";
import { useDialog } from "@/hooks/useDialog";
import { useTranslate } from "@/utils/i18n";
import ChangeMemberPasswordDialog from "../ChangeMemberPasswordDialog";
import UpdateAccountDialog from "../UpdateAccountDialog";
import UserAvatar from "../UserAvatar";
import SettingGroup from "./SettingGroup";
import SettingSection from "./SettingSection";
import TwoFactorSection from "./TwoFactorSection";
import UserStatsSection from "./UserStatsSection";

const MyAccountSection = () => {
  const t = useTranslate();
  const user = useCurrentUser();
  const accountDialog = useDialog();
  const passwordDialog = useDialog();

  return (
    <SettingSection title={t("setting.my-account.label")}>
      <SettingGroup title={t("setting.account.title")}>
        <div className="w-full flex flex-row flex-wrap justify-start items-center gap-3">
          <UserAvatar className="shrink-0 w-12 h-12" avatarUrl={user?.avatarUrl} name={user?.displayName || user?.username} />
          <div className="flex-1 min-w-40 flex flex-col justify-center items-start gap-1">
            <div className="w-full">
              <span className="mu-label">{user?.displayName}</span>
              <span className="ml-2 mu-body text-mu-text-secondary">@{user?.username}</span>
            </div>
            {user?.description && <p className="w-full mu-body text-mu-text-secondary truncate">{user?.description}</p>}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <Button variant="neutral" onClick={accountDialog.open} icon={<PenLineIcon />}>
              {t("common.edit")}
            </Button>
            <Button variant="neutral" onClick={passwordDialog.open} icon={<KeyRoundIcon />}>
              {t("setting.account.change-password")}
            </Button>
          </div>
        </div>
      </SettingGroup>

      <UserStatsSection />

      <TwoFactorSection />

      {/* Update Account Dialog */}
      <UpdateAccountDialog open={accountDialog.isOpen} onOpenChange={accountDialog.setOpen} />

      {/* Change Password Dialog */}
      <ChangeMemberPasswordDialog open={passwordDialog.isOpen} onOpenChange={passwordDialog.setOpen} user={user} />
    </SettingSection>
  );
};

export default MyAccountSection;

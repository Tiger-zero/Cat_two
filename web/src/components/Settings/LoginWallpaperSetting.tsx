import { create } from "@bufbuild/protobuf";
import { Switch } from "@usememos/ui";
import { useState } from "react";
import { useInstance } from "@/contexts/InstanceContext";
import { InstanceSetting_Key, InstanceSettingSchema } from "@/types/proto/api/instance_service_pb";
import { useTranslate } from "@/utils/i18n";
import { SettingListItem } from "./SettingList";
import useInstanceSettingUpdater, { buildInstanceSettingName } from "./useInstanceSettingUpdater";

export default function LoginWallpaperSetting() {
  const t = useTranslate();
  const { generalSetting } = useInstance();
  const save = useInstanceSettingUpdater();
  const [saving, setSaving] = useState(false);

  const onChange = async (enabled: boolean) => {
    setSaving(true);
    try {
      await save({
        key: InstanceSetting_Key.GENERAL,
        setting: create(InstanceSettingSchema, {
          name: buildInstanceSettingName(InstanceSetting_Key.GENERAL),
          value: { case: "generalSetting", value: { disableLoginWallpaper: !enabled } },
        }),
        updatePaths: ["general_setting.disable_login_wallpaper"],
        errorContext: "Update sign-in wallpaper",
      });
    } finally {
      setSaving(false);
    }
  };

  return (
    <SettingListItem label={t("setting.preference.login-wallpaper")} description={t("setting.preference.login-wallpaper-description")}>
      <Switch
        aria-label={t("setting.preference.login-wallpaper")}
        checked={!generalSetting.disableLoginWallpaper}
        disabled={saving}
        onCheckedChange={onChange}
      />
    </SettingListItem>
  );
}

import { create } from "@bufbuild/protobuf";
import { Switch } from "@usememos/ui";
import ReviewRuleDialog from "@/components/ReviewRuleDialog";
import { useAuth } from "@/contexts/AuthContext";
import { updateDevicePreferences, useDevicePreferences } from "@/hooks/useDevicePreferences";
import { useUpdateUserGeneralSetting } from "@/hooks/useUserQueries";
import { DEFAULT_LOCALE } from "@/i18n";
import { User_Role, UserSetting_GeneralSetting, UserSetting_GeneralSettingSchema } from "@/types/proto/api/user_service_pb";
import { findNearestMatchedLanguage, useTranslate } from "@/utils/i18n";
import LocaleSelect from "../LocaleSelect";
import HomeWallpaperSetting from "./HomeWallpaperSetting";
import LoginWallpaperSetting from "./LoginWallpaperSetting";
import SettingGroup from "./SettingGroup";
import { SettingList, SettingListItem } from "./SettingList";
import SettingSection from "./SettingSection";
import ThemePreviewSelector from "./ThemePreviewSelector";

const deviceOptions = [
  ["linkPreview", "memo.link-preview", "setting.preference.link-preview-description"],
  ["doubleClickEdit", "setting.preference.double-click-edit", "setting.preference.double-click-edit-description"],
  ["memoHistory", "setting.preference.memo-history", "setting.preference.memo-history-description"],
  ["relatedMemos", "setting.preference.related-memos", "setting.preference.related-memos-description"],
] as const;

const PreferencesSection = () => {
  const t = useTranslate();
  const { currentUser, userGeneralSetting: generalSetting, refetchSettings } = useAuth();
  const { mutate: updateUserGeneralSetting, isPending: isUpdatingGeneralSetting } = useUpdateUserGeneralSetting(currentUser?.name);
  const devicePreferences = useDevicePreferences();

  const handleLocaleSelectChange = (locale: Locale) => {
    updateUserGeneralSetting(
      { generalSetting: { locale }, updateMask: ["locale"] },
      {
        onSuccess: () => {
          refetchSettings();
        },
      },
    );
  };

  const handleSaveMediaMetadataChange = (saveMediaMetadata: boolean) => {
    updateUserGeneralSetting(
      { generalSetting: { saveMediaMetadata }, updateMask: ["save_media_metadata"] },
      {
        onSuccess: async () => {
          await refetchSettings();
        },
      },
    );
  };

  // Provide default values if setting is not loaded yet
  const setting: UserSetting_GeneralSetting =
    generalSetting ||
    create(UserSetting_GeneralSettingSchema, {
      locale: DEFAULT_LOCALE,
      theme: "system",
      saveMediaMetadata: false,
    });

  return (
    <SettingSection title={t("setting.preference.label")}>
      <SettingGroup title={t("setting.preference.appearance-title")}>
        <SettingList>
          <SettingListItem label={t("setting.preference.language")} description={t("setting.preference.language-description")}>
            <LocaleSelect
              className="w-[154px] max-w-full"
              value={findNearestMatchedLanguage(setting.locale)}
              onChange={handleLocaleSelectChange}
            />
          </SettingListItem>

          <ThemePreviewSelector />
        </SettingList>
      </SettingGroup>

      <SettingGroup title={t("setting.preference.wallpaper.settings")}>
        <SettingList>
          <HomeWallpaperSetting />
          {currentUser?.role === User_Role.ADMIN && <LoginWallpaperSetting />}
        </SettingList>
      </SettingGroup>

      <SettingGroup title={t("setting.preference.uploads-privacy-title")}>
        <SettingList>
          <SettingListItem
            label={t("setting.preference.save-media-metadata")}
            description={t("setting.preference.save-media-metadata-description")}
          >
            <Switch
              aria-label={t("setting.preference.save-media-metadata")}
              checked={setting.saveMediaMetadata}
              disabled={isUpdatingGeneralSetting}
              onCheckedChange={handleSaveMediaMetadataChange}
            />
          </SettingListItem>
        </SettingList>
      </SettingGroup>

      <SettingGroup>
        <SettingList aria-label={t("daily-review.title")}>
          <SettingListItem label={t("daily-review.title")} description={t("review-rule.description")}>
            <ReviewRuleDialog />
          </SettingListItem>
        </SettingList>
      </SettingGroup>

      <SettingGroup title={t("setting.preference.device-title")} description={t("setting.preference.device-description")}>
        <SettingList>
          {deviceOptions.map(([key, label, description]) => (
            <SettingListItem key={key} label={t(label)} description={t(description)}>
              <Switch
                aria-label={t(label)}
                checked={devicePreferences[key]}
                onCheckedChange={(checked) => updateDevicePreferences({ [key]: checked })}
              />
            </SettingListItem>
          ))}
        </SettingList>
      </SettingGroup>
    </SettingSection>
  );
};

export default PreferencesSection;

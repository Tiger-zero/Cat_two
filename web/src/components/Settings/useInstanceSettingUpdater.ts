import { useCallback } from "react";
import { useInstance } from "@/contexts/InstanceContext";
import { handleError } from "@/lib/error";
import { showErrorToast, toast } from "@/lib/toast";
import { InstanceSetting, InstanceSetting_Key } from "@/types/proto/api/instance_service_pb";
import { useTranslate } from "@/utils/i18n";

interface SaveInstanceSettingOptions {
  key: InstanceSetting_Key;
  setting: InstanceSetting;
  errorContext: string;
  updatePaths?: string[];
  showSuccessToast?: boolean;
}

export const buildInstanceSettingName = (key: InstanceSetting_Key) => `instance/settings/${InstanceSetting_Key[key]}`;

const useInstanceSettingUpdater = () => {
  const t = useTranslate();
  const { updateSetting, fetchSetting } = useInstance();

  return useCallback(
    async ({ key, setting, errorContext, updatePaths, showSuccessToast = true }: SaveInstanceSettingOptions) => {
      try {
        await updateSetting(setting, updatePaths);
        // ACCESS is updated in the React Query cache from the mutation response.
        // Refetching it here would duplicate the request after every save.
        if (key !== InstanceSetting_Key.ACCESS) {
          await fetchSetting(key);
        }
        if (showSuccessToast) {
          toast.add({ title: t("message.update-succeed"), type: "success" });
        }
        return true;
      } catch (error: unknown) {
        await handleError(error, showErrorToast, { context: errorContext });
        return false;
      }
    },
    [fetchSetting, t, updateSetting],
  );
};

export default useInstanceSettingUpdater;

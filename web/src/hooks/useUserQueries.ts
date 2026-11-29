import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { userServiceClient } from "@/connect";
import useCurrentUser from "@/hooks/useCurrentUser";
import { buildUserSettingName } from "@/lib/resource-names";
import { mergeTagCounts } from "@/lib/tag";
import {
  User,
  UserSetting,
  UserSetting_EditorSetting,
  UserSetting_GeneralSetting,
  UserSetting_Key,
  UserSettingSchema,
  UserStats,
} from "@/types/proto/api/user_service_pb";

const OWNER_STATS_STALE_TIME = 1000 * 60 * 2;

// Query keys factory
export const userKeys = {
  all: ["users"] as const,
  details: () => [...userKeys.all, "detail"] as const,
  detail: (name: string) => [...userKeys.details(), name] as const,
  stats: () => [...userKeys.all, "stats"] as const,
  userStats: (name: string, filter?: string) =>
    filter ? ([...userKeys.stats(), name, filter] as const) : ([...userKeys.stats(), name] as const),
  currentUser: () => [...userKeys.all, "current"] as const,
};

const userStatsQueryOptions = (name?: string, filter?: string) => ({
  queryKey: name ? userKeys.userStats(name, filter) : userKeys.stats(),
  queryFn: async () => {
    if (!name) {
      throw new Error("User name is required");
    }
    return userServiceClient.getUserStats(filter ? { name, filter } : { name, activityByDay: true });
  },
  ...(filter ? {} : { staleTime: OWNER_STATS_STALE_TIME }),
});

export function useUserStats(name?: string, options?: { enabled?: boolean; filter?: string }) {
  const enabled = !!name && (options?.enabled ?? true);
  return useQuery({
    ...userStatsQueryOptions(name, options?.filter),
    enabled,
    subscribed: enabled,
  });
}

const selectTagCounts = (data: UserStats) => mergeTagCounts(data.tagCounts);

export function useTagCounts() {
  const currentUser = useCurrentUser();
  return useQuery({
    ...userStatsQueryOptions(currentUser?.name),
    select: selectTagCounts,
    enabled: Boolean(currentUser?.name),
  });
}

export function useUpdateUser() {
  const queryClient = useQueryClient();

  return useMutation({
    gcTime: 0,
    mutationFn: async ({
      user,
      updateMask,
      currentPassword,
      otpCode,
    }: {
      user: Partial<User>;
      updateMask: string[];
      currentPassword?: string;
      otpCode?: string;
    }) => {
      const updatedUser = await userServiceClient.updateUser({
        user: user as User,
        currentPassword,
        otpCode,
        updateMask: create(FieldMaskSchema, { paths: updateMask }),
      });
      return updatedUser;
    },
    onSuccess: (updatedUser) => {
      queryClient.setQueryData(userKeys.detail(updatedUser.name), updatedUser);
      queryClient.invalidateQueries({ queryKey: userKeys.currentUser() });
    },
  });
}

// Hook to fetch user settings
export function useUserSettings(parent?: string) {
  return useQuery({
    queryKey: [...userKeys.all, "settings", parent],
    queryFn: async () => {
      if (!parent) return { settings: [] };
      const { userSettings: settings } = await userServiceClient.listUserSettings({ parent });
      return { settings };
    },
    enabled: !!parent,
  });
}

// Hook to update user setting
export function useUpdateUserSetting() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({ setting, updateMask }: { setting: UserSetting; updateMask: string[] }) => {
      const updatedSetting = await userServiceClient.updateUserSetting({
        userSetting: setting,
        updateMask: create(FieldMaskSchema, { paths: updateMask }),
      });
      return updatedSetting;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [...userKeys.all, "settings"] });
    },
  });
}

// Hook to update user general setting (convenience wrapper)
export function useUpdateUserGeneralSetting(currentUserName?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async ({ generalSetting, updateMask }: { generalSetting: Partial<UserSetting_GeneralSetting>; updateMask: string[] }) => {
      if (!currentUserName) {
        throw new Error("No current user");
      }

      const settingName = buildUserSettingName(currentUserName, UserSetting_Key.GENERAL);
      const userSetting = create(UserSettingSchema, {
        name: settingName,
        value: {
          case: "generalSetting",
          value: generalSetting as UserSetting_GeneralSetting,
        },
      });

      const updatedSetting = await userServiceClient.updateUserSetting({
        userSetting,
        updateMask: create(FieldMaskSchema, { paths: updateMask }),
      });
      return updatedSetting;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [...userKeys.all, "settings"] });
    },
  });
}

// Hook to update the user's EDITOR setting
export function useUpdateUserEditorSetting(currentUserName?: string) {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (editorSetting: UserSetting_EditorSetting) => {
      if (!currentUserName) {
        throw new Error("No current user");
      }

      const userSetting = create(UserSettingSchema, {
        name: buildUserSettingName(currentUserName, UserSetting_Key.EDITOR),
        value: { case: "editorSetting", value: editorSetting },
      });
      return await userServiceClient.updateUserSetting({
        userSetting,
        updateMask: create(FieldMaskSchema, { paths: ["source_mode"] }),
      });
    },
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: [...userKeys.all, "settings"] });
    },
  });
}

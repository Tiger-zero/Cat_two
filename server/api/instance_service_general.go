package api

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/usememos/memos/core/configuration"
	"github.com/usememos/memos/core/instancesetting"
	apipb "github.com/usememos/memos/proto/gen/api"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// Branding, calendar and sign-in preferences share a single SQLite row.
// Merge inside the transaction so concurrent preference changes compose.
func (s *APIService) updateInstanceGeneralSetting(ctx context.Context, request *storepb.InstanceSetting, paths []string) (*apipb.InstanceSetting, error) {
	incoming := request.GetGeneralSetting()
	if incoming == nil {
		return nil, status.Error(codes.InvalidArgument, "general setting is required")
	}
	if len(paths) == 0 && incoming.GetDisallowPasswordAuth() {
		return nil, status.Error(codes.FailedPrecondition, "Cat_two requires password sign-in")
	}

	name := instancesetting.NamePrefix + request.Key.String()
	// Preserve commit order when publishing the new value to the in-memory HTTP handler.
	s.generalSettingMu.Lock()
	defer s.generalSettingMu.Unlock()
	var wallpaperChanged, enabled bool
	_, err := s.Store.RunConfigurationTransaction(ctx, func(ctx context.Context, tx *store.ConfigurationTransaction) (*storepb.InstanceConfigurationState, error) {
		stored, err := tx.GetUncachedInstanceSetting(ctx, &store.FindInstanceSetting{Name: request.Key.String()})
		if err != nil {
			return nil, err
		}
		previous := stored.GetGeneralSetting()
		update := request
		if len(paths) != 0 {
			merged := proto.CloneOf(previous)
			if merged == nil {
				merged = &storepb.InstanceGeneralSetting{}
			}
			for _, path := range paths {
				switch path {
				case "general_setting.disable_login_wallpaper":
					merged.DisableLoginWallpaper = incoming.DisableLoginWallpaper
				case "general_setting.week_start_day_offset":
					merged.WeekStartDayOffset = incoming.WeekStartDayOffset
				case "general_setting.custom_profile":
					merged.CustomProfile = incoming.CustomProfile
				default:
					return nil, status.Errorf(codes.InvalidArgument, "unsupported general setting update path: %s", path)
				}
			}
			update = &storepb.InstanceSetting{Key: request.Key, Value: &storepb.InstanceSetting_GeneralSetting{GeneralSetting: merged}}
		}
		if err := instancesetting.Validate(update); err != nil {
			return nil, status.Errorf(codes.InvalidArgument, "invalid instance setting: %v", err)
		}
		state := tx.State()
		if configuration.Manages(state, name) {
			if err := guardManagedSettingFields(state, name, stored, update); err != nil {
				return nil, err
			}
		}
		enabled = !update.GetGeneralSetting().GetDisableLoginWallpaper()
		wallpaperChanged = previous.GetDisableLoginWallpaper() != update.GetGeneralSetting().GetDisableLoginWallpaper()
		return nil, tx.UpsertInstanceSetting(ctx, update)
	})
	if err != nil {
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		return nil, status.Errorf(codes.Internal, "failed to update general setting: %v", err)
	}
	if wallpaperChanged && s.LoginWallpaperEnabledChanged != nil {
		s.LoginWallpaperEnabledChanged(enabled)
	}
	return s.getInstanceSettingByName(ctx, name, &instanceSettingCaller{})
}

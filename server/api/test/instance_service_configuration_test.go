package test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/usememos/memos/core/configuration"
	apipb "github.com/usememos/memos/proto/gen/api"
)

// applyConfiguration applies files to the test instance as `memos config apply` would.
func applyConfiguration(ctx context.Context, t *testing.T, ts *TestService, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	desired, err := configuration.Load(dir, configuration.OSResolver())
	require.NoError(t, err)
	plan, _, err := configuration.Apply(ctx, desired, ts.Store, configuration.ApplyMetadata{AppliedBy: "test", Version: "test", Now: time.Unix(1_800_000_000, 0)})
	require.NoError(t, err)
	require.True(t, plan.Valid(), plan.Message.Errors)
}

func requireManaged(t *testing.T, err error, resource string) map[string]string {
	t.Helper()
	st := status.Convert(err)
	require.Equal(t, codes.FailedPrecondition, st.Code(), "got %v", err)
	for _, detail := range st.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok {
			require.Equal(t, "MANAGED_BY_CONFIGURATION", info.Reason)
			require.Equal(t, "memos.api", info.Domain)
			require.Equal(t, resource, info.Metadata["resource"])
			return info.Metadata
		}
	}
	require.Fail(t, "no ErrorInfo detail", "%v", err)
	return nil
}

func TestConfigurationGuard(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	defer ts.Cleanup()
	admin, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	setFixturePassword(t, ts, admin)
	adminCtx := ts.CreateSessionContext(ctx, admin.ID)
	applyConfiguration(ctx, t, ts, map[string]string{
		"general.json": `{"instanceSettings":[{"name":"instance/settings/GENERAL","generalSetting":{"customProfile":{"title":"Company"}}}],
			"lifecycle":[{"resource":"instance/settings/GENERAL","ignoreChanges":["generalSetting.weekStartDayOffset"]}]}`,
		"users.json": `{"users":[{"name":"users/admin","username":"admin","role":"ADMIN","password":"fixture-old-password"}]}`,
	})

	// Instance settings: a managed change is refused, with the file and the field.
	general := func(title string, weekStart int32) error {
		_, err := ts.Service.UpdateInstanceSetting(adminCtx, &apipb.UpdateInstanceSettingRequest{InstanceSetting: &apipb.InstanceSetting{
			Name: "instance/settings/GENERAL",
			Value: &apipb.InstanceSetting_GeneralSetting_{GeneralSetting: &apipb.InstanceSetting_GeneralSetting{
				CustomProfile:      &apipb.InstanceSetting_GeneralSetting_CustomProfile{Title: title},
				WeekStartDayOffset: weekStart,
			}},
		}})
		return err
	}
	metadata := requireManaged(t, general("Renamed", 0), "instance/settings/GENERAL")
	require.Equal(t, "general.json", metadata["source"])
	require.Equal(t, "generalSetting.customProfile.title", metadata["fields"])
	require.NoError(t, general("Company", 0), "resending the managed values passes")
	require.NoError(t, general("Company", 1), "an ignored field is the API's to change")
	_, err = ts.Service.UpdateInstanceSetting(adminCtx, &apipb.UpdateInstanceSettingRequest{
		InstanceSetting: &apipb.InstanceSetting{
			Name:  "instance/settings/GENERAL",
			Value: &apipb.InstanceSetting_GeneralSetting_{GeneralSetting: &apipb.InstanceSetting_GeneralSetting{DisableLoginWallpaper: true}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"general_setting.disable_login_wallpaper"}},
	})
	require.Equal(t, "generalSetting.disableLoginWallpaper", requireManaged(t, err, "instance/settings/GENERAL")["fields"])

	// Users: username and role are managed; the profile and the password are not.
	update := func(user *apipb.User, paths ...string) error {
		user.Name = "users/admin"
		_, err := ts.Service.UpdateUser(adminCtx, &apipb.UpdateUserRequest{CurrentPassword: fixturePassword, User: user, UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}})
		return err
	}
	require.Equal(t, "role", requireManaged(t, update(&apipb.User{Role: apipb.User_USER}, "role"), "users/admin")["fields"])
	require.NoError(t, update(&apipb.User{DisplayName: "Admin"}, "display_name"))
	require.NoError(t, update(&apipb.User{Password: "changed in the UI"}, "password"), "the password is write-only and never guarded")
	_, err = ts.Service.DeleteUser(adminCtx, &apipb.DeleteUserRequest{Name: "users/admin"})
	requireManaged(t, err, "users/admin")

	// Unmanaged resources are not guarded.
	_, err = ts.Service.UpdateInstanceSetting(adminCtx, &apipb.UpdateInstanceSettingRequest{InstanceSetting: &apipb.InstanceSetting{
		Name:  "instance/settings/TAGS",
		Value: &apipb.InstanceSetting_TagsSetting_{TagsSetting: &apipb.InstanceSetting_TagsSetting{}},
	}})
	require.NoError(t, err)
}

func TestLoginWallpaperSetting(t *testing.T) {
	ctx := context.Background()
	ts := NewTestService(t)
	t.Cleanup(ts.Cleanup)
	const name = "instance/settings/GENERAL"
	const path = "general_setting.disable_login_wallpaper"
	read := func() *apipb.InstanceSetting_GeneralSetting {
		result, err := ts.Service.BatchGetInstanceSettings(ctx, &apipb.BatchGetInstanceSettingsRequest{Names: []string{name}})
		require.NoError(t, err)
		return result.InstanceSettings[0].GetGeneralSetting()
	}
	write := func(ctx context.Context, value *apipb.InstanceSetting_GeneralSetting, paths ...string) error {
		_, err := ts.Service.UpdateInstanceSetting(ctx, &apipb.UpdateInstanceSettingRequest{
			InstanceSetting: &apipb.InstanceSetting{Name: name, Value: &apipb.InstanceSetting_GeneralSetting_{GeneralSetting: value}},
			UpdateMask:      &fieldmaskpb.FieldMask{Paths: paths},
		})
		return err
	}
	require.False(t, read().GetDisableLoginWallpaper(), "enabled even before first-run setup")
	disable := &apipb.InstanceSetting_GeneralSetting{DisableLoginWallpaper: true}
	require.Equal(t, codes.Unauthenticated, status.Code(write(ctx, disable, path)))
	admin, err := ts.CreateHostUser(ctx, "owner")
	require.NoError(t, err)
	user, err := ts.CreateRegularUser(ctx, "viewer")
	require.NoError(t, err)
	require.Equal(t, codes.PermissionDenied, status.Code(write(ts.CreateUserContext(ctx, user.ID), disable, path)))
	adminCtx := ts.CreateUserContext(ctx, admin.ID)
	var changes []bool
	ts.Service.LoginWallpaperEnabledChanged = func(enabled bool) { changes = append(changes, enabled) }
	profile := &apipb.InstanceSetting_GeneralSetting_CustomProfile{Title: "My notes"}
	require.NoError(t, write(adminCtx, &apipb.InstanceSetting_GeneralSetting{CustomProfile: profile, WeekStartDayOffset: 1}))
	require.NoError(t, write(adminCtx, disable, path))
	require.True(t, read().GetDisableLoginWallpaper())
	require.Equal(t, "My notes", read().GetCustomProfile().GetTitle())
	require.EqualValues(t, 1, read().GetWeekStartDayOffset())
	require.NoError(t, write(adminCtx, &apipb.InstanceSetting_GeneralSetting{WeekStartDayOffset: 5}, "general_setting.week_start_day_offset"))
	require.True(t, read().GetDisableLoginWallpaper(), "editing from an older tab preserves the switch")
	require.Equal(t, codes.InvalidArgument, status.Code(write(adminCtx, &apipb.InstanceSetting_GeneralSetting{}, path, "other")))
	require.True(t, read().GetDisableLoginWallpaper(), "an invalid mask writes no fields")
	require.NoError(t, write(adminCtx, &apipb.InstanceSetting_GeneralSetting{}, path))
	require.False(t, read().GetDisableLoginWallpaper())
	require.EqualValues(t, 5, read().GetWeekStartDayOffset())
	require.Equal(t, []bool{false, true}, changes, "notify only committed changes to the switch")
}

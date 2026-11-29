// Package instancesetting holds the rules an instance setting must meet before
// it is stored, whichever path writes it.
//
// Validate checks the complete value as it would be stored. Conveniences of
// one write path, such as the API treating an empty secret as "keep the stored
// one", run before validation, so the rules here never see a partial value.
package instancesetting

import (
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

// Validate reports the first rule the setting breaks, or nil.
func Validate(setting *storepb.InstanceSetting) error {
	if setting == nil {
		return errors.New("instance setting is required")
	}
	switch setting.Key {
	case storepb.InstanceSettingKey_GENERAL:
		general := setting.GetGeneralSetting()
		if general == nil {
			return errors.New("general setting is required")
		}
		if general.WeekStartDayOffset < -1 || general.WeekStartDayOffset > 6 {
			return errors.New("week_start_day_offset must be between -1 and 6")
		}
	case storepb.InstanceSettingKey_STORAGE:
		return errors.New("attachment storage is managed by Cat_two")
	case storepb.InstanceSettingKey_TAGS:
		if setting.GetTagsSetting() == nil {
			return errors.New("tags setting is required")
		}
	case storepb.InstanceSettingKey_NOTIFICATION:
		if setting.GetNotificationSetting() == nil {
			return errors.New("notification setting is required")
		}
		return validateNotificationSetting(setting.GetNotificationSetting())
	case storepb.InstanceSettingKey_ACCESS:
		access := setting.GetAccessSetting()
		if access == nil {
			return errors.New("access setting is required")
		}
		switch access.AccessMode {
		case storepb.InstanceAccessMode_INSTANCE_ACCESS_MODE_PRIVATE, storepb.InstanceAccessMode_INSTANCE_ACCESS_MODE_PUBLIC:
		default:
			return errors.New("access_mode must be PRIVATE or PUBLIC")
		}
	case storepb.InstanceSettingKey_USAGE_LIMITS:
		usageLimits := setting.GetUsageLimitsSetting()
		if usageLimits == nil {
			return errors.New("usage limits setting is required")
		}
		return store.ValidateInstanceUsageLimitsSetting(usageLimits)
	case storepb.InstanceSettingKey_BASIC:
		return errors.New("BASIC holds the instance secret and schema version and cannot be written")
	case storepb.InstanceSettingKey_CONFIGURATION_STATE:
		return errors.New("CONFIGURATION_STATE is the declarative configuration state record and cannot be written")
	default:
		return errors.Errorf("unsupported instance setting key %s", setting.Key)
	}
	return nil
}

// validateNotificationSetting requires enabled email to have a host, a
// positive port, and a from address, and keeps TLS and SSL mutually exclusive.
func validateNotificationSetting(setting *storepb.InstanceNotificationSetting) error {
	email := setting.GetEmail()
	if email == nil || !email.Enabled {
		return nil
	}
	if strings.TrimSpace(email.SmtpHost) == "" || email.SmtpPort <= 0 || strings.TrimSpace(email.FromEmail) == "" {
		return errors.New("enabled notification email requires smtp_host, a positive smtp_port, and from_email")
	}
	if email.UseTls && email.UseSsl {
		return errors.New("notification email cannot enable both use_tls and use_ssl")
	}
	return nil
}

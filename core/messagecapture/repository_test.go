package messagecapture

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/version"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db/sqlite"
)

const testSecret = "instance-key-for-message-capture-tests"

func newTestStore(t *testing.T, dataPath string) *store.Store {
	t.Helper()
	p := &profile.Profile{Data: dataPath, Driver: "sqlite", Version: version.GetCurrentVersion()}
	require.NoError(t, p.Validate())
	driver, err := sqlite.NewDB(p)
	require.NoError(t, err)
	s := store.New(driver, p)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	require.NoError(t, s.InitializeSchema(t.Context()))
	return s
}

func TestNotificationSettingsPreserveChannelFallbackAndSecrets(t *testing.T) {
	ctx := t.Context()
	dataPath := t.TempDir()
	s := newTestStore(t, dataPath)
	r := NewRepository(s, testSecret)
	settingsBefore, err := s.ListInstanceSettings(ctx, &store.FindInstanceSetting{})
	require.NoError(t, err)
	aesKey := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("z", 32)))
	environment := map[string]string{
		"CAT_TWO_TELEGRAM_USER_ID":       " 456 ",
		"CAT_TWO_TELEGRAM_BOT_TOKEN":     "123:previous-secret",
		"CAT_TWO_WECOM_CORP_ID":          "corp",
		"CAT_TWO_WECOM_AGENT_ID":         "42",
		"CAT_TWO_WECOM_USER_ID":          "member",
		"CAT_TWO_WECOM_CALLBACK_TOKEN":   "callback-secret",
		"CAT_TWO_WECOM_ENCODING_AES_KEY": aesKey,
	}
	fallback := FromEnvironment(func(key string) string { return environment[key] })
	initial, err := r.Load(ctx, fallback)
	require.NoError(t, err)
	require.Equal(t, SourceEnvironment, initial.TelegramSource)
	require.Equal(t, SourceEnvironment, initial.WeComSource)
	require.True(t, initial.Telegram.Enabled)
	require.True(t, initial.WeCom.Enabled)

	updated, err := r.Save(ctx, fallback, Update{Telegram: &Telegram{UserID: " 456 "}})
	require.NoError(t, err)
	require.Equal(t, SourceSettings, updated.TelegramSource)
	require.Equal(t, SourceEnvironment, updated.WeComSource)
	require.False(t, updated.Telegram.Enabled)
	require.True(t, updated.Telegram.Configured())
	require.Equal(t, "123:previous-secret", updated.Telegram.BotToken)

	changed := FromEnvironment(func(key string) string {
		if key == "CAT_TWO_WECOM_USER_ID" {
			return "another-member"
		}
		return environment[key]
	})
	updated, err = r.Load(ctx, changed)
	require.NoError(t, err)
	require.Equal(t, "another-member", updated.WeCom.UserID)
	require.False(t, updated.Telegram.Enabled)
	updated, err = r.Save(ctx, changed, Update{WeCom: &WeComUpdate{Enabled: true, CorpID: "corp", AgentID: "42", UserID: "another-member"}})
	require.NoError(t, err)
	require.Equal(t, SourceSettings, updated.WeComSource)
	require.Equal(t, aesKey, updated.WeCom.EncodingAESKey)

	// A new repository reads the values from the same SQLite data directory without environment variables.
	reopenedStore := newTestStore(t, dataPath)
	reopened := NewRepository(reopenedStore, testSecret)
	persisted, err := reopened.Load(ctx, Configuration{})
	require.NoError(t, err)
	require.Equal(t, updated, persisted)
	sealed, err := reopenedStore.GetMessageCaptureSettings(ctx)
	require.NoError(t, err)
	require.NotNil(t, sealed)
	require.NotContains(t, *sealed, "previous-secret")
	require.NotContains(t, *sealed, "callback-secret")
	require.NotContains(t, *sealed, aesKey)
	listed, err := reopenedStore.ListInstanceSettings(ctx, &store.FindInstanceSetting{})
	require.NoError(t, err)
	require.ElementsMatch(t, settingsBefore, listed)

	unreadable, err := NewRepository(reopenedStore, "incorrect-instance-secret").Load(ctx, changed)
	require.NoError(t, err)
	require.Equal(t, Configuration{TelegramSource: SourceUnreadable, WeComSource: SourceUnreadable}, unreadable)
}

func TestConcurrentNotificationAndNetworkSavesKeepEachSetting(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t, t.TempDir())
	first := NewRepository(s, testSecret)
	second := NewRepository(s, testSecret)
	unset, err := first.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{}, unset)

	start := make(chan struct{})
	errs := make(chan error, 2)
	proxyURL := "socks5h://proxy-user:proxy-password@[2001:db8::1]:1080"
	go func() {
		<-start
		_, err := first.Save(ctx, Configuration{}, Update{Telegram: &Telegram{Enabled: true, UserID: "123", BotToken: "456:bot-secret"}})
		errs <- err
	}()
	go func() {
		<-start
		_, err := second.SaveNetwork(ctx, NetworkUpdate{Enabled: true, ProxyURL: &proxyURL})
		errs <- err
	}()
	close(start)
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
	config, err := first.Load(ctx, Configuration{})
	require.NoError(t, err)
	require.True(t, config.Telegram.Enabled)
	require.Equal(t, "456:bot-secret", config.Telegram.BotToken)
	network, err := first.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{Enabled: true, ProxyURL: proxyURL, Source: SourceSettings}, network)

	disabled, err := second.SaveNetwork(ctx, NetworkUpdate{})
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{ProxyURL: proxyURL, Source: SourceSettings}, disabled)
	reenabled, err := second.SaveNetwork(ctx, NetworkUpdate{Enabled: true})
	require.NoError(t, err)
	require.Equal(t, network, reenabled)
	_, err = second.SaveNetwork(ctx, NetworkUpdate{Enabled: true, ProxyURL: new("")})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	stored, err := first.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, network, stored)
	_, err = second.SaveNetwork(ctx, NetworkUpdate{Enabled: false, ProxyURL: new("")})
	require.NoError(t, err)
	cleared, err := first.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{Source: SourceSettings}, cleared)
	_, err = second.SaveNetwork(ctx, NetworkUpdate{Enabled: true})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	sealed, err := s.GetMessageCaptureSettings(ctx)
	require.NoError(t, err)
	require.NotNil(t, sealed)
	require.NotContains(t, *sealed, "proxy-password")
}

func TestWeComCallbackOverridePersistsAndClears(t *testing.T) {
	ctx := t.Context()
	dataPath := t.TempDir()
	r := NewRepository(newTestStore(t, dataPath), testSecret)
	update := WeComUpdate{CorpID: "corp", CallbackToken: "old-token"}
	// A row created without the new field resolves with no override.
	initial, err := r.Save(ctx, Configuration{}, Update{WeCom: &update})
	require.NoError(t, err)
	require.Empty(t, initial.WeCom.CallbackURL)

	update.CallbackURL = new("Notes.Example.com:8443")
	setting, err := r.Save(ctx, Configuration{}, Update{WeCom: &update})
	require.NoError(t, err)
	const canonical = "https://notes.example.com:8443/integrations/wecom"
	require.Equal(t, canonical, setting.WeCom.CallbackURL)

	reopened := NewRepository(newTestStore(t, dataPath), testSecret)
	persisted, err := reopened.Load(ctx, Configuration{})
	require.NoError(t, err)
	require.Equal(t, setting, persisted)

	update.CorpID = "new-corp"
	update.CallbackToken = ""
	update.CallbackURL = nil
	unchanged, err := reopened.Save(ctx, Configuration{}, Update{WeCom: &update})
	require.NoError(t, err)
	require.Equal(t, canonical, unchanged.WeCom.CallbackURL)
	require.Equal(t, "old-token", unchanged.WeCom.CallbackToken)

	update.CallbackURL = new("http://192.168.5.3:5230")
	_, err = reopened.Save(ctx, Configuration{}, Update{WeCom: &update})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	stillSaved, err := reopened.Load(ctx, Configuration{})
	require.NoError(t, err)
	require.Equal(t, unchanged, stillSaved)

	update.CallbackURL = new("")
	cleared, err := reopened.Save(ctx, Configuration{}, Update{WeCom: &update})
	require.NoError(t, err)
	require.Empty(t, cleared.WeCom.CallbackURL)
	require.Equal(t, "new-corp", cleared.WeCom.CorpID)
}

func TestInvalidConfigurationErrorsHideInput(t *testing.T) {
	ctx := t.Context()
	r := NewRepository(newTestStore(t, t.TempDir()), testSecret)
	_, err := r.Save(ctx, Configuration{}, Update{Telegram: &Telegram{Enabled: true, UserID: "123", BotToken: "not-a-token"}})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	require.NotContains(t, err.Error(), "not-a-token")
	_, err = r.Save(ctx, Configuration{}, Update{})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	_, err = r.Save(ctx, Configuration{}, Update{Telegram: &Telegram{}, WeCom: &WeComUpdate{}})
	require.ErrorIs(t, err, ErrInvalidConfiguration)
	for _, invalid := range []string{
		"",
		"socks4://proxy:1080",
		"http://proxy/path",
		"http://proxy?",
		"http://proxy#",
		"http://proxy:",
		"http://proxy:123:456",
		"http://user:proxy-secret@proxy:65536",
		"http://:proxy-secret@proxy",
		"http://[not-an-ip]",
	} {
		_, err := r.SaveNetwork(ctx, NetworkUpdate{Enabled: true, ProxyURL: &invalid})
		require.ErrorIs(t, err, ErrInvalidConfiguration)
		require.NotContains(t, err.Error(), "proxy-secret")
		require.Empty(t, NetworkConfiguration{ProxyURL: invalid}.ProxyAddress())
	}
	require.Equal(t, Configuration{}, FromEnvironment(func(string) string { return "" }))
	partial := FromEnvironment(func(key string) string {
		if key == "CAT_TWO_TELEGRAM_USER_ID" {
			return "42"
		}
		return ""
	})
	require.Equal(t, SourceEnvironment, partial.TelegramSource)
	require.False(t, partial.Telegram.Enabled)
}

func TestInboxCorruptionIsIsolatedAndRepairable(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t, t.TempDir())
	r := NewRepository(s, testSecret)
	fallback := Configuration{Telegram: Telegram{Enabled: true, UserID: "123", BotToken: "123:legacy-env"}, TelegramSource: SourceEnvironment}
	aead, err := r.settingsCipher()
	require.NoError(t, err)
	legacy := legacyVersion + base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, []byte(`{"network":{"enabled":true,"proxyUrl":"http://proxy.internal:3128"},"telegram":{"enabled":true,"userId":"456","botToken":"123:saved-bot"}}`), []byte(settingsKeyPurpose)))
	changed, err := s.CompareAndSwapMessageCaptureSettings(ctx, nil, legacy)
	require.NoError(t, err)
	require.True(t, changed)
	_, err = r.Save(ctx, fallback, Update{WeCom: &WeComUpdate{CorpID: "corp"}})
	require.NoError(t, err)
	previous, err := s.GetMessageCaptureSettings(ctx)
	require.NoError(t, err)
	fields := map[string]string{}
	require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(*previous, settingsVersion)), &fields))
	require.NotContains(t, fields, "legacy")
	require.Len(t, fields, 3)
	fields["network"] = fields["telegram"] // The two sections cannot be interchanged.
	fields["wecom"] = "damaged"
	encoded, err := json.Marshal(fields)
	require.NoError(t, err)
	changed, err = s.CompareAndSwapMessageCaptureSettings(ctx, previous, settingsVersion+string(encoded))
	require.NoError(t, err)
	require.True(t, changed)
	got, err := r.Load(ctx, fallback)
	require.NoError(t, err)
	require.Equal(t, "123:saved-bot", got.Telegram.BotToken)
	require.Equal(t, SourceUnreadable, got.WeComSource)
	net, err := r.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{Source: SourceUnreadable}, net)
	got, err = r.Save(ctx, fallback, Update{WeCom: &WeComUpdate{CorpID: "fixed"}})
	require.NoError(t, err)
	require.Equal(t, "fixed", got.WeCom.CorpID)
	require.Equal(t, SourceSettings, got.WeComSource)
	net, err = r.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, SourceUnreadable, net.Source)
	net, err = r.SaveNetwork(ctx, NetworkUpdate{})
	require.NoError(t, err)
	require.Equal(t, NetworkConfiguration{Source: SourceSettings}, net)
}

func TestDamagedLegacyInboxCanBeReconfiguredOneSettingAtATime(t *testing.T) {
	ctx := t.Context()
	s := newTestStore(t, t.TempDir())
	changed, err := s.CompareAndSwapMessageCaptureSettings(ctx, nil, "v1.truncated")
	require.NoError(t, err)
	require.True(t, changed)
	r := NewRepository(s, testSecret)
	fallback := Configuration{Telegram: Telegram{Enabled: true, UserID: "123", BotToken: "123:env-bot"}, TelegramSource: SourceEnvironment}
	got, err := r.Save(ctx, fallback, Update{Telegram: &Telegram{Enabled: true, UserID: "123", BotToken: "123:new-bot"}})
	require.NoError(t, err)
	require.Equal(t, "123:new-bot", got.Telegram.BotToken)
	require.Equal(t, SourceUnreadable, got.WeComSource)
	net, err := r.LoadNetwork(ctx)
	require.NoError(t, err)
	require.Equal(t, SourceUnreadable, net.Source)
}

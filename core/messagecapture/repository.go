package messagecapture

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/pkg/errors"

	"github.com/usememos/memos/store"
)

const (
	settingsKeyPurpose = "cat-two/message-capture-settings/v1"
	legacyVersion      = "v1."
	settingsVersion    = "v2."
)

type savedConfiguration struct {
	Telegram   *Telegram     `json:"telegram,omitempty"`
	WeCom      *WeCom        `json:"wecom,omitempty"`
	Network    *savedNetwork `json:"network,omitempty"`
	unreadable map[string]bool
}

// field returns the pointer to a nullable section for encoding and decoding.
func (s *savedConfiguration) field(name string) (any, bool) {
	switch name {
	case "telegram":
		return &s.Telegram, s.Telegram != nil
	case "wecom":
		return &s.WeCom, s.WeCom != nil
	default:
		return &s.Network, s.Network != nil
	}
}

func (s savedConfiguration) resolve(fallback Configuration) Configuration {
	if s.Telegram != nil {
		fallback.Telegram = *s.Telegram
		fallback.TelegramSource = SourceSettings
	}
	if s.WeCom != nil {
		fallback.WeCom = *s.WeCom
		fallback.WeComSource = SourceSettings
	}
	if s.unreadable["telegram"] {
		fallback.Telegram, fallback.TelegramSource = Telegram{}, SourceUnreadable
	}
	if s.unreadable["wecom"] {
		fallback.WeCom, fallback.WeComSource = WeCom{}, SourceUnreadable
	}
	return fallback
}

func (s savedConfiguration) network() NetworkConfiguration {
	if s.unreadable["network"] {
		return NetworkConfiguration{Source: SourceUnreadable}
	}
	if s.Network == nil {
		return NetworkConfiguration{}
	}
	return NetworkConfiguration{Enabled: s.Network.Enabled, ProxyURL: s.Network.ProxyURL, Source: SourceSettings}
}

// Repository stores notification and network settings encrypted with the instance secret.
type Repository struct {
	store          *store.Store
	instanceSecret string
}

// NewRepository creates a repository scoped to this Cat_two instance.
func NewRepository(s *store.Store, instanceSecret string) *Repository {
	return &Repository{store: s, instanceSecret: instanceSecret}
}

// Load resolves saved channel settings over the original environment configuration.
func (r *Repository) Load(ctx context.Context, fallback Configuration) (Configuration, error) {
	saved, _, _, err := r.read(ctx)
	if err != nil {
		return Configuration{}, err
	}
	return saved.resolve(fallback), nil
}

// Save updates one channel and returns the effective configuration after the update.
func (r *Repository) Save(ctx context.Context, fallback Configuration, update Update) (Configuration, error) {
	part := "wecom"
	if update.Telegram != nil {
		part = "telegram"
	}
	saved, err := r.update(ctx, part, func(saved *savedConfiguration) error {
		return update.apply(saved, saved.resolve(fallback))
	})
	if err != nil {
		return Configuration{}, err
	}
	return saved.resolve(fallback), nil
}

// LoadNetwork reads the saved network settings, if any.
func (r *Repository) LoadNetwork(ctx context.Context) (NetworkConfiguration, error) {
	saved, _, _, err := r.read(ctx)
	if err != nil {
		return NetworkConfiguration{}, err
	}
	return saved.network(), nil
}

// SaveNetwork persists the Telegram proxy settings.
func (r *Repository) SaveNetwork(ctx context.Context, update NetworkUpdate) (NetworkConfiguration, error) {
	saved, err := r.update(ctx, "network", update.apply)
	if err != nil {
		return NetworkConfiguration{}, err
	}
	return saved.network(), nil
}

// Parts are authenticated separately so damage to one optional integration
// cannot stop sign-in, the other channel, or an administrator's repair.
func (r *Repository) update(ctx context.Context, part string, apply func(*savedConfiguration) error) (savedConfiguration, error) {
	for ctx.Err() == nil {
		saved, fields, previous, err := r.read(ctx)
		if err != nil {
			return savedConfiguration{}, err
		}
		if err := apply(&saved); err != nil {
			return savedConfiguration{}, err
		}
		delete(saved.unreadable, part)
		// Rewrite the old aggregate only on an explicit save. Preserve its
		// encrypted bytes if they could still recover an unreadable sibling.
		for _, name := range []string{"telegram", "wecom", "network"} {
			if name != part && (fields["legacy"] == "" || saved.unreadable[name] || fields[name] != "") {
				continue
			}
			value, present := saved.field(name)
			if !present {
				continue
			}
			fields[name], err = r.sealPart(name, value)
			if err != nil {
				return savedConfiguration{}, err
			}
		}
		if len(saved.unreadable) == 0 {
			delete(fields, "legacy")
		}
		data, err := json.Marshal(fields)
		if err != nil {
			return savedConfiguration{}, err
		}
		changed, err := r.store.CompareAndSwapMessageCaptureSettings(ctx, previous, settingsVersion+string(data))
		if err != nil {
			return savedConfiguration{}, errors.Wrap(err, "save external inbox settings")
		}
		if changed {
			return saved, nil
		}
	}
	return savedConfiguration{}, ctx.Err()
}

func (r *Repository) read(ctx context.Context) (savedConfiguration, map[string]string, *string, error) {
	saved := savedConfiguration{}
	fields := map[string]string{}
	previous, err := r.store.GetMessageCaptureSettings(ctx)
	if previous == nil || err != nil {
		return saved, fields, nil, errors.Wrap(err, "read external inbox settings")
	}
	if raw, ok := strings.CutPrefix(*previous, settingsVersion); !ok || json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
		fields = map[string]string{"legacy": *previous}
	}
	saved.unreadable = map[string]bool{}
	var legacy savedConfiguration
	if ciphertext, exists := fields["legacy"]; exists {
		raw, ok := strings.CutPrefix(ciphertext, legacyVersion)
		if !ok || !r.openPart("", raw, &legacy) {
			saved.unreadable = map[string]bool{"telegram": true, "wecom": true, "network": true}
		} else {
			if _, present := fields["telegram"]; !present {
				saved.Telegram = legacy.Telegram
			}
			if _, present := fields["wecom"]; !present {
				saved.WeCom = legacy.WeCom
			}
			if _, present := fields["network"]; !present {
				saved.Network = legacy.Network
			}
		}
	}
	for _, name := range []string{"telegram", "wecom", "network"} {
		raw, exists := fields[name]
		if !exists {
			continue
		}
		destination, _ := saved.field(name)
		valid := r.openPart(name, raw, destination)
		if _, present := saved.field(name); valid && present {
			delete(saved.unreadable, name)
		} else {
			saved.unreadable[name] = true
		}
	}
	if s := saved.Telegram; s != nil && s.Enabled && !s.Configured() {
		saved.unreadable["telegram"] = true
	}
	if s := saved.WeCom; s != nil && s.Enabled && !s.Configured() {
		saved.unreadable["wecom"] = true
	}
	if s := saved.Network; s != nil && (s.Enabled || s.ProxyURL != "") {
		if _, err := validateProxyURL(s.ProxyURL); err != nil {
			saved.unreadable["network"] = true
		}
	}
	return saved, fields, previous, nil
}

func (r *Repository) openPart(name, raw string, destination any) bool {
	aead, err := r.settingsCipher()
	if err != nil {
		return false
	}
	sealed, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return false
	}
	purpose := settingsKeyPurpose
	if name != "" {
		purpose += "/" + name
	}
	plain, err := aead.Open(nil, nil, sealed, []byte(purpose))
	return err == nil && json.Unmarshal(plain, destination) == nil
}

func (r *Repository) sealPart(name string, value any) (string, error) {
	aead, err := r.settingsCipher()
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(value)
	if err != nil {
		return "", errors.New("failed to encode external inbox settings")
	}
	sealed := aead.Seal(nil, nil, plain, []byte(settingsKeyPurpose+"/"+name))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (r *Repository) settingsCipher() (cipher.AEAD, error) {
	if r.instanceSecret == "" {
		return nil, errors.New("external inbox settings require an instance secret")
	}
	key := hmac.New(sha256.New, []byte(r.instanceSecret))
	key.Write([]byte(settingsKeyPurpose))
	block, err := aes.NewCipher(key.Sum(nil))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

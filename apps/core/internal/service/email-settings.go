package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"orion/core/internal/config"
	"orion/core/internal/db"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ensureEmailSecret returns the generated email secret, creating the settings row and the secret on first use.
func ensureEmailSecret(database *gorm.DB) (string, error) {
	row := db.InstanceSettings{ID: 1, Timezone: "UTC", TimeFormat: "24"}
	if err := database.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return "", err
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	// Only the first writer wins, so the API and the Worker agree on one secret.
	if err := database.Model(&db.InstanceSettings{}).Where("id = 1 AND email_secret = ''").Update("email_secret", hex.EncodeToString(raw[:])).Error; err != nil {
		return "", err
	}
	var current db.InstanceSettings
	if err := database.Select("email_secret").Where("id = 1").First(&current).Error; err != nil {
		return "", err
	}
	return current.EmailSecret, nil
}

func emailKeyCipher(secret string) (cipher.AEAD, error) {
	sum := sha256.Sum256([]byte("orion-email-resend-key|" + secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func encryptEmailKey(secret, plain string) (string, error) {
	gcm, err := emailKeyCipher(secret)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func decryptEmailKey(secret, enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	raw, err := base64.RawStdEncoding.DecodeString(enc)
	gcm, gerr := emailKeyCipher(secret)
	if err != nil || gerr != nil || len(raw) <= gcm.NonceSize() {
		return "", errors.New("saved Resend key cannot be read")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("saved Resend key cannot be read")
	}
	return string(plain), nil
}

// LoadEmailOverride reads the email setup saved in Settings. Both processes call it: the API when
// Settings changes and the Worker on its refresh tick. An unreadable key is dropped, not returned.
func LoadEmailOverride(database *gorm.DB) config.EmailOverride {
	secret, err := ensureEmailSecret(database)
	if err != nil {
		return config.EmailOverride{}
	}
	var row db.InstanceSettings
	if database.Where("id = 1").Limit(1).Find(&row).RowsAffected == 0 {
		return config.EmailOverride{}
	}
	key, _ := decryptEmailKey(secret, row.EmailResendKeyEnc)
	return config.EmailOverride{ResendAPIKey: key, From: row.EmailFrom, ReplyTo: row.EmailReplyTo, LinkSecret: secret}
}

// EmailSettingsUpdate changes the saved setup; a nil field is left alone and an empty APIKey removes the key.
type EmailSettingsUpdate struct {
	APIKey  *string
	From    *string
	ReplyTo *string
}

// SaveEmailSettings stores the update (the key encrypted) and returns the new saved setup.
func SaveEmailSettings(database *gorm.DB, update EmailSettingsUpdate) (config.EmailOverride, error) {
	secret, err := ensureEmailSecret(database)
	if err != nil {
		return config.EmailOverride{}, err
	}
	changes := map[string]any{}
	if update.APIKey != nil {
		enc := ""
		if key := strings.TrimSpace(*update.APIKey); key != "" {
			if enc, err = encryptEmailKey(secret, key); err != nil {
				return config.EmailOverride{}, err
			}
		}
		changes["email_resend_key_enc"] = enc
	}
	if update.From != nil {
		changes["email_from"] = strings.TrimSpace(*update.From)
	}
	if update.ReplyTo != nil {
		changes["email_reply_to"] = strings.TrimSpace(*update.ReplyTo)
	}
	if len(changes) > 0 {
		if err := database.Model(&db.InstanceSettings{}).Where("id = 1").Updates(changes).Error; err != nil {
			return config.EmailOverride{}, err
		}
	}
	return LoadEmailOverride(database), nil
}

// MaskEmailKey shows a Resend key as re_****abcd; short or empty keys show only the stars.
func MaskEmailKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:3] + "****" + key[len(key)-4:]
}

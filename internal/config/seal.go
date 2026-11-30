package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
)

const sealedPrefix = "enc:v1:"

// configKey returns nil when encryption is not configured. The env value is
// hashed so any passphrase length produces an AES-256 key.
func configKey() ([]byte, error) {
	value := strings.TrimSpace(os.Getenv("FITDAYS_CONFIG_KEY"))
	if path := strings.TrimSpace(os.Getenv("FITDAYS_CONFIG_KEY_FILE")); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read FITDAYS_CONFIG_KEY_FILE: %w", err)
		}
		value = strings.TrimSpace(string(data))
	}
	if value == "" {
		return nil, nil
	}
	sum := sha256.Sum256([]byte(value))
	return sum[:], nil
}

func sealSecret(key []byte, value string) (string, error) {
	if value == "" || key == nil || strings.HasPrefix(value, sealedPrefix) {
		return value, nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(value), nil)
	return sealedPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func openSecret(key []byte, value string) (string, error) {
	if !strings.HasPrefix(value, sealedPrefix) {
		return value, nil
	}
	if key == nil {
		return "", errors.New("encrypted config found; set FITDAYS_CONFIG_KEY or FITDAYS_CONFIG_KEY_FILE")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, sealedPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("encrypted config is truncated")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", errors.New("config key does not match the encrypted config")
	}
	return string(plain), nil
}

func openProfile(profile Profile, key []byte) (Profile, error) {
	fields := []*string{
		&profile.LegacyPasswordDigest, &profile.V2PasswordHash,
		&profile.PlusAccessCode, &profile.PlusAccessSign,
		&profile.Token, &profile.RefreshToken,
	}
	for _, field := range fields {
		value, err := openSecret(key, *field)
		if err != nil {
			return profile, err
		}
		*field = value
	}
	return profile, nil
}

func sealProfile(profile Profile, key []byte) (Profile, error) {
	fields := []*string{
		&profile.LegacyPasswordDigest, &profile.V2PasswordHash,
		&profile.PlusAccessCode, &profile.PlusAccessSign,
		&profile.Token, &profile.RefreshToken,
	}
	for _, field := range fields {
		value, err := sealSecret(key, *field)
		if err != nil {
			return profile, err
		}
		*field = value
	}
	return profile, nil
}

package gateway

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

func parseEncryptionKey(encoded string) ([]byte, error) {
	if strings.TrimSpace(encoded) == "" {
		return nil, errors.New("payment credential encryption is not configured")
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil || len(key) != 32 {
		return nil, errors.New("payment credential encryption key must decode to 32 bytes")
	}
	return key, nil
}

func encryptCredentials(key []byte, credentials Credentials) ([]byte, error) {
	plain, err := json.Marshal(credentials)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

func decryptCredentials(key, ciphertext []byte) (Credentials, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return Credentials{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return Credentials{}, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return Credentials{}, errors.New("encrypted payment credentials are invalid")
	}
	plain, err := gcm.Open(nil, ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():], nil)
	if err != nil {
		return Credentials{}, errors.New("encrypted payment credentials could not be decrypted")
	}
	var credentials Credentials
	if err := json.Unmarshal(plain, &credentials); err != nil {
		return Credentials{}, errors.New("encrypted payment credentials are invalid")
	}
	return credentials, nil
}

func keyHint(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if len(value) > 4 {
		value = value[len(value)-4:]
	}
	return "••••" + value
}

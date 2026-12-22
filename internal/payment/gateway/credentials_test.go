package gateway

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentCredentialsEncryption(t *testing.T) {
	key := make([]byte, 32)
	encoded := base64.StdEncoding.EncodeToString(key)
	parsed, err := parseEncryptionKey(encoded)
	require.NoError(t, err)

	want := Credentials{ServerKey: "server-secret", ClientKey: "client-public", SignatureSecretKey: "notification-secret"}
	ciphertext, err := encryptCredentials(parsed, want)
	require.NoError(t, err)
	require.NotContains(t, string(ciphertext), want.ServerKey)

	got, err := decryptCredentials(parsed, ciphertext)
	require.NoError(t, err)
	require.Equal(t, want, got)

	ciphertext[len(ciphertext)-1] ^= 1
	_, err = decryptCredentials(parsed, ciphertext)
	require.Error(t, err)
}

func TestPaymentCredentialEncryptionKeyMustBe32Bytes(t *testing.T) {
	_, err := parseEncryptionKey(base64.StdEncoding.EncodeToString(make([]byte, 31)))
	require.Error(t, err)
}

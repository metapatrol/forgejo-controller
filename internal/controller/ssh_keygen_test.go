package controller

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateEd25519Keypair(t *testing.T) {
	pubKey, privPEM, fingerprint, err := generateEd25519Keypair("test-user")
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(pubKey, "ssh-ed25519 "), "public key must start with ssh-ed25519")
	assert.Contains(t, pubKey, "test-user", "public key must contain comment")
	assert.True(t, strings.HasPrefix(fingerprint, "SHA256:"), "fingerprint must start with SHA256:")
	assert.True(t, len(privPEM) > 0, "private key PEM must not be empty")
	assert.Contains(t, string(privPEM), "OPENSSH PRIVATE KEY", "private key must be in OpenSSH format")
}

func TestDerivePublicKey(t *testing.T) {
	pubKey, privPEM, fingerprint, err := generateEd25519Keypair("derive-test")
	require.NoError(t, err)

	derivedPub, derivedFP, err := derivePublicKey(privPEM)
	require.NoError(t, err)

	// Derived public key should match (minus comment which MarshalAuthorizedKey doesn't add)
	assert.True(t, strings.HasPrefix(derivedPub, "ssh-ed25519 "), "derived key must start with ssh-ed25519")
	assert.Equal(t, fingerprint, derivedFP, "fingerprints must match")
	_ = pubKey // original has comment, derived doesn't — that's expected
}

func TestGenerateEd25519Keypair_Unique(t *testing.T) {
	_, priv1, fp1, err := generateEd25519Keypair("user1")
	require.NoError(t, err)
	_, priv2, fp2, err := generateEd25519Keypair("user2")
	require.NoError(t, err)

	assert.NotEqual(t, priv1, priv2, "private keys must be unique")
	assert.NotEqual(t, fp1, fp2, "fingerprints must be unique")
}

package controller

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/pem"
	"fmt"

	"golang.org/x/crypto/ssh"
)

// generateEd25519Keypair creates a new ed25519 keypair and returns:
// - public key in OpenSSH authorized_keys format
// - private key in PEM format
// - SHA256 fingerprint
func generateEd25519Keypair(comment string) (pubKeyStr string, privPEM []byte, fingerprint string, err error) {
	pubKey, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", nil, "", fmt.Errorf("generating ed25519 key: %w", err)
	}

	sshPub, err := ssh.NewPublicKey(pubKey)
	if err != nil {
		return "", nil, "", fmt.Errorf("converting to ssh public key: %w", err)
	}

	// Public key in authorized_keys format
	pubKeyStr = string(ssh.MarshalAuthorizedKey(sshPub))
	if comment != "" {
		// ssh.MarshalAuthorizedKey adds a newline, insert comment before it
		pubKeyStr = pubKeyStr[:len(pubKeyStr)-1] + " " + comment + "\n"
	}

	// Private key in OpenSSH PEM format
	privPEMBlock, err := ssh.MarshalPrivateKey(privKey, comment)
	if err != nil {
		return "", nil, "", fmt.Errorf("marshaling private key: %w", err)
	}
	privPEM = pem.EncodeToMemory(privPEMBlock)

	// Fingerprint
	hash := sha256.Sum256(sshPub.Marshal())
	fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(hash[:])

	return pubKeyStr, privPEM, fingerprint, nil
}

// derivePublicKey extracts the public key and fingerprint from a PEM-encoded private key.
func derivePublicKey(privPEM []byte) (pubKeyStr string, fingerprint string, err error) {
	privKey, err := ssh.ParseRawPrivateKey(privPEM)
	if err != nil {
		return "", "", fmt.Errorf("parsing private key: %w", err)
	}

	signer, err := ssh.NewSignerFromKey(privKey)
	if err != nil {
		return "", "", fmt.Errorf("creating signer: %w", err)
	}

	sshPub := signer.PublicKey()
	pubKeyStr = string(ssh.MarshalAuthorizedKey(sshPub))

	hash := sha256.Sum256(sshPub.Marshal())
	fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(hash[:])

	return pubKeyStr, fingerprint, nil
}

// fingerprintOf computes the SHA256 fingerprint of a public key in
// authorized_keys form, so a key the controller did not generate can still be
// reported the same way as one it did.
func fingerprintOf(authorizedKey string) string {
	pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(authorizedKey))
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(pub.Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(hash[:])
}

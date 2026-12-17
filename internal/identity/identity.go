// Package identity manages the per-installation TLS key pair and the device ID derived from it.
package identity

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Identity is this installation's long-lived TLS identity.
type Identity struct {
	Cert tls.Certificate
	ID   string // lowercase hex SHA-256 of the certificate's public key info
}

// Fingerprint returns the device ID (hex SHA-256 of SPKI) for a certificate.
func Fingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.RawSubjectPublicKeyInfo)

	return hex.EncodeToString(sum[:])
}

// FormatFingerprint groups a 64-char hex fingerprint into 16 blocks of 4 for human comparison.
func FormatFingerprint(id string) string {
	id = strings.ToUpper(id)

	var parts []string

	for i := 0; i < len(id); i += 4 {
		end := min(i+4, len(id))

		parts = append(parts, id[i:end])
	}

	return strings.Join(parts, " ")
}

// LoadOrCreate loads the identity from dir, generating it on first launch.
// The directory is created 0700 and the private key 0600. On Windows the directory
// lives under the per-user profile (%AppData%), whose default ACL is user-only.
func LoadOrCreate(dir string) (*Identity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create-dir: %w", err)
	}

	keyPath := filepath.Join(dir, "key.pem")

	certPath := filepath.Join(dir, "cert.pem")
	if _, err := os.Stat(keyPath); errors.Is(err, os.ErrNotExist) {
		if err := generate(keyPath, certPath); err != nil {
			return nil, err
		}
	}

	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load identity: %w", err)
	}

	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("parse-certificate: %w", err)
	}

	pair.Leaf = leaf

	return &Identity{Cert: pair, ID: Fingerprint(leaf)}, nil
}

func generate(keyPath, certPath string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate-key: %w", err)
	}

	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return fmt.Errorf("generate-serial: %w", err)
	}

	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "tranceport device"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().AddDate(100, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create-certificate: %w", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return fmt.Errorf("marshal-key: %w", err)
	}

	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return fmt.Errorf("write-key: %w", err)
	}

	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		return fmt.Errorf("write-certificate: %w", err)
	}

	return nil
}

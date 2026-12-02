package github

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strconv"
	"time"
)

var (
	ErrInvalidPrivateKey = errors.New("github: invalid RSA private key PEM")
	ErrInvalidAppID      = errors.New("github: app ID must be positive")
)

// ParseRSAPrivateKey decodes a PKCS#1 or PKCS#8 PEM-encoded RSA private key.
func ParseRSAPrivateKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, ErrInvalidPrivateKey
	}

	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}

	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPrivateKey, err)
	}

	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%w: key is not RSA", ErrInvalidPrivateKey)
	}
	return rsaKey, nil
}

// SignAppJWT creates a short-lived RS256 JWT for authenticating as a GitHub App.
// GitHub allows up to 10 minutes of expiration and recommends backdating iat by
// 60 seconds to tolerate clock skew between hosts.
func SignAppJWT(appID int64, privateKey *rsa.PrivateKey, now time.Time) (string, error) {
	if appID <= 0 {
		return "", ErrInvalidAppID
	}
	if privateKey == nil {
		return "", ErrInvalidPrivateKey
	}

	headerBytes, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}{
		Alg: "RS256",
		Typ: "JWT",
	})
	if err != nil {
		return "", fmt.Errorf("github: marshal jwt header: %w", err)
	}

	payloadBytes, err := json.Marshal(struct {
		Iat int64  `json:"iat"`
		Exp int64  `json:"exp"`
		Iss string `json:"iss"`
	}{
		Iat: now.Add(-60 * time.Second).Unix(),
		Exp: now.Add(10 * time.Minute).Unix(),
		Iss: strconv.FormatInt(appID, 10),
	})
	if err != nil {
		return "", fmt.Errorf("github: marshal jwt payload: %w", err)
	}

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerBytes) + "." + enc.EncodeToString(payloadBytes)

	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("github: sign app jwt: %w", err)
	}

	return signingInput + "." + enc.EncodeToString(sig), nil
}

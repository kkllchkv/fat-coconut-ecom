// Package token проверяет JWT, которые выпустил auth.
// Здесь только публичный ключ: проверить токен можно, выпустить нельзя.
package token

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"os"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "fatcoconut-auth"

type Verifier struct {
	key *rsa.PublicKey
}

func NewVerifier(publicKeyFile string) (*Verifier, error) {
	pem, err := os.ReadFile(publicKeyFile)
	if err != nil {
		return nil, fmt.Errorf("чтение публичного ключа: %w", err)
	}
	key, err := jwt.ParseRSAPublicKeyFromPEM(pem)
	if err != nil {
		return nil, fmt.Errorf("разбор публичного ключа: %w", err)
	}
	return &Verifier{key: key}, nil
}

// Verify проверяет подпись, срок и издателя и возвращает id пользователя.
func (v *Verifier) Verify(raw string) (string, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return v.key, nil },
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", err
	}
	if claims.Subject == "" {
		return "", errors.New("в токене нет sub")
	}
	return claims.Subject, nil
}

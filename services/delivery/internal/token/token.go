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

// User это владелец токена.
type User struct {
	ID      string
	Admin   bool
	Courier bool
}

// Verify проверяет подпись, срок и издателя и возвращает пользователя.
func (v *Verifier) Verify(raw string) (User, error) {
	var claims struct {
		jwt.RegisteredClaims
		Role string `json:"role"`
	}
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return v.key, nil },
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return User{}, err
	}
	if claims.Subject == "" {
		return User{}, errors.New("в токене нет sub")
	}
	return User{ID: claims.Subject, Admin: claims.Role == "admin", Courier: claims.Role == "courier"}, nil
}

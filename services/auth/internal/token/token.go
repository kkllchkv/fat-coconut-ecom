// Package token выпускает и проверяет JWT.
//
// Подпись RS256: приватный ключ есть только у auth. Сервисам orders и payments
// хватит публичного ключа, чтобы проверить токен, но выпустить свой они не смогут.
package token

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const issuer = "fatcoconut-auth"

type Manager struct {
	key *rsa.PrivateKey
	ttl time.Duration
}

func NewManager(privateKeyFile string, ttl time.Duration) (*Manager, error) {
	pem, err := os.ReadFile(privateKeyFile)
	if err != nil {
		return nil, fmt.Errorf("чтение приватного ключа: %w", err)
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil {
		return nil, fmt.Errorf("разбор приватного ключа: %w", err)
	}
	return &Manager{key: key, ttl: ttl}, nil
}

type claims struct {
	jwt.RegisteredClaims
	Role string `json:"role"`
}

// Issue выпускает access-токен. Поле sub содержит id пользователя, поле role его роль.
func (m *Manager) Issue(userID, role string) (string, time.Duration, error) {
	now := time.Now()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims{
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.ttl)),
		},
	}).SignedString(m.key)
	return signed, m.ttl, err
}

// Verify проверяет подпись, срок и издателя и возвращает id пользователя.
func (m *Manager) Verify(raw string) (string, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims,
		func(*jwt.Token) (any, error) { return &m.key.PublicKey, nil },
		// Список алгоритмов задан явно, иначе токен можно подделать, подставив другой.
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

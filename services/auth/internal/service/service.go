// Package service содержит правила: кто может зарегистрироваться и войти.
// Про HTTP и SQL этот слой ничего не знает.
package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// Ошибки, которые handler превращает в коды ответа.
var (
	ErrEmailTaken         = errors.New("email уже занят")
	ErrInvalidCredentials = errors.New("неверный email или пароль")
	ErrUnauthorized       = errors.New("нет действующей сессии")
	ErrNotFound           = errors.New("запись не найдена")
)

// ValidationError сообщает, какое поле заполнено неверно.
type ValidationError struct {
	Field  string
	Reason string
}

func (e ValidationError) Error() string { return e.Field + ": " + e.Reason }

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Role         string // customer или admin
	CreatedAt    time.Time
}

// Session это то, что получает клиент после входа.
type Session struct {
	AccessToken  string
	ExpiresIn    time.Duration
	RefreshToken string
	RefreshTTL   time.Duration
}

// Repository описывает, что нужно правилам от хранилища.
// Настоящая реализация лежит в пакете repository, в тестах её заменяет заглушка.
type Repository interface {
	CreateUser(ctx context.Context, email, passwordHash string) (User, error)
	UserByEmail(ctx context.Context, email string) (User, error)
	UserByID(ctx context.Context, id string) (User, error)
	SaveRefreshToken(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error
	ReplaceRefreshToken(ctx context.Context, oldHash, newHash []byte, expiresAt time.Time) (userID string, err error)
	SetRole(ctx context.Context, email, role string) error
	DeleteRefreshToken(ctx context.Context, tokenHash []byte) error
	Ping(ctx context.Context) error
}

type TokenManager interface {
	Issue(userID, role string) (token string, ttl time.Duration, err error)
	Verify(token string) (userID string, err error)
}

type Service struct {
	repo       Repository
	tokens     TokenManager
	refreshTTL time.Duration
	dummyHash  []byte
}

func New(repo Repository, tokens TokenManager, refreshTTL time.Duration) *Service {
	dummy, err := bcrypt.GenerateFromPassword([]byte("dummy password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err) // возможно только при неверной константе DefaultCost
	}
	return &Service{repo: repo, tokens: tokens, refreshTTL: refreshTTL, dummyHash: dummy}
}

func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, err
	}
	// Пароль в базу не попадает, хранится только bcrypt-хеш.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("хеширование пароля: %w", err)
	}
	return s.repo.CreateUser(ctx, email, string(hash))
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return Session{}, err
	}
	if err := validatePassword(password); err != nil {
		return Session{}, err
	}

	user, err := s.repo.UserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		// Сравниваем с пустышкой, чтобы ответ занял столько же времени.
		// Иначе по скорости ответа можно узнать, есть ли такой email.
		_ = bcrypt.CompareHashAndPassword(s.dummyHash, []byte(password))
		return Session{}, ErrInvalidCredentials
	}
	if err != nil {
		return Session{}, err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return Session{}, ErrInvalidCredentials
	}

	refresh := newRefreshToken()
	if err := s.repo.SaveRefreshToken(ctx, hashToken(refresh), user.ID, time.Now().Add(s.refreshTTL)); err != nil {
		return Session{}, err
	}
	return s.newSession(user, refresh)
}

// Refresh меняет refresh-токен на новый. Старый сразу перестаёт работать.
func (s *Service) Refresh(ctx context.Context, oldToken string) (Session, error) {
	refresh := newRefreshToken()
	userID, err := s.repo.ReplaceRefreshToken(ctx, hashToken(oldToken), hashToken(refresh), time.Now().Add(s.refreshTTL))
	if errors.Is(err, ErrNotFound) {
		return Session{}, ErrUnauthorized
	}
	if err != nil {
		return Session{}, err
	}
	// Роль читаем заново: её могли изменить после входа.
	user, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return Session{}, err
	}
	return s.newSession(user, refresh)
}

func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	return s.repo.DeleteRefreshToken(ctx, hashToken(refreshToken))
}

// CurrentUser находит пользователя по access-токену.
func (s *Service) CurrentUser(ctx context.Context, accessToken string) (User, error) {
	userID, err := s.tokens.Verify(accessToken)
	if err != nil {
		return User{}, ErrUnauthorized
	}
	user, err := s.repo.UserByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthorized
	}
	return user, err
}

// MakeAdmin назначает администратора. Новая роль попадёт в токен при входе или обновлении.
func (s *Service) MakeAdmin(ctx context.Context, email string) error {
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	return s.repo.SetRole(ctx, email, "admin")
}

func (s *Service) Ready(ctx context.Context) error {
	return s.repo.Ping(ctx)
}

func (s *Service) newSession(user User, refresh string) (Session, error) {
	access, ttl, err := s.tokens.Issue(user.ID, user.Role)
	if err != nil {
		return Session{}, fmt.Errorf("выпуск токена: %w", err)
	}
	return Session{AccessToken: access, ExpiresIn: ttl, RefreshToken: refresh, RefreshTTL: s.refreshTTL}, nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	// ParseAddress принимает и «Имя <a@b.c>», поэтому сверяем результат с исходной строкой.
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 || strings.ContainsRune(email, 0) {
		return "", ValidationError{Field: "email", Reason: "неверный формат"}
	}
	return email, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 8 {
		return ValidationError{Field: "password", Reason: "не короче 8 символов"}
	}
	// bcrypt учитывает только первые 72 байта. Русская буква занимает два байта.
	if len(password) > 72 {
		return ValidationError{Field: "password", Reason: "не длиннее 72 байт"}
	}
	return nil
}

func newRefreshToken() string {
	raw := make([]byte, 32)
	rand.Read(raw) // не возвращает ошибку: при сбое программа завершается сама
	return base64.RawURLEncoding.EncodeToString(raw)
}

// hashToken нужен, чтобы утечка базы не дала рабочих refresh-токенов.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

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
	"log/slog"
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
	ErrResetExpired       = errors.New("ссылка использована или устарела")
	ErrUnavailable        = errors.New("временное хранилище недоступно")
)

// TooManyAttemptsError сообщает, через сколько можно попробовать снова.
type TooManyAttemptsError struct{ RetryAfter time.Duration }

func (e TooManyAttemptsError) Error() string {
	return "слишком много попыток входа"
}

// ValidationError сообщает, какое поле заполнено неверно.
type ValidationError struct {
	Field  string
	Reason string
}

func (e ValidationError) Error() string { return e.Field + ": " + e.Reason }

// Роли, которые выдаёт команда на сервере. Остальные пользователи это покупатели.
const (
	RoleAdmin   = "admin"
	RoleCourier = "courier"
)

type User struct {
	ID           string
	Email        string
	PasswordHash string
	Language     string
	Role         string // customer, admin или courier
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
	CreateUser(ctx context.Context, email, passwordHash, language string) (User, error)
	UserByEmail(ctx context.Context, email string) (User, error)
	UserByID(ctx context.Context, id string) (User, error)
	SaveRefreshToken(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error
	ReplaceRefreshToken(ctx context.Context, oldHash, newHash []byte, expiresAt time.Time, grace time.Duration) (userID string, err error)
	// SetPassword меняет пароль и закрывает все сессии пользователя.
	SetPassword(ctx context.Context, userID, passwordHash string) error
	SetLanguage(ctx context.Context, userID, language string) (User, error)
	// SendReset ставит в очередь письмо со ссылкой для нового пароля.
	SendReset(ctx context.Context, userID, token string, expiresAt time.Time) error
	SetRole(ctx context.Context, email, role string) error
	DeleteRefreshToken(ctx context.Context, tokenHash []byte) error
}

// Store хранит то, что живёт недолго: счётчики входа и ссылки для нового пароля.
type Store interface {
	Hit(ctx context.Context, counter string, window time.Duration) (attempt int, resetIn time.Duration, err error)
	Forget(ctx context.Context, counter string) error
	SaveReset(ctx context.Context, tokenHash []byte, userID string, ttl time.Duration) error
	TakeReset(ctx context.Context, tokenHash []byte) (userID string, err error)
}

type TokenManager interface {
	Issue(userID, role string) (token string, ttl time.Duration, err error)
	Verify(token string) (userID string, err error)
}

// refreshGrace: сколько заменённый refresh-токен ещё принимается.
const refreshGrace = 10 * time.Second

const (
	maxResetRequests = 3
	resetWindow      = 15 * time.Minute
)

func loginCounter(email string) string { return "login:" + email }

type Config struct {
	RefreshTTL    time.Duration
	ResetTTL      time.Duration // сколько живёт ссылка для нового пароля
	LoginAttempts int           // сколько неверных паролей подряд разрешено
	LoginWindow   time.Duration // через сколько счётчик обнуляется
}

type Service struct {
	repo      Repository
	store     Store
	tokens    TokenManager
	cfg       Config
	dummyHash []byte
}

func New(repo Repository, store Store, tokens TokenManager, cfg Config) *Service {
	dummy, err := bcrypt.GenerateFromPassword([]byte("dummy password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err) // возможно только при неверной константе DefaultCost
	}
	return &Service{repo: repo, store: store, tokens: tokens, cfg: cfg, dummyHash: dummy}
}

func (s *Service) Register(ctx context.Context, email, password, language string) (User, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	if err := validateLanguage(language); err != nil {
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
	return s.repo.CreateUser(ctx, email, string(hash), language)
}

func (s *Service) Login(ctx context.Context, email, password string) (Session, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return Session{}, err
	}
	if err := validatePassword(password); err != nil {
		return Session{}, err
	}

	// Попытку считаем до проверки пароля: иначе сто запросов сразу проверят сто паролей.
	attempt, resetIn, err := s.store.Hit(ctx, loginCounter(email), s.cfg.LoginWindow)
	if err != nil {
		slog.WarnContext(ctx, "redis: вход без ограничения попыток", "error", err)
	} else if attempt > s.cfg.LoginAttempts {
		return Session{}, TooManyAttemptsError{RetryAfter: resetIn}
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
	if err := s.store.Forget(ctx, loginCounter(email)); err != nil {
		slog.WarnContext(ctx, "redis: счётчик попыток не сброшен", "error", err)
	}

	refresh := newSecret()
	if err := s.repo.SaveRefreshToken(ctx, hashToken(refresh), user.ID, time.Now().Add(s.cfg.RefreshTTL)); err != nil {
		return Session{}, err
	}
	return s.newSession(user, refresh)
}

// Refresh меняет refresh-токен на новый. Старый работает ещё refreshGrace.
func (s *Service) Refresh(ctx context.Context, oldToken string) (Session, error) {
	refresh := newSecret()
	userID, err := s.repo.ReplaceRefreshToken(ctx, hashToken(oldToken), hashToken(refresh), time.Now().Add(s.cfg.RefreshTTL), refreshGrace)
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

// RequestReset создаёт ссылку для нового пароля. Незнакомый email не ошибка:
// иначе по ответу можно узнать, кто зарегистрирован.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	// Считаем и незнакомые email: если Redis недоступен, ответ для всех один и тот же.
	attempt, _, err := s.store.Hit(ctx, "reset-requests:"+email, resetWindow)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if attempt > maxResetRequests {
		return nil // не даём засыпать чужой ящик письмами
	}
	user, err := s.repo.UserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	token := newSecret()
	if err := s.store.SaveReset(ctx, hashToken(token), user.ID, s.cfg.ResetTTL); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return s.repo.SendReset(ctx, user.ID, token, time.Now().Add(s.cfg.ResetTTL))
}

// ConfirmReset меняет пароль. Сначала проверяется пароль, потом тратится ссылка:
// из-за слишком короткого пароля она не пропадёт.
func (s *Service) ConfirmReset(ctx context.Context, token, password string) error {
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("хеширование пароля: %w", err)
	}
	userID, err := s.store.TakeReset(ctx, hashToken(token))
	if errors.Is(err, ErrNotFound) {
		return ErrResetExpired
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if err := s.repo.SetPassword(ctx, userID, string(hash)); err != nil {
		return err
	}
	// Человек забыл пароль и, скорее всего, исчерпал попытки. С новым паролем ждать не нужно.
	if user, err := s.repo.UserByID(ctx, userID); err == nil {
		_ = s.store.Forget(ctx, loginCounter(user.Email))
	}
	return nil
}

func (s *Service) SetLanguage(ctx context.Context, accessToken, language string) (User, error) {
	user, err := s.CurrentUser(ctx, accessToken)
	if err != nil {
		return User{}, err
	}
	if err := validateLanguage(language); err != nil {
		return User{}, err
	}
	if user.Language == language {
		return user, nil
	}
	return s.repo.SetLanguage(ctx, user.ID, language)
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

// SetRole меняет роль. Она попадёт в токен при входе или обновлении.
func (s *Service) SetRole(ctx context.Context, email, role string) error {
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	return s.repo.SetRole(ctx, email, role)
}

func (s *Service) newSession(user User, refresh string) (Session, error) {
	access, ttl, err := s.tokens.Issue(user.ID, user.Role)
	if err != nil {
		return Session{}, fmt.Errorf("выпуск токена: %w", err)
	}
	return Session{AccessToken: access, ExpiresIn: ttl, RefreshToken: refresh, RefreshTTL: s.cfg.RefreshTTL}, nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	// ParseAddress принимает и «Имя <a@b.c>», поэтому сверяем результат с исходной строкой.
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 || strings.ContainsRune(email, 0) {
		return "", ValidationError{Field: "email", Reason: "wrong format"}
	}
	return email, nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < 8 {
		return ValidationError{Field: "password", Reason: "at least 8 characters"}
	}
	// bcrypt учитывает только первые 72 байта. Русская буква занимает два байта.
	if len(password) > 72 {
		return ValidationError{Field: "password", Reason: "at most 72 bytes"}
	}
	return nil
}

func validateLanguage(language string) error {
	if language != "en" && language != "vi" {
		return ValidationError{Field: "language", Reason: "en or vi"}
	}
	return nil
}

func newSecret() string {
	raw := make([]byte, 32)
	rand.Read(raw) // не возвращает ошибку: при сбое программа завершается сама
	return base64.RawURLEncoding.EncodeToString(raw)
}

// hashToken нужен, чтобы утечка базы не дала рабочих refresh-токенов.
func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

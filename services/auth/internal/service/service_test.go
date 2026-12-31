package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeRepo заменяет базу: хранит всё в памяти.
type fakeRepo struct {
	users   map[string]User
	refresh map[string]string
	sent    []string // токены из писем для нового пароля
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[string]User{}, refresh: map[string]string{}}
}

func (f *fakeRepo) CreateUser(_ context.Context, email, hash, language string) (User, error) {
	if _, taken := f.users[email]; taken {
		return User{}, ErrEmailTaken
	}
	f.users[email] = User{ID: "id-" + email, Email: email, PasswordHash: hash}
	return f.users[email], nil
}

func (f *fakeRepo) UserByEmail(_ context.Context, email string) (User, error) {
	if u, ok := f.users[email]; ok {
		return u, nil
	}
	return User{}, ErrNotFound
}

func (f *fakeRepo) UserByID(_ context.Context, id string) (User, error) {
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return User{}, ErrNotFound
}

func (f *fakeRepo) SaveRefreshToken(_ context.Context, hash []byte, userID string, _ time.Time) error {
	f.refresh[string(hash)] = userID
	return nil
}

func (f *fakeRepo) ReplaceRefreshToken(_ context.Context, oldHash, newHash []byte, _ time.Time, _ time.Duration) (string, error) {
	userID, ok := f.refresh[string(oldHash)]
	if !ok {
		return "", ErrNotFound
	}
	delete(f.refresh, string(oldHash))
	f.refresh[string(newHash)] = userID
	return userID, nil
}

func (f *fakeRepo) DeleteRefreshToken(_ context.Context, hash []byte) error {
	delete(f.refresh, string(hash))
	return nil
}

func (f *fakeRepo) SetLanguage(context.Context, string, string) (User, error) { return User{}, nil }

func (f *fakeRepo) SendReset(_ context.Context, _, token string, _ time.Time) error {
	f.sent = append(f.sent, token)
	return nil
}

func (f *fakeRepo) SetPassword(_ context.Context, userID, hash string) error {
	for email, u := range f.users {
		if u.ID == userID {
			u.PasswordHash = hash
			f.users[email] = u
		}
	}
	clear(f.refresh)
	return nil
}

func (f *fakeRepo) SetRole(_ context.Context, email, role string) error {
	u, ok := f.users[email]
	if !ok {
		return ErrNotFound
	}
	u.Role = role
	f.users[email] = u
	return nil
}

func (f *fakeRepo) Ping(context.Context) error { return nil }

// fakeStore заменяет Redis. Если задана ошибка, Redis недоступен.
type fakeStore struct {
	hits   map[string]int
	resets map[string]string
	err    error
}

func newFakeStore() *fakeStore {
	return &fakeStore{hits: map[string]int{}, resets: map[string]string{}}
}

func (f *fakeStore) Hit(_ context.Context, email string, window time.Duration) (int, time.Duration, error) {
	f.hits[email]++
	return f.hits[email], window, f.err
}

func (f *fakeStore) Forget(_ context.Context, email string) error {
	delete(f.hits, email)
	return f.err
}

func (f *fakeStore) SaveReset(_ context.Context, hash []byte, userID string, _ time.Duration) error {
	f.resets[string(hash)] = userID
	return f.err
}

func (f *fakeStore) TakeReset(_ context.Context, hash []byte) (string, error) {
	userID, ok := f.resets[string(hash)]
	delete(f.resets, string(hash))
	if !ok {
		return "", ErrNotFound
	}
	return userID, f.err
}

// fakeTokens выпускает токен вида "token:<id>".
type fakeTokens struct{}

func (fakeTokens) Issue(id, _ string) (string, time.Duration, error) {
	return "token:" + id, time.Minute, nil
}

func (fakeTokens) Verify(token string) (string, error) {
	id, ok := strings.CutPrefix(token, "token:")
	if !ok {
		return "", errors.New("bad token")
	}
	return id, nil
}

func TestRegisterValidation(t *testing.T) {
	// Табличный тест: в Go это аналог pytest.mark.parametrize.
	cases := []struct {
		name, email, password string
		wantField             string
	}{
		{"обычные данные", "a@example.com", "password", ""},
		{"нет собаки", "example.com", "password", "email"},
		{"имя в адресе", "Bob <a@example.com>", "password", "email"},
		{"короткий пароль", "a@example.com", "1234567", "password"},
		{"8 русских букв", "a@example.com", "кокосово", ""},
		{"73 байта", "a@example.com", strings.Repeat("a", 73), "password"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc := New(newFakeRepo(), newFakeStore(), fakeTokens{}, Config{RefreshTTL: time.Hour, LoginAttempts: 5, LoginWindow: time.Minute})
			_, err := svc.Register(context.Background(), c.email, c.password, "en")

			var invalid ValidationError
			errors.As(err, &invalid)
			if invalid.Field != c.wantField || (c.wantField == "" && err != nil) {
				t.Fatalf("ожидали ошибку в поле %q, получили %v", c.wantField, err)
			}
		})
	}
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := New(newFakeRepo(), newFakeStore(), fakeTokens{}, Config{RefreshTTL: time.Hour, LoginAttempts: 5, LoginWindow: time.Minute})

	user, err := svc.Register(ctx, " Buyer@Example.com ", "password", "en")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "buyer@example.com" || user.PasswordHash == "password" {
		t.Fatalf("email не приведён к нижнему регистру или пароль не захеширован: %+v", user)
	}
	if _, err := svc.Register(ctx, "BUYER@example.com", "password", "en"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("ожидали ErrEmailTaken, получили %v", err)
	}
	if _, err := svc.Login(ctx, "buyer@example.com", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("ожидали ErrInvalidCredentials, получили %v", err)
	}

	first, err := svc.Login(ctx, "buyer@example.com", "password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Refresh(ctx, first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, first.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("старый refresh-токен должен перестать работать, получили %v", err)
	}
	if got, err := svc.CurrentUser(ctx, second.AccessToken); err != nil || got.ID != user.ID {
		t.Fatalf("CurrentUser: %+v, %v", got, err)
	}
	if err := svc.Logout(ctx, second.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Refresh(ctx, second.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("после выхода refresh не должен работать, получили %v", err)
	}
}

func TestLoginLimit(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	s := New(newFakeRepo(), store, fakeTokens{}, Config{RefreshTTL: time.Hour, LoginAttempts: 2, LoginWindow: time.Minute})
	if _, err := s.Register(ctx, "a@b.co", "password", "en"); err != nil {
		t.Fatal(err)
	}
	login := func(password string) error { _, err := s.Login(ctx, "a@b.co", password); return err }

	login("wrong-password")
	if err := login("password"); err != nil {
		t.Fatal(err) // верный пароль сбросил счётчик
	}
	login("wrong-password")
	login("wrong-password")
	var tooMany TooManyAttemptsError
	if err := login("password"); !errors.As(err, &tooMany) || tooMany.RetryAfter != time.Minute {
		t.Fatal(err)
	}
	store.err = errors.New("redis недоступен")
	if err := login("password"); err != nil {
		t.Fatal("без Redis вход должен работать:", err)
	}
}

func TestResetPassword(t *testing.T) {
	ctx := context.Background()
	repo, store := newFakeRepo(), newFakeStore()
	s := New(repo, store, fakeTokens{}, Config{RefreshTTL: time.Hour, LoginAttempts: 5, LoginWindow: time.Minute})
	if _, err := s.Register(ctx, "a@b.co", "password", "en"); err != nil {
		t.Fatal(err)
	}
	session, _ := s.Login(ctx, "a@b.co", "password")
	if err := s.RequestReset(ctx, "nobody@b.co"); err != nil || len(repo.sent) != 0 {
		t.Fatal("незнакомый email не ошибка:", err)
	}
	for range maxResetRequests + 2 {
		if err := s.RequestReset(ctx, "a@b.co"); err != nil {
			t.Fatal(err)
		}
	}
	if len(repo.sent) != maxResetRequests {
		t.Fatal("писем должно быть не больше предела:", len(repo.sent))
	}
	link := repo.sent[0]

	var invalid ValidationError
	if err := s.ConfirmReset(ctx, link, "short"); !errors.As(err, &invalid) {
		t.Fatal(err)
	}
	if err := s.ConfirmReset(ctx, link, "new-password"); err != nil {
		t.Fatal(err) // короткий пароль ссылку не потратил
	}
	if err := s.ConfirmReset(ctx, link, "new-password"); !errors.Is(err, ErrResetExpired) {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, session.RefreshToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("старая сессия должна закрыться:", err)
	}
	if _, err := s.Login(ctx, "a@b.co", "new-password"); err != nil {
		t.Fatal(err)
	}
	store.err = errors.New("redis недоступен")
	for _, email := range []string{"a@b.co", "nobody@b.co"} {
		if err := s.RequestReset(ctx, email); !errors.Is(err, ErrUnavailable) {
			t.Fatal("ответ не должен выдавать, есть ли такой email:", email, err)
		}
	}
}

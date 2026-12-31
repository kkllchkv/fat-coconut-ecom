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
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{users: map[string]User{}, refresh: map[string]string{}}
}

func (f *fakeRepo) CreateUser(_ context.Context, email, hash string) (User, error) {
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

func (f *fakeRepo) ReplaceRefreshToken(_ context.Context, oldHash, newHash []byte, _ time.Time) (string, error) {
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
			svc := New(newFakeRepo(), fakeTokens{}, time.Hour)
			_, err := svc.Register(context.Background(), c.email, c.password)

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
	svc := New(newFakeRepo(), fakeTokens{}, time.Hour)

	user, err := svc.Register(ctx, " Buyer@Example.com ", "password")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "buyer@example.com" || user.PasswordHash == "password" {
		t.Fatalf("email не приведён к нижнему регистру или пароль не захеширован: %+v", user)
	}
	if _, err := svc.Register(ctx, "BUYER@example.com", "password"); !errors.Is(err, ErrEmailTaken) {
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

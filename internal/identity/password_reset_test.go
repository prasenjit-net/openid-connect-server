package identity

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

const (
	resetTestEmail    = "reset@example.com"
	resetTestOriginal = "the original password"
	resetTestChanged  = "a different password"
)

func newResetService(t *testing.T) (*Service, *FileStore) {
	t.Helper()
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Bootstrap(context.Background(), "Admin", resetTestEmail, resetTestOriginal); err != nil {
		t.Fatal(err)
	}
	return service, store
}

func createReset(t *testing.T, service *Service) string {
	t.Helper()
	token, _, err := service.CreatePasswordReset(context.Background(), " Reset@Example.com ", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestPasswordResetWorksOnceAndEndsSessions(t *testing.T) {
	ctx := context.Background()
	service, store := newResetService(t)
	login, err := service.Login(ctx, resetTestEmail, resetTestOriginal, "")
	if err != nil {
		t.Fatal(err)
	}
	other, token := createReset(t, service), createReset(t, service)
	content, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte(token)) || !bytes.Contains(content, []byte(SessionHash(token))) {
		t.Fatal("only the token's hash may be stored")
	}
	var validation ValidationError
	if _, err := service.ResetPassword(ctx, token, "short"); !errors.As(err, &validation) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	if _, err := service.ResetPassword(ctx, token, resetTestChanged); err != nil {
		t.Fatalf("a rejected password must not use up the link: %v", err)
	}
	for name, used := range map[string]string{"used": token, "other outstanding": other, "unknown": "nonsense"} {
		if _, err := service.ResetPassword(ctx, used, "yet another password"); !errors.Is(err, ErrResetLink) {
			t.Errorf("%s link: got %v", name, err)
		}
	}
	if _, err := service.Authenticate(ctx, login.Session.Hash); !errors.Is(err, ErrUnauthorized) {
		t.Errorf("session survived the reset: %v", err)
	}
	if _, err := service.Login(ctx, resetTestEmail, resetTestOriginal, ""); !errors.Is(err, ErrCredentials) {
		t.Errorf("old password still works: %v", err)
	}
	if _, err := service.Login(ctx, resetTestEmail, resetTestChanged, ""); err != nil {
		t.Errorf("new password does not work: %v", err)
	}
}

func TestPasswordResetExpires(t *testing.T) {
	service, _ := newResetService(t)
	token := createReset(t, service)
	service.now = func() time.Time { return time.Now().Add(15*time.Minute + time.Second) }
	if _, err := service.ResetPassword(context.Background(), token, resetTestChanged); !errors.Is(err, ErrResetLink) {
		t.Fatalf("expired link: got %v", err)
	}
}

func TestSecurityChangesInvalidateResetLinks(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(*Service, string) error{
		"password change": func(s *Service, session string) error {
			return s.ChangePassword(ctx, session, resetTestOriginal, "changed while signed in")
		},
		"email change": func(s *Service, session string) error {
			email := "moved@example.com"
			_, err := s.UpdateProfile(ctx, session, ProfileInput{Name: "Admin", Email: &email})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			service, _ := newResetService(t)
			login, err := service.Login(ctx, resetTestEmail, resetTestOriginal, "")
			if err != nil {
				t.Fatal(err)
			}
			token := createReset(t, service)
			if err := change(service, login.Session.Hash); err != nil {
				t.Fatal(err)
			}
			if _, err := service.ResetPassword(ctx, token, resetTestChanged); !errors.Is(err, ErrResetLink) {
				t.Fatalf("link survived: %v", err)
			}
		})
	}
}

func TestPasswordResetNeedsAnActiveAccount(t *testing.T) {
	ctx := context.Background()
	service, store := newResetService(t)
	if _, _, err := service.CreatePasswordReset(ctx, "nobody@example.com", time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown account: got %v", err)
	}
	if err := store.Write(ctx, func(tx Tx) error {
		user, err := tx.UserByEmail(resetTestEmail)
		if err != nil {
			return err
		}
		user.Active = false
		return tx.SaveUser(user)
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.CreatePasswordReset(ctx, resetTestEmail, time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled account: got %v", err)
	}
}

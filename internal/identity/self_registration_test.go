package identity

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

const newcomerEmail = "newcomer@example.com"

func pendingToken(t *testing.T, service *Service, password string) string {
	t.Helper()
	pending, err := service.PrepareRegistration(context.Background(), "Newcomer", " Newcomer@Example.com ", password, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := service.SavePendingRegistration(context.Background(), pending)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestVerifiedRegistration(t *testing.T) {
	ctx := context.Background()
	service, store := newResetService(t)
	attacker := pendingToken(t, service, "password the attacker knows")
	token := pendingToken(t, service, "password the owner chose")
	content, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte(token)) || bytes.Contains(content, []byte("the owner chose")) {
		t.Fatal("stored a plain-text secret")
	}
	if _, err := service.Login(ctx, newcomerEmail, "password the owner chose", ""); !errors.Is(err, ErrCredentials) {
		t.Fatalf("signed in before confirming: %v", err)
	}
	// Following a link from someone else's registration must not be enough.
	if _, err := service.ConfirmRegistration(ctx, attacker, "password the owner chose"); !errors.Is(err, ErrCredentials) {
		t.Fatalf("confirmed without the matching password: %v", err)
	}
	user, err := service.ConfirmRegistration(ctx, token, "password the owner chose")
	if err != nil {
		t.Fatal(err)
	}
	if user.Role != RoleUser || !user.EmailVerified || !user.Active || user.Email != newcomerEmail {
		t.Fatalf("unexpected account %+v", user)
	}
	if _, err := service.Login(ctx, newcomerEmail, "password the owner chose", ""); err != nil {
		t.Fatal(err)
	}
	for name, used := range map[string]string{"used": token, "other": attacker, "unknown": "nonsense"} {
		if _, err := service.ConfirmRegistration(ctx, used, "password the attacker knows"); !errors.Is(err, ErrConfirmationLink) {
			t.Errorf("%s link: %v", name, err)
		}
	}
}

func TestPendingRegistrationExpiresAndNeverBlocksTheAddress(t *testing.T) {
	ctx := context.Background()
	service, _ := newResetService(t)
	token := pendingToken(t, service, "a long safe password")
	if _, err := service.RegisterUnverified(ctx, "Other", newcomerEmail, "another long password"); err != nil {
		t.Fatalf("a pending registration blocked the address: %v", err)
	}
	if _, err := service.ConfirmRegistration(ctx, token, "a long safe password"); !errors.Is(err, ErrConflict) {
		t.Fatalf("confirming must not replace an account: %v", err)
	}
	service.now = func() time.Time { return time.Now().Add(31 * time.Minute) }
	if _, err := service.ConfirmRegistration(ctx, token, "a long safe password"); !errors.Is(err, ErrConfirmationLink) {
		t.Fatalf("expired link: %v", err)
	}
}

func TestRegistrationNeverTouchesExistingAccounts(t *testing.T) {
	ctx := context.Background()
	service, _ := newResetService(t)
	if _, err := service.RegisterUnverified(ctx, "Imposter", "RESET@example.com", "a long safe password"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	pending, err := service.PrepareRegistration(ctx, "Imposter", resetTestEmail, "a long safe password", time.Minute)
	if err != nil {
		t.Fatalf("preparing must not reveal the account: %v", err)
	}
	if token, existing, err := service.SavePendingRegistration(ctx, pending); !errors.Is(err, ErrConflict) || token != "" || existing.Email != resetTestEmail {
		t.Fatalf("unexpected result %q, %+v, %v", token, existing, err)
	}
	if _, err := service.Login(ctx, resetTestEmail, resetTestOriginal, ""); err != nil {
		t.Fatalf("existing account changed: %v", err)
	}
}

func TestRegistrationWaitsForTheFirstAdministrator(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(store, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RegisterUnverified(ctx, "Early", newcomerEmail, "a long safe password"); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("got %v", err)
	}
	if _, err := service.Bootstrap(ctx, "Admin", "admin@example.com", "a long safe password"); err != nil {
		t.Fatal(err)
	}
	if user, err := service.RegisterUnverified(ctx, "Later", newcomerEmail, "a long safe password"); err != nil || user.EmailVerified || user.Role != RoleUser {
		t.Fatalf("got %+v, %v", user, err)
	}
}

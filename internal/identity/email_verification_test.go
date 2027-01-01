package identity

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

type verificationRig struct {
	*Service
	store       *FileStore
	admin, user string // session hashes
	userID      string
}

const verificationTestEmail = "user@example.com"

func newVerificationRig(t *testing.T) verificationRig {
	t.Helper()
	ctx := context.Background()
	service, store := newResetService(t)
	login := func(email, password string) LoginResult {
		t.Helper()
		result, err := service.Login(ctx, email, password, "")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	admin := login(resetTestEmail, resetTestOriginal).Session.Hash
	user, err := service.CreateUser(ctx, admin, UserInput{Name: "User", Email: verificationTestEmail}, resetTestOriginal)
	if err != nil {
		t.Fatal(err)
	}
	return verificationRig{service, store, admin, login(verificationTestEmail, resetTestOriginal).Session.Hash, user.ID}
}

func (r verificationRig) verified(t *testing.T) bool {
	t.Helper()
	user, err := r.GetUser(context.Background(), r.admin, r.userID)
	if err != nil {
		t.Fatal(err)
	}
	return user.EmailVerified
}

func (r verificationRig) sendOwn(t *testing.T) string {
	t.Helper()
	token, _, err := r.CreateEmailVerification(context.Background(), r.user, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (r verificationRig) sendAsAdmin(t *testing.T) string {
	t.Helper()
	token, _, err := r.AdminCreateEmailVerification(context.Background(), r.admin, r.userID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (r verificationRig) expectUse(t *testing.T, name, session, token string, want error) {
	t.Helper()
	if _, err := r.VerifyEmail(context.Background(), session, token); !errors.Is(err, want) {
		t.Fatalf("%s: want %v, got %v", name, want, err)
	}
}

func TestEmailVerificationWorksOnceForItsOwnAccount(t *testing.T) {
	ctx := context.Background()
	r := newVerificationRig(t)
	replaced, token := r.sendOwn(t), r.sendOwn(t)
	content, err := os.ReadFile(r.store.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte(token)) || !bytes.Contains(content, []byte(SessionHash(token))) {
		t.Fatal("only the token's hash may be stored")
	}
	r.expectUse(t, "replaced link", r.user, replaced, ErrVerificationLink)
	r.expectUse(t, "another account", r.admin, token, ErrVerificationAccount)
	r.expectUse(t, "signed out", "", token, ErrUnauthorized)
	if r.verified(t) {
		t.Fatal("a refused link verified the address")
	}
	r.expectUse(t, "own account", r.user, token, nil)
	if !r.verified(t) {
		t.Fatal("the address is not verified")
	}
	r.expectUse(t, "used link", r.user, token, ErrVerificationLink)
	if _, err := r.Authenticate(ctx, r.user); err != nil {
		t.Fatalf("verifying ended the session: %v", err)
	}
	if _, _, err := r.CreateEmailVerification(ctx, r.user, time.Hour); !errors.Is(err, ErrEmailVerified) {
		t.Fatalf("link for a verified address: %v", err)
	}
}

func TestAdminEmailVerificationUnverifiesAtOnce(t *testing.T) {
	ctx := context.Background()
	r := newVerificationRig(t)
	r.expectUse(t, "unverified address", r.user, r.sendAsAdmin(t), nil)
	token := r.sendAsAdmin(t)
	if r.verified(t) {
		t.Fatal("the address is still verified")
	}
	if _, err := r.Authenticate(ctx, r.user); err != nil {
		t.Fatalf("sending a link ended the session: %v", err)
	}
	r.expectUse(t, "verified address", r.user, token, nil)
	if !r.verified(t) {
		t.Fatal("the address is not verified again")
	}

	if _, _, err := r.AdminCreateEmailVerification(ctx, r.user, r.userID, time.Hour); !errors.Is(err, ErrForbidden) {
		t.Fatalf("regular user: %v", err)
	}
	admin, err := r.Authenticate(ctx, r.admin)
	if err != nil {
		t.Fatal(err)
	}
	var validation ValidationError
	if _, _, err := r.AdminCreateEmailVerification(ctx, r.admin, admin.User.ID, time.Hour); !errors.As(err, &validation) {
		t.Fatalf("own account: %v", err)
	}
}

func TestEmailVerificationEnds(t *testing.T) {
	ctx := context.Background()
	r := newVerificationRig(t)
	token := r.sendOwn(t)
	now := r.now
	r.now = func() time.Time { return time.Now().Add(59 * time.Minute) }
	if err := r.ChangePassword(ctx, r.user, resetTestOriginal, resetTestChanged); err != nil {
		t.Fatal(err)
	}
	login := func() string {
		t.Helper()
		result, err := r.Login(ctx, verificationTestEmail, resetTestChanged, "")
		if err != nil {
			t.Fatal(err)
		}
		return result.Session.Hash
	}
	session := login()
	r.now = func() time.Time { return time.Now().Add(61 * time.Minute) }
	r.expectUse(t, "expired link", session, token, ErrVerificationLink)
	r.now = now

	// Ending the sessions must not cancel the link.
	r.user = login()
	token = r.sendOwn(t)
	if err := r.ChangePassword(ctx, r.user, resetTestChanged, resetTestOriginal); err != nil {
		t.Fatal(err)
	}
	result, err := r.Login(ctx, verificationTestEmail, resetTestOriginal, "")
	if err != nil {
		t.Fatal(err)
	}
	r.user = result.Session.Hash
	r.expectUse(t, "after a password change", r.user, token, nil)

	// Changing the email cancels it, even if it is changed back.
	token = r.sendAsAdmin(t)
	for _, email := range []string{"moved@example.com", verificationTestEmail} {
		if _, err := r.UpdateUser(ctx, r.admin, r.userID, UserInput{Name: "User", Email: email, Role: RoleUser, Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	if result, err = r.Login(ctx, verificationTestEmail, resetTestOriginal, ""); err != nil {
		t.Fatal(err)
	}
	r.user = result.Session.Hash
	r.expectUse(t, "after an email change", r.user, token, ErrVerificationLink)

	token = r.sendAsAdmin(t)
	if _, err := r.UpdateUser(ctx, r.admin, r.userID, UserInput{Name: "User", Email: verificationTestEmail, Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	r.expectUse(t, "disabled account", r.user, token, ErrUnauthorized)
	var validation ValidationError
	if _, _, err := r.AdminCreateEmailVerification(ctx, r.admin, r.userID, time.Hour); !errors.As(err, &validation) {
		t.Fatalf("link for a disabled account: %v", err)
	}
}

func TestSavingAUserKeepsEmailVerification(t *testing.T) {
	ctx := context.Background()
	r := newVerificationRig(t)
	yes, no := true, false
	save := func(email string, verified *bool, want bool) {
		t.Helper()
		user, err := r.UpdateUser(ctx, r.admin, r.userID, UserInput{Name: "User", Email: email, EmailVerified: verified, Role: RoleUser, Active: true})
		if err != nil {
			t.Fatal(err)
		}
		if user.EmailVerified != want {
			t.Fatalf("email %s, verified %v: got %v", email, verified, user.EmailVerified)
		}
	}
	r.expectUse(t, "own account", r.user, r.sendOwn(t), nil)
	save(verificationTestEmail, nil, true)
	r.sendAsAdmin(t)
	save(verificationTestEmail, nil, false)
	save(verificationTestEmail, &yes, true)
	save("moved@example.com", nil, false)
	save("again@example.com", &yes, true)
	save("again@example.com", &no, false)
}

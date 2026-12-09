package access

import (
	"errors"
	"net/url"
	"testing"
	"testing/synctest"
	"time"
)

// Model a user returned by the store after the email challenge was issued.
type changedIdentityStore struct {
	IdentityStore
	user User
}

func (s changedIdentityStore) User(id string) (User, bool) { return s.user, id == s.user.ID }
func (s changedIdentityStore) IdentitySettings() IdentitySettings {
	return IdentitySettings{PublicOrigin: "https://panel.example", GitHub: OAuthSettings{Enabled: true, ClientID: "fixture"}}
}

func TestResetProofRechecksVerifiedAddress(t *testing.T) {
	const address = "before@example.test"
	for _, tc := range []struct {
		name, email string
		verified    bool
	}{
		{"replaced", "after@example.test", true}, {"unverified", address, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := User{ID: "reader", Enabled: true, Revision: 3, Email: tc.email, EmailVerified: tc.verified}
			service := NewIdentity(changedIdentityStore{user: u}, nil, nil)
			service.proofs[proofDigest("proof")] = verification{UserID: u.ID, Revision: u.Revision, Email: address, Purpose: "reset", Digest: proofDigest("proof:123456"), Expires: time.Now().Add(time.Minute)}
			err := service.ResetPassword(t.Context(), "proof", "123456", "replacement-password")
			if !errors.Is(err, ErrUserAuthentication) {
				t.Fatalf("stale address accepted or incorrect rejection: %v", err)
			}
		})
	}
}

func TestOAuthStateExpiresAtDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		identity := NewIdentity(changedIdentityStore{}, nil, nil)
		target, err := identity.StartOAuth("github", "", "browser")
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		state := u.Query().Get("state")
		if state == "" {
			t.Fatal("missing state")
		}
		time.Sleep(10 * time.Minute)
		_, linked, err := identity.CompleteOAuth(t.Context(), state, "code", "browser")
		if err == nil || linked {
			t.Fatal("expired state accepted")
		}
		if len(identity.states) != 0 {
			t.Fatal("expired challenge retained")
		}
	})
}

func TestSessionRejectedAfterUserRemoval(t *testing.T) {
	f := &identityFixture{u: User{ID: "reader", Username: "reader", Enabled: true, Revision: 1}}
	users := NewUsers(f)
	if _, _, err := users.OpenSession("reader", 1, "session"); err != nil {
		t.Fatal(err)
	}
	if _, ok := users.Authenticate("session"); !ok {
		t.Fatal("new session rejected")
	}
	f.u = User{}
	if _, ok := users.Authenticate("session"); ok {
		t.Fatal("session survived removal")
	}
}

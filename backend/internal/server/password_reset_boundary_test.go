package server

import (
	"errors"
	"testing"

	"codearts2api/internal/access"
)

// The access precheck and password hashing precede the final Store transaction.
func TestPasswordResetCommitRechecksVerifiedEmail(t *testing.T) {
	s, _, g := mappedFixture(t, nil)
	created := createTestUser(t, s, "reader", g.ID)
	const oldEmail = "before@example.test"
	if err := s.Store.VerifyUserEmail(created.ID, created.Revision, oldEmail); err != nil {
		t.Fatal(err)
	}
	checked, ok := s.Store.UserByEmail(oldEmail)
	if !ok {
		t.Fatal("missing verified user")
	}
	if err := s.Store.VerifyUserEmail(checked.ID, checked.Revision, "after@example.test"); err != nil {
		t.Fatal(err)
	}
	next, err := access.HashAdminPassword("replacement-password")
	if err != nil {
		t.Fatal(err)
	}
	err = s.Store.ResetVerifiedUserPassword(checked.ID, checked.Revision, oldEmail, next)
	if !errors.Is(err, access.ErrUserAuthentication) {
		t.Fatalf("stale proof at commit: %v", err)
	}
	current, ok := s.Store.User(checked.ID)
	if !ok || current.PasswordHash != checked.PasswordHash || current.Revision != checked.Revision || current.Email != "after@example.test" {
		t.Fatal("rejected reset mutated user")
	}
}

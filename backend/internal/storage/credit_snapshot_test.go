package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/codearts"
	"codearts2api/internal/provider"
)

func creditFixture(t *testing.T) (*Store, *accounts.Credits) {
	t.Helper()
	s := testPool(t, 1)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	return s, accounts.NewCredits(s)
}

func nativeBalance(n float64) accounts.CreditOperations {
	return accounts.CreditOperations{Native: func(context.Context, *accounts.Account) (*accounts.CreditInfo, error) {
		return &accounts.CreditInfo{Available: true, Total: 100, Remaining: n, Used: 100 - n,
			Reason: "private", PackageName: "private", PackageURL: "https://private.invalid", SpecCode: "private"}, nil
	}}
}

func assertCredit(t *testing.T, s *Store, expected float64) {
	t.Helper()
	var r creditRecord
	raw := s.st.creditSnapshots["0"].raw
	if json.Unmarshal(raw, &r) != nil || r.Credit.Remaining == nil || *r.Credit.Remaining != expected || bytes.Contains(raw, []byte("private")) {
		t.Fatal("unexpected projected balance")
	}
}

func TestCreditSnapshotDeferredSave(t *testing.T) {
	s, c := creditFixture(t)
	file, err := os.Stat(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	a := s.Account("0")
	for i := range 5 {
		if _, err := c.For(t.Context(), a, true, nativeBalance(float64(i))); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(s.Path())
		if err != nil || !os.SameFile(file, after) {
			t.Fatal("query replaced main state")
		}
	}
	if len(reopenJournal(t, s).st.creditSnapshots) != 0 {
		t.Fatal("query performed a save")
	}
	assertCredit(t, s, 4)
	failure := errors.New("private failure")
	ops := accounts.CreditOperations{Native: func(context.Context, *accounts.Account) (*accounts.CreditInfo, error) { return nil, failure }}
	if _, err := c.For(t.Context(), a, true, ops); err != failure {
		t.Fatal(err)
	}
	if _, err := c.For(t.Context(), a, false, nativeBalance(7)); err != failure {
		t.Fatal("error cache bypassed")
	}
	if _, _, _, ok := c.Snapshot(a.ID); ok {
		t.Fatal("failure treated as success")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	again := reopenJournal(t, s)
	assertCredit(t, again, 4)
	if _, _, ok := accounts.NewCredits(again).Cached(a.ID); ok {
		t.Fatal("disk data renewed query TTL")
	}
	v := again.st.creditSnapshots[a.ID]
	v.at = time.Now().Add(-25 * time.Hour)
	again.st.creditSnapshots[a.ID] = v
	if err := again.Save(); err != nil {
		t.Fatal(err)
	}
	if len(reopenJournal(t, again).st.creditSnapshots) != 0 {
		t.Fatal("expired observation persisted")
	}
}

func TestCreditSnapshotLateRead(t *testing.T) {
	for _, op := range []string{"refresh", "replace", "recreate", "invalidate", "reward", "daily"} {
		t.Run(op, func(t *testing.T) {
			s, c := creditFixture(t)
			a := s.Account("0")
			if _, err := c.For(t.Context(), a, true, nativeBalance(5)); err != nil {
				t.Fatal(err)
			}
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				_, _ = c.For(t.Context(), a, true, accounts.CreditOperations{Native: func(ctx context.Context, a *accounts.Account) (*accounts.CreditInfo, error) {
					close(started)
					select {
					case <-release:
						return nativeBalance(99).Native(ctx, a)
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}})
			}()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("read not started")
			}
			switch op {
			case "refresh":
				if _, err := c.For(t.Context(), a, true, nativeBalance(12)); err != nil {
					t.Fatal(err)
				}
			case "replace", "recreate":
				if op == "recreate" {
					if ok, err := s.RemoveAccountAndSave(a.ID); err != nil || !ok {
						t.Fatal(err)
					}
				}
				replacement := creditReplacement(a)
				if _, err := s.UpsertAccountAndSave(replacement, true); err != nil {
					t.Fatal(err)
				}
				if _, err := c.For(t.Context(), a, true, nativeBalance(6)); !errors.Is(err, accounts.ErrCredentialChanged) {
					t.Fatal("stale account accepted")
				}
			case "invalidate":
				c.Invalidate(a.ID)
			case "reward":
				s.MarkClaimResult(a.ID, "fixture", true, "ok")
			case "daily":
				if err := s.SaveDailyReward(a.ID, "fixture", "claimed", "ok", true, 0); err != nil {
					t.Fatal(err)
				}
				if len(reopenJournal(t, s).st.creditSnapshots) > 0 {
					t.Fatal("reward transaction saved stale balance")
				}
			}
			close(release)
			<-done
			if err := s.Save(); err != nil {
				t.Fatal(err)
			}
			again := reopenJournal(t, s)
			info, _, _, ok := c.Snapshot(a.ID)
			if op == "refresh" {
				if !ok || info.Remaining != 12 {
					t.Fatal("late read won cache")
				}
				assertCredit(t, again, 12)
			} else if ok || len(again.st.creditSnapshots) > 0 {
				t.Fatal("late result revived invalidated balance")
			}
		})
	}
}

func creditReplacement(a *accounts.Account) *accounts.Account {
	next := cloneAccount(a)
	next.NativeCredential = &codearts.Session{AccessKey: "ak0", SecretKey: "replacement"}
	return next
}

func TestCreditSnapshotRollbackAndRotation(t *testing.T) {
	s, c := creditFixture(t)
	a := s.Account("0")
	if _, err := c.For(t.Context(), a, true, nativeBalance(29)); err != nil {
		t.Fatal(err)
	}
	original := s.path
	s.path = filepath.Join(original, "blocked")
	for _, fail := range []func() error{
		func() error { _, err := s.UpsertAccountAndSave(creditReplacement(a), true); return err },
		func() error { _, err := s.RemoveAccountAndSave(a.ID); return err },
		func() error {
			_, err := s.ImportAccountsAndSave([]*accounts.Account{creditReplacement(a), nil})
			return err
		},
		func() error { _, err := s.ImportAccountsAndSave([]*accounts.Account{creditReplacement(a)}); return err },
		func() error { return s.SaveDailyReward(a.ID, "today", "claimed", "ok", true, 0) },
	} {
		if err := fail(); err == nil {
			t.Fatal("expected failure")
		}
		assertCredit(t, s, 29)
		if _, _, ok := c.Cached(a.ID); !ok || s.Account(a.ID).Incarnation != a.Incarnation {
			t.Fatal("rollback lost cache or identity")
		}
	}
	next := &codearts.Session{AccessKey: "rotated"}
	if err := s.CommitAccountSession(a.ID, codearts.StoredSession(a), next); err == nil {
		t.Fatal("expected disk error")
	}
	if codearts.StoredSession(s.Account(a.ID)) != next {
		t.Fatal("lost rotated credential")
	}
	s.path = original
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	assertCredit(t, reopenJournal(t, s), 29)
}

type creditFixtureAdapter struct{ provider.Adapter }

func (creditFixtureAdapter) Credit(context.Context, json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"available":true,"kind":"windows","windows":[{"id":"codex_primary_window","name":"private","unit":"percent","utilization":0}],"balance":{"unit":"credits","amount":"0.00000000000000001"}}`), nil
}

func TestCreditSnapshotProvider(t *testing.T) {
	s, c := creditFixture(t)
	s.UpsertAccount(&accounts.Account{ID: "api", Provider: "chatgpt", Credentials: json.RawMessage(`{"generation":1}`)})
	a := s.Account("api")
	info, err := c.For(t.Context(), a, false, accounts.CreditOperations{Provider: func(context.Context, *accounts.Account) (provider.Adapter, json.RawMessage, error) {
		return creditFixtureAdapter{}, nil, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	*info.Windows[0].Utilization = 25
	*info.Balance.Amount = "99"
	if err := s.CommitProviderCredentials(a.ID, a.Credentials, json.RawMessage(`{"generation":2}`)); err != nil {
		t.Fatal(err)
	}
	again := reopenJournal(t, s)
	raw := again.st.creditSnapshots[a.ID].raw
	var r creditRecord
	if json.Unmarshal(raw, &r) != nil || bytes.Contains(raw, []byte("private")) || *r.Credit.Balance.Amount != "0.00000000000000001" ||
		*r.Credit.Windows[0].Utilization != 0 || r.Credit.Windows[0].Remaining != nil {
		t.Fatal("projection changed optional values")
	}
	for _, id := range []string{"https://private.invalid", strings.Repeat("a", 9000)} {
		info.Windows[0].ID = id
		if projectCredit(a, info, time.Now()) != nil {
			t.Fatal("accepted untrusted window")
		}
	}
	info.Windows[0].ID = "balance"
	for range 250 {
		info.Windows = append(info.Windows, info.Windows[0])
	}
	if projectCredit(a, info, time.Now()) != nil {
		t.Fatal("accepted oversized snapshot")
	}
}

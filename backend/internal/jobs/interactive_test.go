package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/provider"
)

type verifyAdapter struct {
	rewardAdapter
	submits atomic.Int32
	err     error
}

func (v *verifyAdapter) PrepareDaily(context.Context, json.RawMessage, string) (string, error) {
	return "private-ticket", nil
}
func (v *verifyAdapter) SubmitDaily(ctx context.Context, _ json.RawMessage, token, proof string) error {
	v.submits.Add(1)
	until, ok := ctx.Deadline()
	if !ok || time.Until(until) > time.Minute || token != "private-ticket" || proof != "fixture" {
		return errors.New("bad arguments")
	}
	return v.err
}

func TestInteractiveDaily(t *testing.T) {
	for _, mode := range []string{"confirmed", "expired", "verification", "save", "unknown", "disabled", "generation", "replaced", "already", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			st, r, cache := rewardFixture(t)
			a := &accounts.Account{ID: "rc", Provider: provider.Raccoon, ExternalID: "demo", Enabled: true}
			st.UpsertAccount(a)
			status := "verification_required"
			raw := json.RawMessage(`{}`)
			v := &verifyAdapter{rewardAdapter: rewardAdapter{status: func(context.Context) (provider.RewardResult, error) { return provider.RewardResult{State: status}, nil }}}
			ops := RewardOperations{Provider: func(context.Context, *accounts.Account) (provider.Adapter, json.RawMessage, error) {
				return v, raw, nil
			}}
			ask := func(owner, session, proof string) DailyVerification {
				return r.VerifyDaily(t.Context(), ops, a.ID, owner, session, proof)
			}
			ready := ask("admin", "", "")
			if ready.State != "ready" || ready.Session == "" || ready.Session == "private-ticket" {
				t.Fatal("missing ticket")
			}
			if ask("other", ready.Session, "fixture").State != "expired" {
				t.Fatal("wrong owner")
			}
			cache.Store(a.ID, &accounts.CreditInfo{Remaining: 10}, nil)
			want, calls := "claimed", int32(1)
			switch mode {
			case "expired":
				entry, _ := r.interactive.Load(a.ID)
				ticket, ok := entry.(*dailyTicket)
				if !ok {
					t.Fatal("ticket missing")
				}
				ticket.expires = time.Now().Add(-time.Minute)
				want, calls = "expired", 0
			case "verification":
				v.err = provider.ErrDailyVerification
				want = "verification_failed"
			case "save":
				st.fail = true
				want = "save_failed"
			case "unknown":
				v.err = errors.New("private-marker")
				want = "failed"
			case "disabled":
				st.SetAccountEnabled(a.ID, false)
				want, calls = "unavailable", 0
			case "generation":
				raw = json.RawMessage(`{"new":true}`)
				want, calls = "expired", 0
			case "replaced":
				st.UpsertAccount(&accounts.Account{ID: a.ID, Provider: provider.Raccoon, ExternalID: "demo", Enabled: true})
				want, calls = "expired", 0
			case "already":
				status = "already_claimed"
				want, calls = status, 0
			}
			submit := func() DailyVerification { return ask("admin", ready.Session, "fixture") }
			var result DailyVerification
			if mode == "concurrent" {
				done := make(chan DailyVerification, 2)
				for range 2 {
					go func() { done <- submit() }()
				}
				result = <-done
				other := <-done
				if other.State == "claimed" {
					result, other = other, result
				}
				if other.State != "expired" {
					t.Fatal(other)
				}
			} else {
				result = submit()
			}
			if result.State != want || result.Message == "private-marker" {
				t.Fatal(result, want)
			}
			if mode != "disabled" && submit().State != "expired" {
				t.Fatal("replay")
			}
			if v.submits.Load() != calls {
				t.Fatal("unexpected submit count", v.submits.Load())
			}
			success := want == "claimed" || want == "already_claimed"
			if _, _, cached := cache.Cached(a.ID); cached == success || (st.Account(a.ID).LastClaimDate != "") != success {
				t.Fatal("publication order")
			}
		})
	}
}

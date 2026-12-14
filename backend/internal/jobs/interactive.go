package jobs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"codearts2api/internal/provider"
)

const ticketTTL = 5 * time.Minute

type dailyTicket struct {
	owner, day, session, token string
	incarnation                *byte
	generation                 [32]byte
	expires                    time.Time
}

type DailyVerification struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Session string `json:"session_id,omitempty"`
	Message string `json:"message,omitempty"`
}

// VerifyDaily prepares when session and proof are empty. Waiting for the user
// holds no lock. Each submission consumes its ticket before any network call.
func (s *Rewards) VerifyDaily(ctx context.Context, ops RewardOperations, id, owner, session, proof string) DailyVerification {
	out := DailyVerification{ID: id}
	fail := func(state, message string) DailyVerification { out.State = state; out.Message = message; return out }
	expired := func() DailyVerification { return fail("expired", provider.ErrDailyExpired.Error()) }
	if id == "" || owner == "" || (session == "") != (strings.TrimSpace(proof) == "") || len(proof) > 32768 {
		return expired()
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	release, err := s.locks.Acquire(ctx, id)
	if err != nil {
		return fail("failed", "等待超时，请刷新领取状态")
	}
	defer release()
	a := s.store.Account(id)
	if a == nil || a.ProviderID() != provider.Raccoon || !a.Enabled {
		return fail("unavailable", "账号已停用、删除或不支持验证领取")
	}
	day := DateFor(a, time.Now())
	var ticket *dailyTicket
	if session != "" {
		stored, _ := s.interactive.Load(id)
		ticket, _ = stored.(*dailyTicket)
		if ticket == nil || ticket.session != session || ticket.owner != owner {
			return expired()
		}
		s.interactive.Delete(id)
		if day != ticket.day || ticket.incarnation != a.Incarnation || !time.Now().Before(ticket.expires) {
			return expired()
		}
	} else {
		s.interactive.Delete(id)
	}
	if a.LastClaimDate == day {
		out.State = "already_claimed"
		return out
	}
	if ops.Context != nil {
		ctx = ops.Context(ctx, a)
	}
	adapter, raw, err := ops.Provider(ctx, a)
	problem := func(err error) DailyVerification {
		switch {
		case expiredRaccoon(a, err):
			return fail("reauth_required", "请重新授权小浣熊账号")
		case errors.Is(err, provider.ErrDailyExpired):
			return expired()
		case errors.Is(err, provider.ErrDailyVerification):
			return fail("verification_failed", provider.ErrDailyVerification.Error())
		default:
			return fail("failed", "未能确认领取结果，请先刷新领取状态")
		}
	}
	if err != nil {
		return problem(err)
	}
	p, ok := adapter.(provider.InteractiveDaily)
	if !ok {
		return fail("unavailable", "该平台不支持验证领取")
	}
	gen := sha256.Sum256(raw)
	if ticket != nil && ticket.generation != gen {
		return expired()
	}
	current := func() bool {
		live := s.store.Account(id)
		return live != nil && live.Enabled && live.ProviderID() == provider.Raccoon && live.Incarnation == a.Incarnation && live.ExternalID == a.ExternalID && DateFor(live, time.Now()) == day
	}
	status, err := p.DailyStatus(ctx, raw)
	if err != nil {
		return problem(err)
	}
	if !current() {
		return expired()
	}
	switch {
	case status.Confirmed():
		out.State = "already_claimed"
	case status.State == "reauth_required":
		return fail("reauth_required", "请重新授权小浣熊账号")
	case status.State != "verification_required":
		return fail("unavailable", "未确认可领取，请刷新领取状态")
	case ticket == nil:
		token, err := p.PrepareDaily(ctx, raw, day)
		if errors.Is(err, provider.ErrDailyAlreadyClaimed) {
			out.State = "already_claimed"
			break
		}
		if err != nil {
			return problem(err)
		}
		if token == "" || !current() {
			return expired()
		}
		t := &dailyTicket{owner: owner, day: day, session: rand.Text(), token: token, incarnation: a.Incarnation, generation: gen, expires: time.Now().Add(ticketTTL)}
		s.interactive.Store(id, t)
		time.AfterFunc(ticketTTL, func() { s.interactive.CompareAndDelete(id, t) })
		out.State, out.Session = "ready", t.session
		return out
	default:
		if !time.Now().Before(ticket.expires) {
			return expired()
		}
		err = p.SubmitDaily(ctx, raw, ticket.token, proof)
		if errors.Is(err, provider.ErrDailyAlreadyClaimed) {
			out.State = "already_claimed"
		} else if err != nil {
			return problem(err)
		} else {
			out.State = "claimed"
		}
	}
	if !current() {
		return fail("failed", "账号或日期已改变，请核对领取状态")
	}
	if err := s.store.SaveDailyReward(id, day, out.State, "小浣熊已确认今日积分领取", true, 0); err != nil {
		return fail("save_failed", "上游已确认，保存失败，请刷新领取状态")
	}
	s.invalidateCredit(id)
	return out
}

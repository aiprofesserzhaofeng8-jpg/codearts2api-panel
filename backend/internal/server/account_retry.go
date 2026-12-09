package server

import (
	"codearts2api/internal/egress"
	"context"
	"errors"
	"io"
	"net"
	"time"

	"codearts2api/internal/accounts"
	"codearts2api/internal/apierr"
	"codearts2api/internal/catalog"
	"codearts2api/internal/codearts"
	"codearts2api/internal/config"
	"codearts2api/internal/gateway"
	"codearts2api/internal/provider"
)

// Tests replace the wait locally; production uses one interruptible timer.
var waitRetry = gateway.WaitRetry

// withAccountRetry keeps the existing handler entry point. The gateway owns
// control flow; this driver retains atomic Store admission and platform policy.
func (s *Server) withAccountRetry(ctx context.Context, timeout time.Duration, fn func(context.Context, *accounts.Account) error) (*accounts.Account, error) {
	plan := mappedPlan(ctx)
	if len(s.Store.Accounts()) == 0 && (plan == nil || plan.Selection.ID == "") {
		return nil, apierr.NoAccount
	}
	attempts := s.Store.Settings().MaxRetries
	session, _ := ctx.Value(routingSessionKey{}).(string)
	model, _ := ctx.Value(routingModelKey{}).(string)
	unavailable := apierr.NoAccount
	if plan != nil && plan.Selection.ID != "" {
		unavailable = config.ModelFailure(503, "model_sources_unavailable", "此统一模型暂无可调度账号，请检查来源与账号状态")
	}
	driver := &accountRetryDriver{s: s, fn: fn, session: session, model: model, plan: plan}
	account, err := gateway.RunAccountRetry(ctx, gateway.RetryOptions{AttemptFailed: s.attemptFailed, Attempts: attempts, Timeout: timeout, Unavailable: unavailable, Wait: waitRetry}, driver)
	if err != nil && len(driver.rateDeadlines) > 0 && apierr.From(err).Status == 429 {
		now := time.Now().Unix()
		var earliest int64
		for _, deadline := range driver.rateDeadlines {
			if deadline > now && (earliest == 0 || deadline < earliest) {
				earliest = deadline
			}
		}
		if earliest > 0 {
			err = &requestRetryDeadline{error: err, until: earliest}
		}
	}
	return account, err
}

// requestRetryDeadline carries a client hint without changing individual attempt errors.
type requestRetryDeadline struct {
	error
	until int64
}

func (e *requestRetryDeadline) Unwrap() error { return e.error }

type accountRetryDriver struct {
	rateDeadlines  []int64
	s              *Server
	fn             func(context.Context, *accounts.Account) error
	session, model string
	plan           *groupModelPlan
	retriedEmpty   bool
}

func (d *accountRetryDriver) Acquire(ctx context.Context, tried map[string]bool) (gateway.RetryAttempt, error) {
	request := gateway.AdmissionRequest{Session: d.session, Model: d.model, Key: groupKey(ctx), Exclude: tried, Reasoning: reasoningAdmission(ctx)}
	if d.plan != nil {
		request.Unified = d.plan.Selection
		request.Mapped = true
		request.Public = d.plan.Public
		request.Sources = d.plan.IDs
	}
	selected, err := d.s.Admission.Acquire(ctx, request, d.s.checkRequestBudget)
	if err != nil {
		var denied *gateway.AdmissionDenied
		if errors.As(err, &denied) {
			var modelError *config.ModelError
			if errors.As(err, &modelError) {
				return gateway.RetryAttempt{}, modelError
			}
			return gateway.RetryAttempt{}, catalog.ScopeDenied(err)
		}
		return gateway.RetryAttempt{}, err
	}
	acct, release := selected.Account, selected.Release
	d.model = selected.Model
	if acct != nil && d.plan != nil {
		ctx = withRoutingModel(ctx, d.model)
		if c, ok := ctx.Value(usageContextKey{}).(*usageCapture); ok {
			c.selectedModel = d.model
		}
	}
	return gateway.RetryAttempt{Account: acct, Model: d.model, Context: ctx, Release: release}, nil
}

func (d *accountRetryDriver) Execute(a gateway.RetryAttempt, mayRepeat bool) (error, bool) {
	if d.plan != nil {
		if err := d.s.checkRequestBudget(a.Context, a.Model); err != nil {
			return err, false
		}
	}
	return d.s.runAccountAttempt(d.s.accountContext(a.Context, a.Account), a.Account, a.Model, d.fn, mayRepeat)
}

func (d *accountRetryDriver) Succeeded(a gateway.RetryAttempt) {
	d.s.Store.MarkModelResult(a.Account.ID, a.Model, true, "", 0)
	d.s.Store.MarkAccountResult(a.Account.ID, true, "")
}

func (d *accountRetryDriver) Canceled(a gateway.RetryAttempt) {
	d.s.Store.ForgetSession(d.session, a.Account.ID)
}

func (d *accountRetryDriver) Failed(a gateway.RetryAttempt, err error) gateway.RetryDecision {
	var empty *provider.EmptyCompletion
	if errors.As(err, &empty) {
		// An empty turn says nothing about the health of this account/model.
		// Re-enter normal admission at most once, using the existing attempt
		// budget. A reported charge stays with this attempt.
		usage := requestUsage(a.Context)
		if d.retriedEmpty || usage.InputTokens > 0 || usage.OutputTokens > 0 {
			return gateway.RetryDecision{Stop: true}
		}
		d.retriedEmpty = true
		return gateway.RetryDecision{Backoff: true}
	}
	if egress.Failure(err) != nil {
		d.s.Store.ForgetSession(d.session, a.Account.ID)
		return gateway.RetryDecision{Exclude: true}
	}
	var external *provider.Error
	if errors.As(err, &external) {
		d.s.providerAccountError(a.Context, a.Account, a.Model, err)
		if external.Status == 429 && external.RetryAt > 0 {
			d.rateDeadlines = append(d.rateDeadlines, external.RetryAt)
		}
		if external.ContentBlocked || !external.AccountFault && (external.Status == 400 || external.Status == 422 || external.Status == 403) {
			return gateway.RetryDecision{Stop: true}
		}
		return gateway.RetryDecision{Exclude: true}
	}
	d.s.Store.ForgetSession(d.session, a.Account.ID)
	var idle idleTimeout
	if errors.As(err, &idle) {
		return gateway.RetryDecision{Backoff: true, Exclude: true}
	}
	var transport *provider.TransportError
	var network net.Error
	if errors.As(err, &transport) || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		// Connectivity is not an account failure or upstream rate limit. Release
		// already ran; allow the next request to try normally without clearing
		// health or restarting the process. Bound retries by the existing budget.
		return gateway.RetryDecision{Backoff: true, Exclude: d.plan != nil && d.plan.Selection.ID != ""}
	}
	if codearts.IsCreditExhausted(err) {
		until := d.s.Store.CooldownAccount(a.Account.ID, "CodeArts 积分耗尽", d.s.Store.Settings().Pool.BreakerCooldownSec)
		d.s.logCooldown(a.Context, "account_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
		d.s.persist()
		return gateway.RetryDecision{Exclude: true}
	}
	var native *codearts.UpstreamError
	if a.Model != "" && errors.As(err, &native) && native.RetryAt > 0 {
		limited := native.Status == 429
		if limited {
			d.rateDeadlines = append(d.rateDeadlines, native.RetryAt)
		}
		until := d.s.Store.MarkModelFailure(a.Account.ID, a.Model, "上游限流或暂时不可用", 0, native.RetryAt, limited)
		d.s.logCooldown(a.Context, "model_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
		d.s.persist()
		return gateway.RetryDecision{Exclude: true}
	}
	if codearts.IsTransientUpstream(err) {
		cooldown := d.s.Store.Settings().Pool.RateCooldownSec
		if apierr.From(err).Status >= 500 {
			cooldown = min(cooldown, 5)
		}
		if a.Model == "" {
			until := d.s.Store.CooldownAccount(a.Account.ID, "上游限流或暂时不可用", cooldown)
			d.s.logCooldown(a.Context, "account_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
		} else {
			until := d.s.Store.MarkModelResult(a.Account.ID, a.Model, false, "上游限流或暂时不可用", cooldown)
			d.s.logCooldown(a.Context, "model_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
		}
		d.s.persist()
		return gateway.RetryDecision{Backoff: true}
	}
	if a.Model != "" && modelUnavailable(err) {
		until := d.s.Store.MarkModelResult(a.Account.ID, a.Model, false, "上游模型暂不可用", d.s.Store.Settings().Pool.BreakerCooldownSec)
		d.s.logCooldown(a.Context, "model_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
		d.s.persist()
		return gateway.RetryDecision{Exclude: true}
	}
	if codearts.IsClientRequestError(err) {
		return gateway.RetryDecision{Stop: true}
	}
	until := d.s.Store.MarkAccountResultUntil(a.Account.ID, false, err.Error())
	d.s.logCooldown(a.Context, "account_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
	if codearts.IsCredentialsError(err) {
		until := d.s.Store.CooldownAccount(a.Account.ID, "凭据失效，请重新登录", d.s.Store.Settings().Pool.BreakerCooldownSec)
		d.s.logCooldown(a.Context, "account_cooldown", eventSource{a.Account.ProviderID(), a.Account.ID, a.Model}, err, until)
	}
	d.s.persist()
	return gateway.RetryDecision{Exclude: true}
}

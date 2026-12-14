package provider

import (
	"context"
	"encoding/json"
	"errors"
)

var (
	ErrDailyAlreadyClaimed = errors.New("今日积分已领取")
	ErrDailyExpired        = errors.New("验证已过期，请重新发起")
	ErrDailyVerification   = errors.New("验证未通过，请重新发起")
)

// InteractiveDaily is optional. Only the user can supply the challenge proof.
type InteractiveDaily interface {
	DailyRewards
	PrepareDaily(context.Context, json.RawMessage, string) (string, error)
	SubmitDaily(context.Context, json.RawMessage, string, string) error
}

package accounts

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"codearts2api/internal/provider"
)

var ErrChannelSave = errors.New("保存渠道失败，请检查存储状态")

type ChannelAdapter interface {
	ConfigureChannel(id, base, key string, previous json.RawMessage) (json.RawMessage, error)
	ChannelBase(json.RawMessage) string
	Models(context.Context, json.RawMessage) ([]provider.Model, error)
}

type ChannelStore interface {
	Account(string) *Account
	UpsertAccountAndSave(*Account, bool) (bool, error)
	CommitAccountConfiguration(string, json.RawMessage, json.RawMessage) error
}

type ChannelInput struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Base   string `json:"base_url"`
	Key    string `json:"api_key"`
	Direct bool   `json:"direct"`
}

// prepareChannel validates an admin-supplied destination without doing I/O.
// An existing channel may change only its key, never the credential destination.
func prepareChannel(store ChannelStore, adapter ChannelAdapter, in ChannelInput) (*Account, json.RawMessage, error) {
	invalid := func(msg string) error { return &provider.Error{Status: 400, Message: msg} }
	name := strings.TrimSpace(in.Name)
	var a *Account
	if !in.Direct {
		return nil, nil, invalid("请确认使用公网 HTTPS 直连")
	}
	if in.ID == "" {
		if name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, nil, invalid("请填写 1–80 个字符的渠道名称")
		}
		id := "c_" + rand.Text()
		a = &Account{ID: id, Scope: id, ExternalID: id, Provider: provider.Custom, Name: name, Enabled: true, Source: "manual", Status: "ok"}
	} else {
		a = store.Account(in.ID)
		if a == nil || a.ProviderID() != provider.Custom || a.ID != a.Scope || a.ProxyID != "" || in.Name != "" || in.Base != "" {
			return nil, nil, invalid("只能为已有直连渠道更换密钥")
		}
	}
	raw, err := adapter.ConfigureChannel(a.ID, in.Base, in.Key, a.Credentials)
	if err != nil {
		return nil, nil, err
	}
	return a, raw, nil
}

// NewChannelDraft validates locally. A client cannot select an existing account.
func NewChannelDraft(adapter ChannelAdapter, in ChannelInput) (*Account, error) {
	if in.ID != "" {
		return nil, &provider.Error{Status: 400, Message: "新渠道不能指定账号 ID"}
	}
	a, raw, err := prepareChannel(nil, adapter, in)
	if err != nil {
		return nil, err
	}
	a.Credentials = raw
	return a, nil
}

// SaveChannel checks directory access, never proof of identity or billable
// inference. A server-issued ID remains stable across key changes.
func SaveChannel(ctx context.Context, store ChannelStore, adapter ChannelAdapter, in ChannelInput) (*Account, []provider.Model, error) {
	a, raw, err := prepareChannel(store, adapter, in)
	if err != nil {
		return nil, nil, err
	}
	rows, err := adapter.Models(ctx, raw)
	if err != nil {
		return nil, nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, &provider.Error{Status: 400, Message: "上游目录为空，请检查地址及密钥的模型权限"}
	}
	if in.ID == "" {
		a.Credentials = raw
		_, err = store.UpsertAccountAndSave(a, false)
	} else {
		err = store.CommitAccountConfiguration(a.ID, a.Credentials, raw)
		a.Credentials = raw
	}
	if err != nil {
		if errors.Is(err, ErrCredentialChanged) {
			return nil, nil, &provider.Error{Status: 409, Message: "渠道已变化，请重新打开"}
		}
		return nil, nil, ErrChannelSave
	}
	return a, rows, nil
}

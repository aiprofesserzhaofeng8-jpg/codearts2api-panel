// Package provider defines the upstream boundary. Protocol conversion, accounts,
// scheduling, pricing and UI remain gateway responsibilities.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const CodeArts = "codearts"
const WorkBuddy = "workbuddy"
const Trae = "trae"
const Qoder = "qoder"
const Kiro = "kiro"
const ChatGPT = "chatgpt"
const Claude = "claude"
const TeleAgent = "teleagent"
const MobileClaw = "mobileclaw"
const DeepSeek = "deepseek"
const Zhipu = "zhipu"
const Kimi = "kimi"
const MiniMax = "minimax"
const Gemini = "gemini"
const Antigravity = "antigravity"
const Grok = "grok"
const OpenCode = "opencode"
const CommandCode = "commandcode"
const Cline = "cline"
const TypeSafe = "typesafe"
const Bedrock = "bedrock"
const Vertex = "vertex"
const AWSQuick = "awsquick"
const OfficeAce = "officeace"
const Raccoon = "raccoon"

type Model struct {
	Reasoning          *ReasoningCapability `json:"reasoning_control,omitempty"`
	CatalogKind        string               `json:"-"` // Non-live catalog origin, when supplied by the adapter.
	SyncedOwners       map[string]bool      `json:"-"` // Immutable account IDs for administrator-published sources.
	SupportedProtocols []Protocol           `json:"supported_protocols,omitempty"`
	ID                 string               `json:"id"`
	Name               string               `json:"name"`
	Context            int                  `json:"context"`
	MaxOutput          int                  `json:"max_output"`
	Desc               string               `json:"description"`
	Source             string               `json:"source"`
	Credit             string               `json:"credit,omitempty"`
	StreamOnly         bool                 `json:"stream_only,omitempty"`
	Provider           string               `json:"provider,omitempty"`
	Scope              string               `json:"scope,omitempty"`
	UpstreamID         string               `json:"upstream_id,omitempty"`
	// Empty means unknown; never infer image support from a model's name.
	ImagePassthrough bool   `json:"-"` // Client may submit images for an upstream decision.
	ImageInput       string `json:"image_input,omitempty"`
	ToolCalling      string `json:"tool_calling,omitempty"`
	// Projection-only native specification; provider observations stay separate.
	NativeModel *NativeModelContract `json:"native_model,omitempty"`
	// Reference limits only supplement client templates, never upstream bounds
	// or image/tool support. Immutable after publication in the model directory.
	ClientReference *ClientReference `json:"-"`
}

type ClientReference struct {
	Declared        *ReasoningControl `json:"declared,omitempty"`
	ModelID         string
	ContextWindow   int
	MaxOutputTokens int
	Reference       string
}

type NativeModelContract struct {
	ContextLabel   string `json:"context_label,omitempty"`
	MaxOutputLabel string `json:"max_output_label,omitempty"`
	ID             string `json:"id"`
	ImageInput     string `json:"image_input"`
	ToolCalling    string `json:"tool_calling"`
	Reference      string `json:"reference"`
	VerifiedAt     string `json:"verified_at"`
}

func (m Model) InputModalities() []string {
	if m.ImageInput == "supported" || (m.ImageInput == "" && m.ImagePassthrough) {
		return []string{"text", "image"}
	}
	if m.ImageInput == "unsupported" {
		return []string{"text"}
	}
	return nil
}

type Identity struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	ExpiresAt  int64  `json:"expires_at"`
	HasRefresh bool   `json:"has_refresh"`
	// NonExpiring is for static API keys; ExpiresAt remains zero, not a fake date.
	NonExpiring bool `json:"non_expiring,omitempty"`
}
type Descriptor struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Scopes    []string `json:"scopes"`
	Login     bool     `json:"browser_login"`
	Reason    string   `json:"reason,omitempty"`
}
type Request struct {
	InboundProtocol    Protocol
	Protocol           Protocol
	SupportedProtocols []Protocol
	ReasoningEfforts   []string
	ReasoningField     string
	Model              string
	Body               []byte
	SessionID          string
	RequestID          string
	// ContextWindow is the selected catalog model's input window. Adapters may
	// use it only for client-facing context estimates, never for billing.
	ContextWindow int
}
type Login struct {
	QRCode    string
	ExpiresAt int64
	State     string
	URL       string
	// HelperChallenge binds a local browser helper result to this staged login.
	// It never authorizes a public callback or an account save.
	HelperChallenge string
}
type Adapter interface {
	Describe() Descriptor
	Normalize(json.RawMessage) (json.RawMessage, Identity, error)
	Refresh(context.Context, json.RawMessage) (json.RawMessage, error)
	Models(context.Context, json.RawMessage) ([]Model, error)
	Credit(context.Context, json.RawMessage) (json.RawMessage, error)
}

// Streaming is optional: native decision providers do not implement fake chat.
type Streaming interface {
	Stream(context.Context, json.RawMessage, Request, func([]byte) error) error
}
type DecisionUsage struct {
	Known        bool  `json:"known"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}
type DecisionResult struct {
	Body  json.RawMessage
	Model string
	Usage DecisionUsage
}
type Decision interface {
	ValidateDecision([]byte) (string, error)
	Decide(context.Context, json.RawMessage, []byte) (*DecisionResult, error)
}
type BrowserLogin interface {
	BeginLogin(context.Context, string) (Login, error)
	CheckLogin(context.Context, string, string) (json.RawMessage, bool, error)
}

// DeviceBrowserLogin binds authorization to device identifiers supplied by the user.
type DeviceBrowserLogin interface {
	BeginLoginWithDevice(context.Context, string, string, string) (Login, error)
}

// ErrLoginCallbackConflict identifies an attempt to replace a submitted authorization code.
var ErrLoginCallbackConflict = errors.New("本次授权已提交过其他授权码；如兑换失败，请重新生成登录链接")

// CallbackLogin supports providers that return credentials to a browser's
// loopback redirect instead of a remotely pollable device state.
type LoginReleaser interface{ ReleaseLogin(string) }
type CallbackLogin interface {
	CheckCallback(context.Context, string, string, string) (json.RawMessage, bool, error)
}
type Registry struct {
	mu       sync.RWMutex
	adapters map[string]Adapter
}

func NewRegistry() *Registry { return &Registry{adapters: map[string]Adapter{}} }
func (r *Registry) Register(a Adapter) error {
	d := a.Describe()
	if d.ID == "" || strings.Contains(d.ID, "/") {
		return fmt.Errorf("invalid provider id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.adapters[d.ID]; ok {
		return fmt.Errorf("provider already registered")
	}
	r.adapters[d.ID] = a
	return nil
}
func (r *Registry) Get(id string) (Adapter, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.adapters[id]
	return a, ok
}

// Unqualified model IDs retain the legacy CodeArts meaning. Explicit prefixes
// can never fall back to another upstream when resolution fails.
func ParseModel(id string) (name, scope, model string) {
	p := strings.SplitN(id, "/", 3)
	if len(p) == 1 {
		return CodeArts, "", id
	}
	if p[0] == CodeArts {
		return CodeArts, "", strings.TrimPrefix(id, CodeArts+"/")
	}
	if len(p) == 3 {
		return p[0], p[1], p[2]
	}
	return p[0], "", p[1]
}
func ModelID(name, scope, id string) string {
	if name == CodeArts || name == "" {
		return id
	}
	return name + "/" + scope + "/" + id
}

type Error struct {
	RetryAt        int64 // Explicit upstream retry time; zero means unknown, not a quota reset.
	ContentBlocked bool
	Pending        bool
	Status         int
	Code           string
	Message        string
	AccountFault   bool
}

func (e *Error) Error() string       { return e.Message }
func (e *Error) PromptBlocked() bool { return e.ContentBlocked }

func (r *Registry) List() []Descriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Descriptor, 0, len(r.adapters))
	for _, a := range r.adapters {
		out = append(out, a.Describe())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// DailyRewards is optional. Status queries must not claim rewards.
type RewardResult struct {
	State               string   `json:"state"` // claimable, claimed, already_claimed, unavailable, unknown
	Message             string   `json:"message"`
	Credits             *float64 `json:"credits,omitempty"`
	NextClaimAt         int64    `json:"next_claim_at,omitempty"`
	InteractiveRequired bool     `json:"interactive_required,omitempty"`
	// Notices are upstream-advertised activities, not claim permissions.
	Notices []RewardNotice `json:"notices,omitempty"`
}

type CaptchaConfig struct {
	Engine   string `json:"engine"`
	Protocol string `json:"protocol"`
	Region   string `json:"region"`
	Prefix   string `json:"prefix"`
	SceneID  string `json:"scene_id"`
}

type InteractiveClaimSession struct {
	AlreadyClaimed bool          `json:"already_claimed,omitempty"`
	ClaimToken     string        `json:"claim_token,omitempty"`
	BusinessDate   string        `json:"business_date,omitempty"`
	Points         float64       `json:"points,omitempty"`
	Message        string        `json:"message,omitempty"`
	Captcha        CaptchaConfig `json:"captcha,omitempty"`
}

type InteractiveClaimOutcome struct {
	Claimed          bool    `json:"claimed,omitempty"`
	AlreadyClaimed   bool    `json:"already_claimed,omitempty"`
	NeedCaptchaRetry bool    `json:"need_captcha_retry,omitempty"`
	TokenExpired     bool    `json:"token_expired,omitempty"`
	Busy             bool    `json:"busy,omitempty"`
	Code             int     `json:"code,omitempty"`
	GrantedPoints    float64 `json:"granted_points,omitempty"`
	AvailablePoints  float64 `json:"available_points,omitempty"`
	ExpireAt         string  `json:"expire_at,omitempty"`
	Message          string  `json:"message,omitempty"`
}

// InteractiveDailyRewards is implemented by providers whose daily reward
// requires user-completed human verification in the admin's local browser.
type InteractiveDailyRewards interface {
	PrepareInteractiveClaim(context.Context, json.RawMessage) (InteractiveClaimSession, error)
	SubmitInteractiveClaim(context.Context, json.RawMessage, string, string) (InteractiveClaimOutcome, error)
}

type RewardNotice struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

func (r RewardResult) Confirmed() bool { return r.State == "claimed" || r.State == "already_claimed" }

type DailyRewards interface {
	DailyStatus(context.Context, json.RawMessage) (RewardResult, error)
	ClaimDaily(context.Context, json.RawMessage) (RewardResult, error)
}

// Search is an optional provider capability, independent from model inference.
type SearchRequest struct {
	Query                                                string
	MaxResults                                           int
	SessionID, RequestID, ConversationRequestID, TraceID string
}
type SearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}
type SearchOutcome struct {
	Query        string         `json:"query"`
	Results      []SearchResult `json:"results"`
	TotalResults int            `json:"total_results"`
}
type Searcher interface {
	Search(context.Context, json.RawMessage, SearchRequest) (*SearchOutcome, error)
}

// AlphaSearcher is the optional native Codex standalone-search transport.
// Credentials are borrowed; routing, reservations and accounting stay outside.
type AlphaSearcher interface {
	AlphaSearch(context.Context, json.RawMessage, AlphaSearchRequest) (json.RawMessage, error)
}

// AlphaSearchRequest carries only the client identity fields required by Codex search.
type AlphaSearchRequest struct {
	Request
	ClientVersion, Originator, UserAgent, TurnMetadata string
}

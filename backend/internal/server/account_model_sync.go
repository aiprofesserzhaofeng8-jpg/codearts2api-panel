package server

import (
	"codearts2api/internal/accounts"
	"codearts2api/internal/catalog"
	"codearts2api/internal/provider"
	"codearts2api/internal/storage"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"
)

func (s *Server) accountCatalogModels(ctx context.Context, a *accounts.Account) ([]provider.Model, error) {
	ctx = s.accountContext(ctx, a)
	if a.ProviderID() == provider.CodeArts {
		return s.catalogRefreshOperations().Native(ctx, a)
	}
	adapter, raw, err := s.providerCredentials(ctx, a)
	if err != nil {
		return nil, err
	}
	if special, ok := adapter.(interface {
		AccountCatalog(context.Context, json.RawMessage) ([]provider.Model, error)
	}); ok {
		return special.AccountCatalog(ctx, raw)
	}
	return adapter.Models(ctx, raw)
}

// A preview is private to the administrator session and the exact account and
// snapshot generations used during discovery. Model metadata never comes from the browser.
type modelPreview struct {
	id, owner string
	target    storage.ModelSyncTarget
	snapshot  *accounts.ModelSnapshot
	expires   time.Time
}

func (s *Server) handleAccountModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != "GET" && r.Method != "POST" {
		writeErr(w, 405, "仅支持 GET 和 POST", "invalid_request_error")
		return
	}
	id := r.URL.Query().Get("id")
	a := s.Store.Account(id)
	if a == nil {
		writeErr(w, 404, "账号不存在", "invalid_request_error")
		return
	}
	if a.ProviderID() != provider.CodeArts {
		if s.Providers == nil {
			writeErr(w, 503, "上游适配器尚未就绪", "server_error")
			return
		}
		if _, ok := s.Providers.Get(a.ProviderID()); !ok {
			writeErr(w, 400, "该平台尚未接入", "invalid_request_error")
			return
		}
	}
	if r.Method == "GET" {
		_, v := s.Store.ModelSyncTarget(id)
		writeJSON(w, 200, map[string]any{"snapshot": v})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	release, err := s.modelSyncLocks.Acquire(ctx, id)
	if err != nil {
		writeErr(w, 408, "等待账号同步超时", "timeout")
		return
	}
	defer release()
	target, old := s.Store.ModelSyncTarget(id)
	action := r.URL.Query().Get("action")
	if a.ProviderID() == provider.Custom && action != "preview" && action != "save" {
		writeErr(w, 400, "自定义渠道请先预览再保存", "invalid_request_error")
		return
	}
	if action == "save" {
		s.saveModelDraft(w, r, id, target, old)
		return
	}
	if action == "preview" {
		if old != nil && r.URL.Query().Get("restore") == "1" {
			old.Excluded = nil
		}
	} else if action != "" {
		var input struct {
			Model      string    `json:"model_id"`
			ObservedAt time.Time `json:"observed_at"`
		}
		if !decodeUserBodyLimit(w, r, &input, 16<<10) {
			return
		}
		if old == nil || !a.Enabled || input.ObservedAt.IsZero() || !input.ObservedAt.Equal(old.List.ObservedAt) {
			writeErr(w, 409, "目录已变化，请重新打开", "conflict")
			return
		}
		switch action {
		case "remove":
			if input.Model == "" || !removeSyncedModel(old, input.Model) {
				writeErr(w, 404, "账号目录中没有该模型", "invalid_request_error")
				return
			}
			writeModelSnapshot(w, old, s.Store.SaveModelSnapshot(target, old))
			return
		case "restore":
			// Clear exclusions only in this private copy. Failed syncs leave storage intact.
			old.Excluded = nil
		default:
			writeErr(w, 400, "无效的目录操作", "invalid_request_error")
			return
		}
	}
	got, err := s.Catalog.DiscoverAccountModels(ctx, id, s.accountCatalogModels)
	if err != nil {
		if errors.Is(err, accounts.ErrNoAccount) {
			writeErr(w, 409, "账号已删除或停用", "invalid_request_error")
			return
		}
		msg := "上游目录读取失败"
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "上游目录读取超时"
		}
		writeErr(w, 502, msg, "upstream_error")
		return
	}
	s.prepareAccountModels(w, r, id, action, target, old, got)
}

func (s *Server) prepareAccountModels(w http.ResponseWriter, r *http.Request, id, action string, target storage.ModelSyncTarget, old *accounts.ModelSnapshot, got *catalog.AccountModelList) {
	var prev *catalog.AccountModelList
	if old != nil {
		prev = (*catalog.AccountModelList)(&old.List)
		if len(old.Excluded) != 0 {
			excluded := make(map[string]bool, len(old.Excluded))
			for _, modelID := range old.Excluded {
				excluded[modelID] = true
			}
			got.Models = slices.DeleteFunc(got.Models, func(m accounts.ModelObservation) bool { return excluded[m.ID] })
		}
	}
	delta, err := got.Diff(prev)
	if err != nil {
		writeErr(w, 409, err.Error(), "conflict")
		return
	}
	snapshot := &accounts.ModelSnapshot{List: accounts.ModelList(*got), First: old == nil, Delta: delta}
	if old != nil {
		snapshot.Published = old.Published
		snapshot.Excluded = old.Excluded
	}
	if snapshot.Published == nil {
		snapshot.Published = make(map[string]accounts.ModelObservation)
	}
	for _, m := range got.Models {
		if got.Kind != "live" {
			break
		}
		full := provider.ModelID(got.Provider, got.Scope, m.ID)
		_, base := s.Reg.ResolveRaw(full)
		if !base || s.Store.IsPublishedModel(full) {
			snapshot.Published[m.ID] = m
		}
	}
	if action == "preview" {
		const ttl = 10 * time.Minute
		draft := &modelPreview{id: rand.Text(), owner: loginBinding(r), target: target, snapshot: snapshot, expires: time.Now().Add(ttl)}
		s.modelPreviews.Store(id, draft)
		// Avoid retaining superseded snapshots in timer closures.
		token := draft.id
		time.AfterFunc(ttl, func() {
			if value, ok := s.modelPreviews.Load(id); ok && value.(*modelPreview).id == token {
				s.modelPreviews.CompareAndDelete(id, value)
			}
		})
		writeJSON(w, 200, map[string]any{"account_id": id, "snapshot": snapshot, "preview_id": draft.id})
		return
	}
	writeModelSnapshot(w, snapshot, s.Store.SaveModelSnapshot(target, snapshot))
}

// Called under modelSyncLocks. Apply the whole edit in one storage transaction.
func (s *Server) saveModelDraft(w http.ResponseWriter, r *http.Request, id string, target storage.ModelSyncTarget, old *accounts.ModelSnapshot) {
	var input struct {
		PreviewID  string    `json:"preview_id"`
		ObservedAt time.Time `json:"observed_at"`
		Remove     []string  `json:"remove_ids"`
	}
	if !decodeUserBodyLimit(w, r, &input, 256<<10) {
		return
	}
	snapshot := old
	if input.PreviewID != "" {
		value, _ := s.modelPreviews.Load(id)
		draft, _ := value.(*modelPreview)
		if draft == nil || draft.id != input.PreviewID || draft.owner != loginBinding(r) || draft.target != target || !time.Now().Before(draft.expires) {
			writeErr(w, 409, "预览已失效，请重新同步", "conflict")
			return
		}
		snapshot = draft.snapshot.Clone()
	} else if old == nil || len(input.Remove) == 0 || input.ObservedAt.IsZero() || !input.ObservedAt.Equal(old.List.ObservedAt) {
		writeErr(w, 409, "目录已变化，请重新打开", "conflict")
		return
	}
	for _, model := range input.Remove {
		if model == "" || !removeSyncedModel(snapshot, model) {
			writeErr(w, 400, "账号目录中没有该模型", "invalid_request_error")
			return
		}
	}
	err := s.Store.SaveModelSnapshot(target, snapshot)
	if err == nil {
		s.modelPreviews.Delete(id)
	}
	writeModelSnapshot(w, snapshot, err)
}

// Only withdraw the selected account's contribution. Other owners and the
// platform's built-in catalog are independent of this snapshot.
func removeSyncedModel(snapshot *accounts.ModelSnapshot, id string) bool {
	before := len(snapshot.List.Models)
	snapshot.List.Models = slices.DeleteFunc(snapshot.List.Models, func(m accounts.ModelObservation) bool { return m.ID == id })
	if len(snapshot.List.Models) == before {
		return false
	}
	delete(snapshot.Published, id)
	snapshot.Excluded = append(snapshot.Excluded, id)
	match := func(value string) bool { return value == id }
	snapshot.Delta.Added = slices.DeleteFunc(snapshot.Delta.Added, match)
	snapshot.Delta.Retained = slices.DeleteFunc(snapshot.Delta.Retained, match)
	return true
}

func writeModelSnapshot(w http.ResponseWriter, snapshot *accounts.ModelSnapshot, err error) {
	if err != nil {
		if errors.Is(err, accounts.ErrCredentialChanged) {
			writeErr(w, 409, err.Error(), "conflict")
		} else {
			writeErr(w, 500, "快照保存失败", "server_error")
		}
		return
	}
	writeJSON(w, 200, map[string]any{"snapshot": snapshot})
}

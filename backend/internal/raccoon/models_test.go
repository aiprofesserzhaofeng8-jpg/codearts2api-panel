package raccoon

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"codearts2api/internal/provider"
)

func TestModelsNoFallbackAndStrictCapabilityDeclarations(t *testing.T) {
	jwt := makeTestJWT(map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix()), "sub": "u1"})
	rawCred := json.RawMessage(`{"access_token":"` + jwt + `","uid":"u1"}`)

	t.Run("missing_limits_and_capabilities_stay_unknown_without_fallback_or_tag_guessing", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != LLMPrefix+CatalogPath {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			// Synthetic catalog fixture verifying that missing fields are not filled from
			// hardcoded tables or inferred from tags/names.
			if _, err := io.WriteString(w, `{
				"code": 0,
				"data": {
					"default_model": "raccoon-chat-ml-5-5",
					"categories": [{
						"type": "chat",
						"models": [
							{
								"name": "sn-qwen4-max",
								"display_name": "Qwen4-Max",
								"tags": ["vision", "多模态", "视觉", "image"]
							},
							{
								"name": "sn-vision-explicit",
								"display_name": "Vision Explicit",
								"support_image": true,
								"support_tool": true,
								"params": {
									"context_window": 131072,
									"max_tokens": 32768
								}
							},
							{
								"name": "sn-text-explicit",
								"display_name": "Text Explicit",
								"support_image": false,
								"support_tool": false
							},
							{
								"name": "sn-modalities-image",
								"display_name": "Modalities Image",
								"params": {
									"input_modalities": ["text", "image"]
								}
							}
						]
					}]
				}
			}`); err != nil {
				t.Errorf("write catalog: %v", err)
			}
		}))
		defer srv.Close()

		c := New()
		c.Origin = srv.URL
		c.HTTP = srv.Client()

		models, err := c.Models(context.Background(), rawCred)
		if err != nil {
			t.Fatalf("Models failed: %v", err)
		}
		byID := make(map[string]provider.Model, len(models))
		for _, m := range models {
			byID[m.ID] = m
		}

		// Model with only tags (including "vision"/"多模态"/"视觉"/"image") and no limits:
		// Context/MaxOutput must remain 0, ImageInput/ToolCalling must remain "" (unknown).
		tagOnly, ok := byID["sn-qwen4-max"]
		if !ok {
			t.Fatal("missing sn-qwen4-max")
		}
		if tagOnly.Context != 0 || tagOnly.MaxOutput != 0 {
			t.Fatalf("expected unknown limits (0/0), got %d/%d", tagOnly.Context, tagOnly.MaxOutput)
		}
		if tagOnly.ImageInput != "" {
			t.Fatalf("tags must not infer ImageInput, got %q", tagOnly.ImageInput)
		}
		if tagOnly.ToolCalling != "" {
			t.Fatalf("missing tool field must keep ToolCalling unknown, got %q", tagOnly.ToolCalling)
		}
		if tagOnly.Credit != "" {
			t.Fatalf("missing billing multiplier must keep Credit empty, got %q", tagOnly.Credit)
		}

		// Unlisted default_model must not get fabricated limits, credit, or capabilities.
		defModel, ok := byID["raccoon-chat-ml-5-5"]
		if !ok {
			t.Fatal("missing default_model entry")
		}
		if defModel.Context != 0 || defModel.MaxOutput != 0 || defModel.Credit != "" || defModel.ImageInput != "" || defModel.ToolCalling != "" {
			t.Fatalf("default_model must not fabricate metadata: %+v", defModel)
		}

		// Explicit structured fields must be preserved verbatim.
		vis := byID["sn-vision-explicit"]
		if vis.Context != 131072 || vis.MaxOutput != 32768 || vis.ImageInput != "supported" || vis.ToolCalling != "supported" {
			t.Fatalf("unexpected explicit supported model: %+v", vis)
		}
		txt := byID["sn-text-explicit"]
		if txt.ImageInput != "unsupported" || txt.ToolCalling != "unsupported" {
			t.Fatalf("unexpected explicit unsupported model: %+v", txt)
		}
		modImg := byID["sn-modalities-image"]
		if modImg.ImageInput != "supported" || modImg.ToolCalling != "" {
			t.Fatalf("unexpected input_modalities model: %+v", modImg)
		}
	})

	t.Run("empty_catalog_returns_error_instead_of_static_fallback", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := io.WriteString(w, `{"code":0,"data":{"categories":[],"models":[]}}`); err != nil {
				t.Errorf("write empty catalog: %v", err)
			}
		}))
		defer srv.Close()

		c := New()
		c.Origin = srv.URL
		c.HTTP = srv.Client()

		models, err := c.Models(context.Background(), rawCred)
		if err == nil || len(models) != 0 {
			t.Fatalf("expected error on empty catalog, got models=%d err=%v", len(models), err)
		}
		var pe *provider.Error
		if !errors.As(err, &pe) || pe.Status != http.StatusBadGateway {
			t.Fatalf("expected 502 broken upstream error, got %v", err)
		}
	})
}

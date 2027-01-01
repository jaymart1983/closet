package domain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/jaymart1983/homelab-ops/platform/pkg/ai"
	"github.com/jaymart1983/homelab-ops/platform/pkg/config"
)

func TestAIClientAgyRoutingAndScopingHeaders(t *testing.T) {
	var gotAuth, gotApp, gotUser, gotThread, gotPath string
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotApp = r.Header.Get(ai.HeaderApp)
		gotUser = r.Header.Get(ai.HeaderUserID)
		gotThread = r.Header.Get(ai.HeaderThreadID)
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{"text": `{"message":"Great rainy-day look!","outfits":[{"name":"Cozy Rain Layers","reasoning":"Warm and dry","item_ids":["item-1"],"styling_tip":"Roll sleeves","weather_fit":"Rain-Ready"}]}`},
						},
					},
				},
			},
		})
	}))
	defer bridge.Close()

	t.Setenv("AI_PROVIDER", "agy")
	t.Setenv("AI_BRIDGE_URL", bridge.URL)
	t.Setenv("AI_BRIDGE_TOKEN", "bridge-secret-token")
	t.Setenv("GEMINI_API_KEY", "")

	opts := Options{}
	if !opts.AIEnabled() {
		t.Fatal("expected Options.AIEnabled() to be true when AI_PROVIDER=agy is configured without GEMINI_API_KEY")
	}

	cfg := &config.Config{
		AppSlug:       "closet",
		AIProvider:    "agy",
		AIBridgeURL:   bridge.URL,
		AIBridgeToken: "bridge-secret-token",
		GeminiModel:   "gemini-2.5-flash",
	}
	client := NewAIClientFromConfig(cfg, "", "gemini-2.5-flash", "gemini-2.5-flash-image")
	if !client.Enabled() {
		t.Fatal("expected AIClient.Enabled() to be true when agy bridge is configured")
	}
	if client.ImageEnabled() {
		t.Fatal("expected AIClient.ImageEnabled() to be false when GEMINI_API_KEY is empty")
	}

	resp, model, err := client.StylistChat(
		context.Background(),
		"user-42",
		"thread-99",
		"",
		&StylistPreferences{},
		nil,
		[]WardrobeItem{{ID: "item-1", Title: "Camel Trench", Category: "outerwear"}},
		nil,
		"",
		"What should I wear in the rain?",
	)
	if err != nil {
		t.Fatalf("StylistChat via agy failed: %v", err)
	}
	if model != "gemini-2.5-flash" {
		t.Errorf("model = %q, want gemini-2.5-flash", model)
	}
	if resp.Message != "Great rainy-day look!" || len(resp.Outfits) != 1 || len(resp.Outfits[0].ItemIDs) != 1 {
		t.Fatalf("unexpected stylist response: %+v", resp)
	}
	if gotAuth != "Bearer bridge-secret-token" {
		t.Errorf("Authorization = %q, want Bearer token", gotAuth)
	}
	if gotApp != "closet" || gotUser != "user-42" || gotThread != "thread-99" {
		t.Errorf("scope headers = (%q, %q, %q), want (closet, user-42, thread-99)", gotApp, gotUser, gotThread)
	}
	if gotPath != "/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Errorf("path = %q", gotPath)
	}
}

func TestAIClientAgyFallbackAndImageBypass(t *testing.T) {
	var bridgeHits atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bridgeHits.Add(1)
		http.Error(w, "bridge overloaded", http.StatusServiceUnavailable)
	}))
	defer bridge.Close()

	fakePNG := []byte("fake-polished-png-bytes")
	var geminiHits atomic.Int32
	var lastGeminiPath string
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geminiHits.Add(1)
		lastGeminiPath = r.URL.Path
		if r.Header.Get("x-goog-api-key") != "gem-test-key" {
			http.Error(w, "missing key", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if lastGeminiPath == "/models/gemini-2.5-flash-image:generateContent" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{
					{
						"content": map[string]any{
							"parts": []map[string]any{
								{
									"inlineData": map[string]any{
										"mimeType": "image/png",
										"data":     base64.StdEncoding.EncodeToString(fakePNG),
									},
								},
							},
						},
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{"text": `{"title":"Cream Cashmere Sweater","category":"top","garment_slot":"upper","subcategory":"sweater","colors":["cream"],"pattern":"solid","fabric_weight":"medium","formality":"smart_casual","seasons":["fall","winter"],"tags":["cozy"],"notes":"Soft knit"}`},
						},
					},
				},
			},
		})
	}))
	defer geminiSrv.Close()

	t.Setenv("GEMINI_BASE_URL", geminiSrv.URL)
	cfg := &config.Config{
		AppSlug:       "closet",
		AIProvider:    "agy",
		AIBridgeURL:   bridge.URL,
		AIBridgeToken: "bridge-token",
		GeminiAPIKey:  "gem-test-key",
		GeminiModel:   "gemini-2.5-flash",
	}
	client := NewAIClientFromConfig(cfg, "", "gemini-2.5-flash", "gemini-2.5-flash-image")
	if !client.Enabled() || !client.ImageEnabled() {
		t.Fatal("expected both Enabled() and ImageEnabled() to be true")
	}

	// 1. Non-image call hits bridge first (503) then falls back to Gemini.
	analysis, err := client.AnalyzeGarment(context.Background(), "user-7", []byte("img"), "image/jpeg")
	if err != nil {
		t.Fatalf("AnalyzeGarment fallback failed: %v", err)
	}
	if analysis.Title != "Cream Cashmere Sweater" || analysis.GarmentSlot != "upper" {
		t.Fatalf("unexpected analysis: %+v", analysis)
	}
	if bridgeHits.Load() != 1 {
		t.Errorf("bridgeHits = %d, want 1", bridgeHits.Load())
	}
	if geminiHits.Load() != 1 {
		t.Errorf("geminiHits = %d, want 1", geminiHits.Load())
	}

	// 2. Image-generation model MUST bypass bridge directly to Gemini Image API.
	polished, err := client.StudioPolishGarment(context.Background(), []byte("raw"), "image/jpeg")
	if err != nil {
		t.Fatalf("StudioPolishGarment failed: %v", err)
	}
	if string(polished) != string(fakePNG) {
		t.Fatalf("unexpected polished bytes: %q", string(polished))
	}
	if bridgeHits.Load() != 1 {
		t.Errorf("expected image model to bypass bridge (bridgeHits=%d, want 1)", bridgeHits.Load())
	}
	if geminiHits.Load() != 2 {
		t.Errorf("geminiHits = %d, want 2", geminiHits.Load())
	}
}

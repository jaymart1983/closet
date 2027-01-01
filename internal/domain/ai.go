package domain

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

const geminiAPIBase = "https://generativelanguage.googleapis.com/v1beta/models"

// AllowedGeminiModels restricts user-selected chat models to safe known Gemini endpoints.
var AllowedGeminiModels = map[string]bool{
	"gemini-2.5-flash":      true,
	"gemini-2.5-pro":        true,
	"gemini-2.5-flash-lite": true,
	"gemini-2.0-flash":      true,
}

// AIClient handles Gemini Vision auto-tagging, Studio Polish image generation,
// AI Stylist chat, and Smart Packing List planning.
type AIClient struct {
	apiKey       string
	defaultModel string
	imageModel   string
	httpClient   *http.Client
}

// NewAIClient creates a Gemini REST client.
func NewAIClient(apiKey, defaultModel, imageModel string) *AIClient {
	if defaultModel == "" {
		defaultModel = "gemini-2.5-flash"
	}
	if imageModel == "" {
		imageModel = "gemini-2.5-flash-image"
	}
	return &AIClient{
		apiKey:       strings.TrimSpace(apiKey),
		defaultModel: defaultModel,
		imageModel:   imageModel,
		httpClient:   &http.Client{Timeout: 75 * time.Second},
	}
}

// Enabled reports whether a Gemini API key is configured.
func (a *AIClient) Enabled() bool {
	return a != nil && a.apiKey != ""
}

func (a *AIClient) resolveModel(requested string) string {
	m := strings.TrimSpace(requested)
	if m != "" && AllowedGeminiModels[m] {
		return m
	}
	return a.defaultModel
}

// AnalyzeGarment runs Gemini Vision on a garment photo to auto-tag wardrobe metadata.
func (a *AIClient) AnalyzeGarment(ctx context.Context, imageBytes []byte, mimeType string) (*GarmentAnalysis, error) {
	if !a.Enabled() {
		return nil, errors.New("gemini api key is not configured")
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	prompt := `You are a boutique personal wardrobe archivist. Inspect this clothing/accessory photo and return ONLY valid JSON (no markdown fences) with this exact structure:
{
  "title": "Short descriptive 3-6 word name (e.g. Cream Ribbed Cashmere Crewneck, High-Rise Dark Wash Straight Jeans)",
  "category": "one of: top, bottom, dress, outerwear, shoes, bag, accessory, activewear, other",
  "subcategory": "specific type e.g. cardigan, blouse, ankle boots, tote bag, midi dress, trench coat",
  "colors": ["primary color", "secondary color if any"],
  "pattern": "e.g. solid, striped, floral, plaid, polka dot, houndstooth, knit texture, graphic",
  "fabric_weight": "one of: light, medium, heavy",
  "formality": "one of: casual, smart_casual, business, formal, active",
  "seasons": ["subset of spring, summer, fall, winter"],
  "tags": ["3 to 6 helpful styling keywords like cozy, layering, linen, neutral, statement, comfortable, date-night"],
  "notes": "1 brief helpful styling note about silhouette, fit, or pairing"
}`

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role": "user",
				"parts": []map[string]any{
					{"text": prompt},
					{
						"inlineData": map[string]any{
							"mimeType": mimeType,
							"data":     base64.StdEncoding.EncodeToString(imageBytes),
						},
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.2,
			"responseMimeType": "application/json",
		},
	}

	rawText, err := a.generateText(ctx, a.defaultModel, payload)
	if err != nil {
		return nil, err
	}

	var parsed GarmentAnalysis
	if err := json.Unmarshal([]byte(extractJSONObject(rawText)), &parsed); err != nil {
		return nil, fmt.Errorf("parse garment analysis json: %w", err)
	}
	parsed.Title = strings.TrimSpace(parsed.Title)
	if parsed.Title == "" {
		parsed.Title = "Wardrobe Piece"
	}
	parsed.Category = normalizeCategory(parsed.Category)
	parsed.Subcategory = strings.TrimSpace(parsed.Subcategory)
	parsed.Colors = cleanStringSlice(parsed.Colors, 5)
	if len(parsed.Colors) == 0 {
		parsed.Colors = []string{"neutral"}
	}
	parsed.Pattern = strings.TrimSpace(parsed.Pattern)
	if parsed.Pattern == "" {
		parsed.Pattern = "solid"
	}
	parsed.FabricWeight = normalizeWeight(parsed.FabricWeight)
	parsed.Formality = normalizeFormality(parsed.Formality)
	parsed.Seasons = cleanStringSlice(parsed.Seasons, 4)
	if len(parsed.Seasons) == 0 {
		parsed.Seasons = []string{"spring", "summer", "fall", "winter"}
	}
	parsed.Tags = cleanStringSlice(parsed.Tags, 8)
	parsed.Notes = strings.TrimSpace(parsed.Notes)
	return &parsed, nil
}

// StudioPolishGarment calls Gemini native image editing to render a crisp editorial flat-lay product shot.
func (a *AIClient) StudioPolishGarment(ctx context.Context, imageBytes []byte, mimeType string) ([]byte, error) {
	if !a.Enabled() {
		return nil, errors.New("gemini api key is not configured")
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	prompt := `Create a clean boutique studio product photograph (flat-lay) of this exact clothing item or accessory centered on a soft, solid warm-white background (#FAF8F4). Neatly straighten and lightly steam the garment, use even soft natural studio lighting with a very gentle soft shadow beneath it, remove any hanger, hands, bedsheets, floor, tags, or background clutter, and strictly preserve the exact color, fabric texture, pattern, cut, buttons, and details of the original piece.`

	modelsToTry := []string{a.imageModel}
	for _, fallback := range []string{"gemini-2.5-flash-image", "gemini-2.0-flash-exp-image-generation"} {
		found := false
		for _, m := range modelsToTry {
			if m == fallback {
				found = true
				break
			}
		}
		if !found {
			modelsToTry = append(modelsToTry, fallback)
		}
	}

	var lastErr error
	for _, model := range modelsToTry {
		imgBytes, err := a.callImageEdit(ctx, model, prompt, imageBytes, mimeType)
		if err == nil && len(imgBytes) > 0 {
			return imgBytes, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("studio polish did not return an image")
	}
	return nil, lastErr
}

func (a *AIClient) callImageEdit(ctx context.Context, model, prompt string, imageBytes []byte, mimeType string) ([]byte, error) {
	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role": "user",
				"parts": []map[string]any{
					{"text": prompt},
					{
						"inlineData": map[string]any{
							"mimeType": mimeType,
							"data":     base64.StdEncoding.EncodeToString(imageBytes),
						},
					},
				},
			},
		},
		"generationConfig": map[string]any{
			"responseModalities": []string{"IMAGE", "TEXT"},
		},
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/%s:generateContent?key=%s", geminiAPIBase, model, a.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gemini image model %s returned HTTP %d", model, resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
					InlineDataSnake *struct {
						MimeType string `json:"mime_type"`
						Data     string `json:"data"`
					} `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, err
	}
	for _, c := range parsed.Candidates {
		for _, p := range c.Content.Parts {
			var b64 string
			if p.InlineData != nil && p.InlineData.Data != "" {
				b64 = p.InlineData.Data
			} else if p.InlineDataSnake != nil && p.InlineDataSnake.Data != "" {
				b64 = p.InlineDataSnake.Data
			}
			if b64 != "" {
				raw, decErr := base64.StdEncoding.DecodeString(b64)
				if decErr == nil && len(raw) > 0 {
					return raw, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("model %s returned no image data", model)
}

// StylistResponse is the structured JSON returned by Gemini for Stylist chat turns.
type StylistResponse struct {
	Message string            `json:"message"`
	Outfits []SuggestedOutfit `json:"outfits"`
}

// CompactWardrobeEntry is a token-efficient view of a wardrobe item sent to Gemini.
type CompactWardrobeEntry struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Category     string   `json:"category"`
	Subcategory  string   `json:"subcategory,omitempty"`
	Colors       []string `json:"colors,omitempty"`
	Pattern      string   `json:"pattern,omitempty"`
	FabricWeight string   `json:"fabric_weight,omitempty"`
	Formality    string   `json:"formality,omitempty"`
	Seasons      []string `json:"seasons,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Favorite     bool     `json:"favorite,omitempty"`
	WearCount    int      `json:"wear_count,omitempty"`
	LastWornAt   string   `json:"last_worn_at,omitempty"`
}

func buildCompactCatalog(items []WardrobeItem, includeWearStats bool) []CompactWardrobeEntry {
	out := make([]CompactWardrobeEntry, 0, len(items))
	for _, it := range items {
		e := CompactWardrobeEntry{
			ID:           it.ID,
			Title:        it.Title,
			Category:     it.Category,
			Subcategory:  it.Subcategory,
			Colors:       it.Colors,
			Pattern:      it.Pattern,
			FabricWeight: it.FabricWeight,
			Formality:    it.Formality,
			Seasons:      it.Seasons,
			Tags:         it.Tags,
			Favorite:     it.Favorite,
		}
		if includeWearStats {
			e.WearCount = it.WearCount
			if it.LastWornAt != nil {
				e.LastWornAt = it.LastWornAt.Format("2006-01-02")
			}
		}
		out = append(out, e)
	}
	return out
}

// StylistChat generates warm, practical outfit recommendations grounded in real wardrobe item IDs.
func (a *AIClient) StylistChat(
	ctx context.Context,
	requestedModel string,
	prefs *StylistPreferences,
	weather *WeatherSnapshot,
	items []WardrobeItem,
	history []StylistMessage,
	userPrompt string,
) (*StylistResponse, string, error) {
	if !a.Enabled() {
		return nil, "", errors.New("gemini api key is not configured")
	}
	model := a.resolveModel(requestedModel)

	catalog := buildCompactCatalog(items, prefs != nil && prefs.EnableLaundryTracking)
	catalogJSON, _ := json.Marshal(catalog)

	var activeRules []string
	if prefs != nil {
		for _, c := range prefs.Considerations {
			if c.Enabled {
				activeRules = append(activeRules, fmt.Sprintf("- %s: %s", c.Label, c.Description))
			}
		}
	}

	weatherStr := "No live weather available (user has not set a home location or weather consideration is off)."
	if weather != nil {
		wb, _ := json.Marshal(weather)
		weatherStr = string(wb)
	}

	customRules := ""
	if prefs != nil && strings.TrimSpace(prefs.CustomStyleRules) != "" {
		customRules = "\nUSER'S CUSTOM STYLE RULES:\n" + strings.TrimSpace(prefs.CustomStyleRules) + "\n"
	}

	systemPrompt := fmt.Sprintf(`You are Closet's warm, tasteful, practical personal wardrobe stylist.
You help the user choose outfits directly from their REAL digital wardrobe below.

ACTIVE STYLING CONSIDERATIONS:
%s
%s
LIVE WEATHER CONTEXT:
%s

USER'S AVAILABLE WARDROBE CATALOG (JSON):
%s

STRICT RESPONSE RULES:
1. Return ONLY valid JSON matching this schema:
{
  "message": "Friendly, concise styling guidance addressing their request and weather/considerations.",
  "outfits": [
    {
      "name": "Short editorial outfit name (e.g. Crisp Rainy-Day Layers)",
      "reasoning": "Why these exact pieces work together for their plans & weather",
      "item_ids": ["uuid-1", "uuid-2", "uuid-3"],
      "styling_tip": "Quick finishing touch (tuck, sleeves, jewelry, bag, layering note)",
      "weather_fit": "Short badge like '68°F · Light Layer' or 'Rain-Ready'"
    }
  ]
}
2. ONLY use item_ids that exist VERBATIM in the WARDROBE CATALOG above! Never invent fake IDs.
3. Build complete, wearable looks (e.g., top + bottom OR dress, plus outerwear/shoes/bag/accessory when available in the catalog).
4. Suggest 1 to 3 outfits when styling; if the wardrobe is empty or missing a category, explain gently and still be helpful with whatever is available.`,
		strings.Join(activeRules, "\n"),
		customRules,
		weatherStr,
		string(catalogJSON),
	)

	contents := make([]map[string]any, 0, len(history)+1)
	// Include last 8 turns of conversation for natural follow-ups
	startIdx := 0
	if len(history) > 8 {
		startIdx = len(history) - 8
	}
	for _, msg := range history[startIdx:] {
		role := "user"
		if msg.Role == "assistant" {
			role = "model"
		}
		text := msg.Content
		if msg.Role == "assistant" && len(msg.SuggestedOutfits) > 0 {
			ob, _ := json.Marshal(msg.SuggestedOutfits)
			text += "\nPreviously suggested outfits: " + string(ob)
		}
		contents = append(contents, map[string]any{
			"role":  role,
			"parts": []map[string]any{{"text": text}},
		})
	}
	contents = append(contents, map[string]any{
		"role":  "user",
		"parts": []map[string]any{{"text": userPrompt}},
	})

	payload := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]any{{"text": systemPrompt}},
		},
		"contents": contents,
		"generationConfig": map[string]any{
			"temperature":      0.6,
			"responseMimeType": "application/json",
		},
	}

	rawText, err := a.generateText(ctx, model, payload)
	if err != nil {
		return nil, model, err
	}

	var parsed StylistResponse
	if err := json.Unmarshal([]byte(extractJSONObject(rawText)), &parsed); err != nil {
		// Graceful text fallback if JSON had unexpected formatting
		return &StylistResponse{Message: strings.TrimSpace(rawText), Outfits: []SuggestedOutfit{}}, model, nil
	}

	// Verify all suggested item_ids belong to user's actual wardrobe catalog.
	validIDs := make(map[string]bool, len(items))
	for _, it := range items {
		validIDs[it.ID] = true
	}
	for i := range parsed.Outfits {
		filtered := make([]string, 0, len(parsed.Outfits[i].ItemIDs))
		seen := make(map[string]bool)
		for _, id := range parsed.Outfits[i].ItemIDs {
			if validIDs[id] && !seen[id] {
				seen[id] = true
				filtered = append(filtered, id)
			}
		}
		parsed.Outfits[i].ItemIDs = filtered
	}
	if parsed.Outfits == nil {
		parsed.Outfits = []SuggestedOutfit{}
	}
	return &parsed, model, nil
}

// PackingAIResponse is the structured JSON returned by Gemini for Smart Packing List generation/refinement.
type PackingAIResponse struct {
	Title        string        `json:"title"`
	Message      string        `json:"message"`
	PackingItems []PackingItem `json:"packing_items"`
	DayPlans     []DayPlan     `json:"day_plans"`
}

// GeneratePackingPlan builds or refines a smart capsule packing list and day-by-day outfit schedule.
func (a *AIClient) GeneratePackingPlan(
	ctx context.Context,
	requestedModel string,
	destination string,
	startDate string,
	endDate string,
	daysCount int,
	occasionNotes string,
	weather *WeatherSnapshot,
	items []WardrobeItem,
	existing *PackingTrip,
	userMessage string,
) (*PackingAIResponse, string, error) {
	if !a.Enabled() {
		return nil, "", errors.New("gemini api key is not configured")
	}
	model := a.resolveModel(requestedModel)
	if daysCount <= 0 {
		daysCount = 3
	}

	catalog := buildCompactCatalog(items, false)
	catalogJSON, _ := json.Marshal(catalog)
	weatherJSON, _ := json.Marshal(weather)

	existingContext := ""
	if existing != nil {
		exJSON, _ := json.Marshal(map[string]any{
			"title":         existing.Title,
			"packing_items": existing.PackingItems,
			"day_plans":     existing.DayPlans,
		})
		existingContext = "\nCURRENT PACKING PLAN TO UPDATE/REFINE (preserve packed=true states for unchanged items!):\n" + string(exJSON) + "\n"
	}

	systemPrompt := fmt.Sprintf(`You are Closet's AI Smart Capsule Packing Stylist.
Design an efficient, mix-and-match capsule packing list mapped directly to the user's REAL wardrobe items (plus essential non-wardrobe travel items like underwear, sleepwear, toiletries, phone charger, umbrella if rainy) AND a day-by-day outfit itinerary!

TRIP DETAILS:
- Destination: %s
- Dates: %s to %s (%d days)
- Occasion / Activities: %s

DESTINATION WEATHER FORECAST:
%s

USER'S WARDROBE CATALOG (JSON):
%s
%s
STRICT RESPONSE RULES:
1. Return ONLY valid JSON matching this schema:
{
  "title": "Friendly trip title (e.g. Weekend in Chicago · Fall Layers)",
  "message": "Warm, concise explanation of the capsule strategy, weather prep, and any changes made.",
  "packing_items": [
    {
      "id": "keep existing id or short unique id",
      "wardrobe_item_id": "EXACT UUID from WARDROBE CATALOG if it's from their closet, or empty string for toiletries/basics/essentials",
      "name": "Item name",
      "category": "one of: top, bottom, dress, outerwear, shoes, bag, accessory, activewear, essentials, toiletries, tech",
      "quantity": 1,
      "packed": false,
      "notes": "optional brief note (e.g. 'Wear on plane', 'For Day 1 & Day 3')"
    }
  ],
  "day_plans": [
    {
      "day": 1,
      "label": "Day 1 · Travel & Casual Dinner",
      "weather": "e.g. 64°/49°F · Partly Cloudy",
      "outfit_item_ids": ["exact-wardrobe-uuid-1", "exact-wardrobe-uuid-2"],
      "notes": "Short styling note for the day"
    }
  ]
}
2. NEVER invent fake UUIDs for wardrobe_item_id or outfit_item_ids — ONLY use exact IDs present in the WARDROBE CATALOG!
3. Aim for smart capsule re-wear (reusing shoes, outerwear, and versatile bottoms across days).
4. Include practical essentials (toiletries, chargers, underwear/socks, pajamas, weather gear).`,
		destination, startDate, endDate, daysCount, occasionNotes,
		string(weatherJSON), string(catalogJSON), existingContext,
	)

	prompt := strings.TrimSpace(userMessage)
	if prompt == "" {
		prompt = fmt.Sprintf("Build my capsule packing list and %d-day outfit plan for %s (%s).", daysCount, destination, occasionNotes)
	}

	payload := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]any{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": []map[string]any{{"text": prompt}},
			},
		},
		"generationConfig": map[string]any{
			"temperature":      0.5,
			"responseMimeType": "application/json",
		},
	}

	rawText, err := a.generateText(ctx, model, payload)
	if err != nil {
		return nil, model, err
	}

	var parsed PackingAIResponse
	if err := json.Unmarshal([]byte(extractJSONObject(rawText)), &parsed); err != nil {
		return nil, model, fmt.Errorf("parse packing plan json: %w", err)
	}

	validIDs := make(map[string]bool, len(items))
	for _, it := range items {
		validIDs[it.ID] = true
	}

	for i := range parsed.PackingItems {
		if strings.TrimSpace(parsed.PackingItems[i].ID) == "" {
			parsed.PackingItems[i].ID = uuid.NewString()
		}
		if parsed.PackingItems[i].Quantity <= 0 {
			parsed.PackingItems[i].Quantity = 1
		}
		if parsed.PackingItems[i].WardrobeItemID != "" && !validIDs[parsed.PackingItems[i].WardrobeItemID] {
			parsed.PackingItems[i].WardrobeItemID = ""
		}
	}
	for i := range parsed.DayPlans {
		filtered := make([]string, 0, len(parsed.DayPlans[i].OutfitItemIDs))
		for _, id := range parsed.DayPlans[i].OutfitItemIDs {
			if validIDs[id] {
				filtered = append(filtered, id)
			}
		}
		parsed.DayPlans[i].OutfitItemIDs = filtered
		if parsed.DayPlans[i].Day <= 0 {
			parsed.DayPlans[i].Day = i + 1
		}
	}
	if parsed.PackingItems == nil {
		parsed.PackingItems = []PackingItem{}
	}
	if parsed.DayPlans == nil {
		parsed.DayPlans = []DayPlan{}
	}
	return &parsed, model, nil
}

func (a *AIClient) generateText(ctx context.Context, model string, payload map[string]any) (string, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	endpoint := fmt.Sprintf("%s/%s:generateContent?key=%s", geminiAPIBase, model, a.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gemini model %s returned HTTP %d", model, resp.StatusCode)
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, c := range parsed.Candidates {
		for _, p := range c.Content.Parts {
			sb.WriteString(p.Text)
		}
		if sb.Len() > 0 {
			break
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", errors.New("gemini returned empty response")
	}
	return out, nil
}

// extractJSONObject strips optional markdown code fences and locates the outermost JSON object.
func extractJSONObject(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}

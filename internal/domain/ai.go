package domain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jaymart1983/homelab-ops/platform/pkg/ai"
	"github.com/jaymart1983/homelab-ops/platform/pkg/auth"
	"github.com/jaymart1983/homelab-ops/platform/pkg/config"
)

// ErrSafetyFiltered is returned when Gemini declines to generate/edit an image due to safety filters.
var ErrSafetyFiltered = errors.New("image generation was filtered by AI safety guidelines")

// AllowedGeminiModels restricts user-selected chat models to safe known Gemini endpoints.
var AllowedGeminiModels = map[string]bool{
	"gemini-2.5-flash":      true,
	"gemini-2.5-pro":        true,
	"gemini-2.5-flash-lite": true,
	"gemini-2.0-flash":      true,
}

// InlineImageInput carries an image payload for multimodal Gemini prompts.
type InlineImageInput struct {
	Label    string
	MIMEType string
	Bytes    []byte
}

// TryOnGarmentInput represents one garment image + metadata sent into Virtual Try-On rendering.
type TryOnGarmentInput struct {
	Slot     string
	Title    string
	MIMEType string
	Bytes    []byte
}

// AIClient handles AI Vision auto-tagging, Studio Polish image generation,
// Virtual Try-On, Grounded Style Explore, AI Stylist chat, and Smart Packing List planning
// via platform/pkg/ai (AI_PROVIDER=agy with automatic Gemini fallback, plus direct Gemini API for image models).
type AIClient struct {
	aiCfg        *ai.Config
	appSlug      string
	apiKey       string
	defaultModel string
	imageModel   string
	httpClient   *http.Client
}

// NewAIClient creates an AIClient using env-loaded pkg/ai settings with an optional Gemini API key override.
func NewAIClient(apiKey, defaultModel, imageModel string) *AIClient {
	return NewAIClientFromConfig(nil, apiKey, defaultModel, imageModel)
}

// NewAIClientFromConfig creates an AIClient wired to platform config (AI_PROVIDER, AI_BRIDGE_URL, AI_BRIDGE_TOKEN, GEMINI_API_KEY).
func NewAIClientFromConfig(cfg *config.Config, apiKey, defaultModel, imageModel string) *AIClient {
	aiCfg := ai.FromPlatformConfig(cfg)
	if trimmedKey := strings.TrimSpace(apiKey); trimmedKey != "" {
		aiCfg.GeminiAPIKey = trimmedKey
	}
	if strings.TrimSpace(defaultModel) == "" {
		defaultModel = aiCfg.GeminiModel
		if defaultModel == "" {
			defaultModel = "gemini-2.5-flash"
		}
	} else {
		aiCfg.GeminiModel = strings.TrimSpace(defaultModel)
	}
	if strings.TrimSpace(imageModel) == "" {
		imageModel = "gemini-2.5-flash-image"
	}
	appSlug := aiCfg.AppSlug
	if appSlug == "" {
		appSlug = "closet"
		aiCfg.AppSlug = appSlug
	}
	return &AIClient{
		aiCfg:        &aiCfg,
		appSlug:      appSlug,
		apiKey:       aiCfg.GeminiAPIKey,
		defaultModel: defaultModel,
		imageModel:   imageModel,
		httpClient:   &http.Client{Timeout: 95 * time.Second},
	}
}

// Enabled reports whether an AI provider (agy bridge or Gemini API key) is configured.
func (a *AIClient) Enabled() bool {
	if a == nil {
		return false
	}
	if a.aiCfg != nil {
		cfg := *a.aiCfg
		if a.apiKey != "" && cfg.GeminiAPIKey == "" {
			cfg.GeminiAPIKey = a.apiKey
		}
		return cfg.IsConfigured()
	}
	return ai.IsConfigured(a.apiKey)
}

// ImageEnabled reports whether a Gemini API key is configured for image generation/editing models.
func (a *AIClient) ImageEnabled() bool {
	if a == nil {
		return false
	}
	if strings.TrimSpace(a.apiKey) != "" {
		return true
	}
	if a.aiCfg != nil && strings.TrimSpace(a.aiCfg.GeminiAPIKey) != "" {
		return true
	}
	return strings.TrimSpace(ai.LoadConfig().GeminiAPIKey) != ""
}

func (a *AIClient) callOptions(ctx context.Context, userID, threadID string) ai.GeminiCallOptions {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		if u, ok := auth.UserFromContext(ctx); ok && u != nil {
			uid = strings.TrimSpace(u.ID)
		}
	}
	slug := strings.TrimSpace(a.appSlug)
	if slug == "" {
		slug = "closet"
	}
	var cfg ai.Config
	if a.aiCfg != nil {
		cfg = *a.aiCfg
	}
	return ai.GeminiCallOptions{
		Config:       cfg,
		AppSlug:      slug,
		UserID:       uid,
		ThreadID:     strings.TrimSpace(threadID),
		GeminiAPIKey: a.apiKey,
		HTTPClient:   a.httpClient,
	}
}

func (a *AIClient) resolveModel(requested string) string {
	m := strings.TrimSpace(requested)
	if m != "" && AllowedGeminiModels[m] {
		return m
	}
	return a.defaultModel
}

func (a *AIClient) imageModelsOrder() []string {
	models := []string{a.imageModel}
	for _, fallback := range []string{"gemini-2.5-flash-image", "gemini-2.0-flash-exp-image-generation"} {
		found := false
		for _, m := range models {
			if m == fallback {
				found = true
				break
			}
		}
		if !found {
			models = append(models, fallback)
		}
	}
	return models
}

// AnalyzeGarment runs AI Vision on a garment photo to auto-tag wardrobe metadata including garment_slot.
func (a *AIClient) AnalyzeGarment(ctx context.Context, userID string, imageBytes []byte, mimeType string) (*GarmentAnalysis, error) {
	if !a.Enabled() {
		return nil, errors.New("ai provider is not configured")
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	prompt := `You are a boutique personal wardrobe archivist. Inspect this clothing/accessory photo and return ONLY valid JSON (no markdown fences) with this exact structure:
{
  "title": "Short descriptive 3-6 word name (e.g. Cream Ribbed Cashmere Crewneck, High-Rise Dark Wash Straight Jeans)",
  "category": "one of: top, bottom, dress, outerwear, shoes, bag, accessory, activewear, other",
  "garment_slot": "one of: upper, lower, dress, outerwear, socks, shoes, underwear, bra, accessory",
  "subcategory": "specific type e.g. cardigan, blouse, ankle boots, tote bag, midi dress, trench coat, crew socks, bralette",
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

	rawText, err := a.generateText(ctx, userID, "", a.defaultModel, payload)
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
	parsed.GarmentSlot = NormalizeGarmentSlot(parsed.GarmentSlot, parsed.Category, parsed.Subcategory, parsed.Title)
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

// StudioPolishGarment calls Gemini native image editing to render a crisp editorial flat-lay product shot
// ready for both the Closet grid and Virtual Try-On layering.
func (a *AIClient) StudioPolishGarment(ctx context.Context, imageBytes []byte, mimeType string) ([]byte, error) {
	if !a.ImageEnabled() {
		return nil, errors.New("gemini api key is not configured for image generation")
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	prompt := `Create a clean boutique studio product photograph (neatly laid flat and front-facing) of this exact clothing item or accessory centered on a soft, solid warm-white background (#FAF8F4). Neatly flatten and lightly steam the garment so it is ready for virtual try-on layering, apply even soft natural studio lighting with a very gentle soft shadow beneath it, remove any hanger, hands, bedsheets, floor, tags, or background clutter, and strictly preserve the exact color, fabric texture, pattern, cut, buttons, and details of the original piece.`

	parts := []map[string]any{
		{"text": prompt},
		{
			"inlineData": map[string]any{
				"mimeType": mimeType,
				"data":     base64.StdEncoding.EncodeToString(imageBytes),
			},
		},
	}
	return a.callImageEditMulti(ctx, parts)
}

// PrepareFittingAvatar prepares a full-body photo for the Virtual Try-On Fitting Room.
// mode == "lighting_only" skips basewear normalization and only cleans up studio lighting & backdrop.
func (a *AIClient) PrepareFittingAvatar(ctx context.Context, imageBytes []byte, mimeType, mode string) ([]byte, error) {
	if !a.ImageEnabled() {
		return nil, errors.New("gemini api key is not configured for image generation")
	}
	if mimeType == "" {
		mimeType = "image/jpeg"
	}

	var prompt string
	if mode == "lighting_only" {
		prompt = `Edit this full-body portrait into a clean boutique virtual fitting-room studio photo. Strictly preserve the person's exact face, expression, hair, height, body proportions, skin tone, and natural standing pose. Replace the background with a clean, soft, warm-parchment neutral studio fitting-room backdrop (#F4EFE6) with gentle floor shadow, even out soft diffused natural lighting across the full figure, and apply subtle natural skin smoothing while keeping the person looking completely authentic and realistic.`
	} else {
		prompt = `Edit this full-body portrait into a clean boutique virtual fitting-room studio reference photo so garments can layer neatly over her natural silhouette. Strictly preserve the person's exact face, hair, body proportions, posture, skin tone, and natural standing pose. Replace the background with a clean, solid soft warm-parchment studio fitting-room backdrop (#F4EFE6) with soft even studio lighting and subtle natural skin smoothing. Render her clothing/base layer as modest, seamless, neutral matte athletic/fitted basewear (a simple fitted crew/scoop-neck tank top and fitted bike shorts) closely matched to a soft neutral tone harmonizing with her skin tone so virtual outfits layer cleanly without bulk or visual clutter.`
	}

	parts := []map[string]any{
		{"text": prompt},
		{
			"inlineData": map[string]any{
				"mimeType": mimeType,
				"data":     base64.StdEncoding.EncodeToString(imageBytes),
			},
		},
	}
	return a.callImageEditMulti(ctx, parts)
}

// RenderVirtualTryOn composites the selected garments onto the user's fitting room avatar.
func (a *AIClient) RenderVirtualTryOn(ctx context.Context, avatarBytes []byte, avatarMime string, garments []TryOnGarmentInput) ([]byte, error) {
	if !a.ImageEnabled() {
		return nil, errors.New("gemini api key is not configured for image generation")
	}
	if len(garments) == 0 {
		return nil, errors.New("select at least one garment to try on")
	}
	if avatarMime == "" {
		avatarMime = "image/jpeg"
	}

	var descLines []string
	for i, g := range garments {
		slot := g.Slot
		if slot == "" {
			slot = "garment"
		}
		descLines = append(descLines, fmt.Sprintf("- Reference image %d (%s): %s", i+2, slot, g.Title))
	}

	prompt := fmt.Sprintf(`You are a high-fashion editorial virtual fitting-room photographer.
Image 1 is the person (model). Images 2..%d are the EXACT garments/accessories to dress her in:
%s

Create a photorealistic, full-body boutique fitting-room photograph of the EXACT person from Image 1 wearing ALL of the provided garments layered naturally together:
1. Strictly preserve the person's exact face, hair, skin tone, height, body proportions, hands, and standing pose from Image 1.
2. Faithfully reproduce each garment's exact color, print/pattern, fabric drape, texture, neckline, length, and details from its reference image.
3. Layer garments naturally in realistic order (basewear/tops under outerwear, bottoms fitted naturally at the waist, socks inside shoes, accessories placed naturally).
4. Keep the clean, bright, soft warm-parchment studio fitting-room backdrop and even natural studio lighting. Do not add text, watermarks, or extra garments not requested.`,
		len(garments)+1,
		strings.Join(descLines, "\n"),
	)

	parts := make([]map[string]any, 0, len(garments)+2)
	parts = append(parts,
		map[string]any{"text": prompt},
		map[string]any{
			"inlineData": map[string]any{
				"mimeType": avatarMime,
				"data":     base64.StdEncoding.EncodeToString(avatarBytes),
			},
		},
	)
	for _, g := range garments {
		m := g.MIMEType
		if m == "" {
			m = "image/png"
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": m,
				"data":     base64.StdEncoding.EncodeToString(g.Bytes),
			},
		})
	}
	return a.callImageEditMulti(ctx, parts)
}

// GenerateGarmentPreviewCard creates a clean boutique product flat-lay illustration/photo for an Explore item
// when a retailer blocks image hotlinking so every Explore item is Try-On ready.
func (a *AIClient) GenerateGarmentPreviewCard(ctx context.Context, title, brand, colorName, slot string) ([]byte, error) {
	if !a.ImageEnabled() {
		return nil, errors.New("gemini api key is not configured for image generation")
	}
	prompt := fmt.Sprintf(
		`Create a crisp boutique e-commerce studio product photograph (clean front-facing flat-lay on a solid soft warm-white background #FAF8F4, zero text, zero watermarks, zero models or hangers) of a single fashion item: %s (garment type: %s, color: %s, aesthetic inspired by %s). Soft even natural studio lighting with a very gentle shadow, realistic fabric texture and tailoring, centered cleanly for virtual try-on.`,
		title, slot, colorName, brand,
	)
	parts := []map[string]any{{"text": prompt}}
	return a.callImageEditMulti(ctx, parts)
}

func (a *AIClient) callImageEditMulti(ctx context.Context, parts []map[string]any) ([]byte, error) {
	var lastErr error
	for _, model := range a.imageModelsOrder() {
		imgBytes, err := a.callSingleImageModel(ctx, model, parts)
		if err == nil && len(imgBytes) > 0 {
			return imgBytes, nil
		}
		lastErr = err
		// If explicitly safety-filtered, don't loop futilely unless a fallback might help;
		// actually breaking immediately preserves fast graceful 422 response.
		if errors.Is(err, ErrSafetyFiltered) {
			return nil, err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("image generation did not return an image")
	}
	return nil, lastErr
}

func (a *AIClient) callSingleImageModel(ctx context.Context, model string, parts []map[string]any) ([]byte, error) {
	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": parts,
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
	rawResp, err := ai.DoGeminiGenerateContent(ctx, a.callOptions(ctx, "", ""), model, bodyBytes)
	if err != nil {
		return nil, fmt.Errorf("gemini image model %s failed: %w", model, err)
	}
	respBytes := rawResp.Body

	var parsed struct {
		PromptFeedback *struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text       string `json:"text"`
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
	if parsed.PromptFeedback != nil && parsed.PromptFeedback.BlockReason != "" {
		return nil, fmt.Errorf("%w (%s)", ErrSafetyFiltered, parsed.PromptFeedback.BlockReason)
	}

	var finishReasons []string
	for _, c := range parsed.Candidates {
		if c.FinishReason != "" {
			finishReasons = append(finishReasons, c.FinishReason)
		}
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

	for _, fr := range finishReasons {
		upper := strings.ToUpper(fr)
		if strings.Contains(upper, "SAFETY") || strings.Contains(upper, "PROHIBITED") || strings.Contains(upper, "BLOCKLIST") || upper == "IMAGE_OTHER" || upper == "NO_IMAGE" {
			return nil, fmt.Errorf("%w (%s)", ErrSafetyFiltered, fr)
		}
	}
	return nil, fmt.Errorf("model %s returned no image data", model)
}

// --- Grounded AI Style Explore & Smart Shopper ---

// ExploreAIItem is one recommendation parsed from Gemini grounded search output.
type ExploreAIItem struct {
	Title         string   `json:"title"`
	Brand         string   `json:"brand"`
	Retailer      string   `json:"retailer"`
	Category      string   `json:"category"`
	GarmentSlot   string   `json:"garment_slot"`
	Color         string   `json:"color"`
	PriceEstimate string   `json:"price_estimate"`
	ProductURL    string   `json:"product_url"`
	ImageURL      string   `json:"image_url"`
	WhyItFits     string   `json:"why_it_fits"`
	StyleTags     []string `json:"style_tags"`
}

// ExploreAIResponse holds the AI style profile + discovered real products.
type ExploreAIResponse struct {
	StyleProfile    ExploreStyleProfile `json:"style_profile"`
	Recommendations []ExploreAIItem     `json:"recommendations"`
}

// ExploreShopWithGrounding uses Gemini with Google Search grounding + Personal Space visual & text context
// to find real, fashionable clothing items to shop and try on.
func (a *AIClient) ExploreShopWithGrounding(
	ctx context.Context,
	userID string,
	requestedModel string,
	mode string,
	userPrompt string,
	garmentSlot string,
	budget string,
	tilesContext string,
	closetSummary string,
	inspoImages []InlineImageInput,
) (*ExploreAIResponse, string, error) {
	if !a.Enabled() {
		return nil, "", errors.New("ai provider is not configured")
	}
	model := a.resolveModel(requestedModel)

	modeInstruction := `MODE: MATCH MY STYLE — Find real, currently available clothing pieces that seamlessly harmonize with her aesthetic, color palette, silhouettes, and existing closet so she can effortlessly mix & match them.`
	if mode == "expand_style" {
		modeInstruction = `MODE: FASHIONABLE NEW IDEAS (EXPAND STYLE) — Keep her flattering proportions and taste in mind, while gently introducing fresh, current, elevated silhouettes, textures, or accent colors she doesn't already own to expand her wardrobe creatively.`
	}

	slotFilter := "Any wardrobe slot (curate a balanced variety of tops, bottoms, dresses, outerwear, shoes, or accessories)."
	if ValidGarmentSlots[garmentSlot] {
		slotFilter = fmt.Sprintf("Focus primarily on garment_slot = %q.", garmentSlot)
	}
	budgetLine := "No strict price cap — suggest stylish, well-reviewed options across accessible boutique and contemporary brands."
	if strings.TrimSpace(budget) != "" {
		budgetLine = "Target budget: " + strings.TrimSpace(budget)
	}
	reqLine := strings.TrimSpace(userPrompt)
	if reqLine == "" {
		reqLine = "Curate 6 standout, real, wearable pieces tailored to my Personal Space notes, inspiration photos, and current closet."
	}

	promptText := fmt.Sprintf(`You are Closet's editorial personal shopper and fashion scout. Use Google Search to find REAL, currently available fashion pieces from reputable retailers (e.g. Madewell, Quince, Everlane, Sézane, Aritzia, J.Crew, Anthropologie, Nordstrom, Abercrombie, Mango, Reformation, Zara, Banana Republic, Free People, Nike, Adidas, etc.).

%s
SLOT FOCUS: %s
BUDGET: %s
USER REQUEST: %s

PERSONAL SPACE TILES CONTEXT:
%s

EXISTING CLOSET SUMMARY:
%s

Inspect any attached inspiration photos from her Personal Space tiles alongside her notes and closet above.
Return ONLY a single valid JSON object (no markdown commentary outside the JSON) matching this exact structure:
{
  "style_profile": {
    "headline": "Short 4-7 word boutique style title (e.g. Warm Minimalist with Effortless Tailoring)",
    "summary": "2 warm, insightful sentences describing her personal style based on her tiles & closet.",
    "signature_vibes": ["vibe 1", "vibe 2", "vibe 3", "vibe 4"],
    "color_palette": ["color 1", "color 2", "color 3", "color 4"],
    "mode_note": "1 short sentence explaining how these picks match or expand her style."
  },
  "recommendations": [
    {
      "title": "Exact real product name",
      "brand": "Brand name",
      "retailer": "Retailer name (e.g. Nordstrom, Madewell, Quince)",
      "category": "one of: top, bottom, dress, outerwear, shoes, bag, accessory, activewear, other",
      "garment_slot": "one of: upper, lower, dress, outerwear, socks, shoes, underwear, bra, accessory",
      "color": "Specific colorway (e.g. Warm Oat, Espresso, Soft Sage)",
      "price_estimate": "$XX - $YY or $XX",
      "product_url": "Real https:// product or retailer search URL discovered via Google Search",
      "image_url": "Direct https:// product image URL if found, or empty string",
      "why_it_fits": "1-2 sentences tying directly back to her Personal Space tiles or existing Closet pieces",
      "style_tags": ["tag1", "tag2", "tag3"]
    }
  ]
}
Return 6 diverse, real items.`,
		modeInstruction, slotFilter, budgetLine, reqLine, tilesContext, closetSummary,
	)

	parts := make([]map[string]any, 0, len(inspoImages)+1)
	parts = append(parts, map[string]any{"text": promptText})
	for _, img := range inspoImages {
		if len(img.Bytes) == 0 {
			continue
		}
		m := img.MIMEType
		if m == "" {
			m = "image/jpeg"
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": m,
				"data":     base64.StdEncoding.EncodeToString(img.Bytes),
			},
		})
	}

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"role":  "user",
				"parts": parts,
			},
		},
		"tools": []map[string]any{
			{"google_search": map[string]any{}},
		},
		"generationConfig": map[string]any{
			"temperature": 0.5,
		},
	}

	rawText, groundingURLs, err := a.generateTextWithGrounding(ctx, userID, "", model, payload)
	if err != nil {
		// Graceful fallback without search tool if grounded search quota/model fails
		delete(payload, "tools")
		payload["generationConfig"] = map[string]any{
			"temperature":      0.5,
			"responseMimeType": "application/json",
		}
		rawText, err = a.generateText(ctx, userID, "", model, payload)
		if err != nil {
			return nil, model, err
		}
	}

	var parsed ExploreAIResponse
	if err := json.Unmarshal([]byte(extractJSONObject(rawText)), &parsed); err != nil {
		return nil, model, fmt.Errorf("parse explore recommendations json: %w", err)
	}

	for i := range parsed.Recommendations {
		r := &parsed.Recommendations[i]
		r.Title = strings.TrimSpace(r.Title)
		r.Brand = strings.TrimSpace(r.Brand)
		r.Retailer = strings.TrimSpace(r.Retailer)
		if r.Retailer == "" {
			r.Retailer = r.Brand
		}
		r.Category = normalizeCategory(r.Category)
		r.GarmentSlot = NormalizeGarmentSlot(r.GarmentSlot, r.Category, "", r.Title)
		r.Color = strings.TrimSpace(r.Color)
		r.PriceEstimate = strings.TrimSpace(r.PriceEstimate)
		r.WhyItFits = strings.TrimSpace(r.WhyItFits)
		r.StyleTags = cleanStringSlice(r.StyleTags, 6)
		// Ensure product URL is safe https:// (fallback to clean Google Shopping search if missing or invalid)
		r.ProductURL = sanitizeShoppingURL(r.ProductURL, r.Brand, r.Title, groundingURLs)
	}

	return &parsed, model, nil
}

// RunCustomRoutineAI executes a natural-language style_profile or custom AI Routine over linked tiles + wardrobe.
func (a *AIClient) RunCustomRoutineAI(ctx context.Context, userID string, routine *AIRoutine, tilesContext, wardrobeContext string) (*RoutineSummary, error) {
	if !a.Enabled() {
		return &RoutineSummary{
			Message:    "Routine reviewed your linked tiles (configure AI provider or GEMINI_API_KEY for AI analysis).",
			FinishedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}

	prompt := fmt.Sprintf(`You are Closet's personal AI Routine assistant.
ROUTINE NAME: %s
ROUTINE TYPE: %s
USER INSTRUCTIONS:
%s

LINKED PERSONAL SPACE TILES:
%s

CURRENT WARDROBE SUMMARY:
%s

Return ONLY valid JSON:
{
  "message": "Clear, encouraging 2-3 sentence summary of what you analyzed and discovered.",
  "highlights": ["3 to 5 concise bullet-point insights, style patterns, or actionable suggestions"]
}`, routine.Name, routine.RoutineType, routine.Instructions, tilesContext, wardrobeContext)

	payload := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]any{{"text": prompt}}},
		},
		"generationConfig": map[string]any{
			"temperature":      0.45,
			"responseMimeType": "application/json",
		},
	}

	raw, err := a.generateText(ctx, userID, "", a.defaultModel, payload)
	if err != nil {
		return nil, err
	}
	var res struct {
		Message    string   `json:"message"`
		Highlights []string `json:"highlights"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &res); err != nil {
		return &RoutineSummary{
			Message:    strings.TrimSpace(raw),
			FinishedAt: time.Now().UTC().Format(time.RFC3339),
		}, nil
	}
	return &RoutineSummary{
		Message:    strings.TrimSpace(res.Message),
		Highlights: cleanStringSlice(res.Highlights, 8),
		FinishedAt: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// --- AI Stylist Chat ---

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
	GarmentSlot  string   `json:"garment_slot,omitempty"`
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
			GarmentSlot:  it.GarmentSlot,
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
	userID string,
	threadID string,
	requestedModel string,
	prefs *StylistPreferences,
	weather *WeatherSnapshot,
	items []WardrobeItem,
	history []StylistMessage,
	spaceStyleContext string,
	userPrompt string,
) (*StylistResponse, string, error) {
	if !a.Enabled() {
		return nil, "", errors.New("ai provider is not configured")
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
	if strings.TrimSpace(spaceStyleContext) != "" {
		customRules += "\nUSER'S PERSONAL SPACE STYLE NOTES:\n" + strings.TrimSpace(spaceStyleContext) + "\n"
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

	rawText, err := a.generateText(ctx, userID, threadID, model, payload)
	if err != nil {
		return nil, model, err
	}

	var parsed StylistResponse
	if err := json.Unmarshal([]byte(extractJSONObject(rawText)), &parsed); err != nil {
		return &StylistResponse{Message: strings.TrimSpace(rawText), Outfits: []SuggestedOutfit{}}, model, nil
	}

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

// GeneratePackingPlan builds or refines a smart capsule packing list and day-by-day outfit schedule,
// automatically incorporating the user's Personal Space Travel Essentials checklists.
func (a *AIClient) GeneratePackingPlan(
	ctx context.Context,
	userID string,
	threadID string,
	requestedModel string,
	destination string,
	startDate string,
	endDate string,
	daysCount int,
	occasionNotes string,
	weather *WeatherSnapshot,
	items []WardrobeItem,
	travelEssentials []string,
	existing *PackingTrip,
	userMessage string,
) (*PackingAIResponse, string, error) {
	if !a.Enabled() {
		return nil, "", errors.New("ai provider is not configured")
	}
	model := a.resolveModel(requestedModel)
	if daysCount <= 0 {
		daysCount = 3
	}

	catalog := buildCompactCatalog(items, false)
	catalogJSON, _ := json.Marshal(catalog)
	weatherJSON, _ := json.Marshal(weather)

	essentialsContext := ""
	if len(travelEssentials) > 0 {
		essentialsContext = "\nUSER'S PERSONAL SPACE TRAVEL ESSENTIALS CHECKLIST (ALWAYS INCLUDE THESE ITEMS IN packing_items!):\n- " + strings.Join(travelEssentials, "\n- ") + "\n"
	}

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
4. Always include every item from the user's Personal Space Travel Essentials checklist above (if provided), plus practical basics.`,
		destination, startDate, endDate, daysCount, occasionNotes,
		string(weatherJSON), essentialsContext, string(catalogJSON), existingContext,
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

	rawText, err := a.generateText(ctx, userID, threadID, model, payload)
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

func (a *AIClient) generateText(ctx context.Context, userID, threadID, model string, payload map[string]any) (string, error) {
	txt, _, err := a.generateTextWithGrounding(ctx, userID, threadID, model, payload)
	return txt, err
}

func (a *AIClient) generateTextWithGrounding(ctx context.Context, userID, threadID, model string, payload map[string]any) (string, []string, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	rawResp, err := ai.DoGeminiGenerateContent(ctx, a.callOptions(ctx, userID, threadID), model, bodyBytes)
	if err != nil {
		return "", nil, fmt.Errorf("ai model %s failed: %w", model, err)
	}
	respBytes := rawResp.Body

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
			GroundingMetadata *struct {
				GroundingChunks []struct {
					Web *struct {
						URI   string `json:"uri"`
						Title string `json:"title"`
					} `json:"web"`
				} `json:"groundingChunks"`
			} `json:"groundingMetadata"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", nil, err
	}
	var sb strings.Builder
	var urls []string
	for _, c := range parsed.Candidates {
		if c.GroundingMetadata != nil {
			for _, ch := range c.GroundingMetadata.GroundingChunks {
				if ch.Web != nil && strings.HasPrefix(ch.Web.URI, "https://") {
					urls = append(urls, ch.Web.URI)
				}
			}
		}
		for _, p := range c.Content.Parts {
			sb.WriteString(p.Text)
		}
		if sb.Len() > 0 {
			break
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", urls, errors.New("gemini returned empty response")
	}
	return out, urls, nil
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

package domain

import (
	"strings"
	"time"

	"github.com/jaymart1983/homelab-ops/platform/pkg/ai"
)

// Options configures optional Closet AI and build metadata settings.
type Options struct {
	GeminiAPIKey     string
	GeminiModel      string
	GeminiImageModel string
	AppCommit        string
	AffiliateWrapURL string
}

// AIEnabled reports whether an AI provider (agy bridge or Gemini API key) is configured.
func (o Options) AIEnabled() bool {
	return ai.IsConfigured(o.GeminiAPIKey)
}

// ValidCategories enumerates allowed wardrobe item categories.
var ValidCategories = map[string]bool{
	"top": true, "bottom": true, "dress": true, "outerwear": true,
	"shoes": true, "bag": true, "accessory": true, "activewear": true, "other": true,
}

// ValidGarmentSlots enumerates body/layering slots for Closet filtering and Virtual Try-On.
var ValidGarmentSlots = map[string]bool{
	"upper":     true,
	"lower":     true,
	"dress":     true,
	"outerwear": true,
	"socks":     true,
	"shoes":     true,
	"underwear": true,
	"bra":       true,
	"accessory": true,
}

// ValidFabricWeights enumerates allowed garment weights.
var ValidFabricWeights = map[string]bool{
	"light": true, "medium": true, "heavy": true,
}

// ValidFormalities enumerates allowed formality levels.
var ValidFormalities = map[string]bool{
	"casual": true, "smart_casual": true, "business": true, "formal": true, "active": true,
}

// ValidImageVariants enumerates allowed item image variants.
var ValidImageVariants = map[string]bool{
	"cutout": true, "polished": true, "original": true,
}

// ValidSourceTypes enumerates allowed ingest source types.
var ValidSourceTypes = map[string]bool{
	"upload":       true,
	"camera":       true,
	"share":        true,
	"google_photos": true,
	"shared_album": true,
	"space_tile":   true,
	"routine_sync": true,
}

// ValidRoutineTypes enumerates supported AI routine types.
var ValidRoutineTypes = map[string]bool{
	"closet_sync":   true,
	"style_profile": true,
	"custom":        true,
}

// ValidRoutineSchedules enumerates supported routine schedules.
var ValidRoutineSchedules = map[string]bool{
	"manual":   true,
	"hourly":   true,
	"every_6h": true,
	"daily":    true,
}

// WardrobeItem represents a single garment or accessory in core.wardrobe_items.
type WardrobeItem struct {
	ID                 string     `json:"id"`
	UserID             string     `json:"user_id"`
	Title              string     `json:"title"`
	Category           string     `json:"category"`
	GarmentSlot        string     `json:"garment_slot"`
	Subcategory        string     `json:"subcategory"`
	Colors             []string   `json:"colors"`
	Pattern            string     `json:"pattern"`
	FabricWeight       string     `json:"fabric_weight"`
	Formality          string     `json:"formality"`
	Seasons            []string   `json:"seasons"`
	Tags               []string   `json:"tags"`
	Notes              string     `json:"notes"`
	OriginalImagePath  string     `json:"-"`
	CutoutImagePath    string     `json:"-"`
	PolishedImagePath  string     `json:"-"`
	ActiveImageVariant string     `json:"active_image_variant"`
	HasCutout          bool       `json:"has_cutout"`
	HasPolished        bool       `json:"has_polished"`
	HasOriginal        bool       `json:"has_original"`
	ActiveImageURL     string     `json:"active_image_url"`
	CutoutImageURL     string     `json:"cutout_image_url,omitempty"`
	PolishedImageURL   string     `json:"polished_image_url,omitempty"`
	OriginalImageURL   string     `json:"original_image_url,omitempty"`
	SourceType         string     `json:"source_type"`
	SourceRef          string     `json:"source_ref,omitempty"`
	SourceTileID       *string    `json:"source_tile_id,omitempty"`
	SourceAlbumURL     string     `json:"source_album_url,omitempty"`
	SourceImageHash    string     `json:"source_image_hash,omitempty"`
	InLaundry          bool       `json:"in_laundry"`
	WearCount          int        `json:"wear_count"`
	LastWornAt         *time.Time `json:"last_worn_at,omitempty"`
	Favorite           bool       `json:"favorite"`
	Archived           bool       `json:"archived"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// PopulateImageURLs sets derived authenticated image URLs on the item.
func (w *WardrobeItem) PopulateImageURLs() {
	if w == nil || w.ID == "" {
		return
	}
	v := w.UpdatedAt.Unix()
	w.HasOriginal = w.OriginalImagePath != ""
	w.HasCutout = w.CutoutImagePath != ""
	w.HasPolished = w.PolishedImagePath != ""
	if w.HasOriginal {
		w.OriginalImageURL = "/api/items/" + w.ID + "/image/original?v=" + itoa64(v)
	}
	if w.HasCutout {
		w.CutoutImageURL = "/api/items/" + w.ID + "/image/cutout?v=" + itoa64(v)
	}
	if w.HasPolished {
		w.PolishedImageURL = "/api/items/" + w.ID + "/image/polished?v=" + itoa64(v)
	}
	switch w.ActiveImageVariant {
	case "polished":
		if w.HasPolished {
			w.ActiveImageURL = w.PolishedImageURL
			return
		}
	case "original":
		if w.HasOriginal {
			w.ActiveImageURL = w.OriginalImageURL
			return
		}
	}
	if w.HasCutout {
		w.ActiveImageURL = w.CutoutImageURL
	} else if w.HasPolished {
		w.ActiveImageURL = w.PolishedImageURL
	} else if w.HasOriginal {
		w.ActiveImageURL = w.OriginalImageURL
	}
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Consideration is a toggleable stylist rule stored in stylist_preferences.considerations.
type Consideration struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// DefaultConsiderations returns the pre-seeded stylist considerations list.
func DefaultConsiderations() []Consideration {
	return []Consideration{
		{
			ID:          "live_weather",
			Label:       "Live Local Weather",
			Description: "Factor in current temperature, high/low, precipitation, and wind from your location.",
			Enabled:     true,
		},
		{
			ID:          "indoors_outdoors",
			Label:       "Indoors vs. Outdoors & Layering",
			Description: "Suggest removable layers for chilly AC, breezy transitions, or outdoor plans.",
			Enabled:     true,
		},
		{
			ID:          "walking_comfort",
			Label:       "Walking & Shoe Comfort",
			Description: "Match footwear to how much walking or standing the day involves.",
			Enabled:     true,
		},
		{
			ID:          "occasion_dress_code",
			Label:       "Occasion & Dress Code",
			Description: "Align formality and polish with work, dinner, errands, or events.",
			Enabled:     true,
		},
		{
			ID:          "color_silhouette",
			Label:       "Color & Silhouette Balance",
			Description: "Balance proportions, textures, and harmonious color palettes.",
			Enabled:     true,
		},
		{
			ID:          "avoid_recently_worn",
			Label:       "Avoid Recently Worn",
			Description: "Rotate fresh pieces when optional laundry & wear tracking is enabled.",
			Enabled:     false,
		},
	}
}

// StylistPreferences stores per-user stylist configuration.
type StylistPreferences struct {
	UserID                string          `json:"user_id"`
	HomeLocation          string          `json:"home_location"`
	HomeLat               *float64        `json:"home_lat,omitempty"`
	HomeLon               *float64        `json:"home_lon,omitempty"`
	TempUnit              string          `json:"temp_unit"`
	EnableLaundryTracking bool            `json:"enable_laundry_tracking"`
	Considerations        []Consideration `json:"considerations"`
	CustomStyleRules      string          `json:"custom_style_rules"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

// WeatherDay summarizes one forecast day.
type WeatherDay struct {
	Date         string  `json:"date"`
	TempHigh     float64 `json:"temp_high"`
	TempLow      float64 `json:"temp_low"`
	PrecipProb   int     `json:"precip_prob"`
	WeatherCode  int     `json:"weather_code"`
	Condition    string  `json:"condition"`
	Icon         string  `json:"icon"`
	WindSpeedMax float64 `json:"wind_speed_max"`
}

// WeatherSnapshot captures live local or destination weather context.
type WeatherSnapshot struct {
	Location     string       `json:"location"`
	Latitude     float64      `json:"latitude,omitempty"`
	Longitude    float64      `json:"longitude,omitempty"`
	TempUnit     string       `json:"temp_unit"`
	CurrentTemp  float64      `json:"current_temp,omitempty"`
	FeelsLike    float64      `json:"feels_like,omitempty"`
	WindSpeed    float64      `json:"wind_speed,omitempty"`
	Condition    string       `json:"condition,omitempty"`
	Icon         string       `json:"icon,omitempty"`
	Summary      string       `json:"summary"`
	SeasonalNote string       `json:"seasonal_note,omitempty"`
	Days         []WeatherDay `json:"days,omitempty"`
	FetchedAt    string       `json:"fetched_at,omitempty"`
}

// Outfit represents a saved outfit in core.outfits.
type Outfit struct {
	ID             string           `json:"id"`
	UserID         string           `json:"user_id"`
	Name           string           `json:"name"`
	Occasion       string           `json:"occasion"`
	Notes          string           `json:"notes"`
	ItemIDs        []string         `json:"item_ids"`
	Items          []WardrobeItem   `json:"items,omitempty"`
	WeatherContext *WeatherSnapshot `json:"weather_context,omitempty"`
	Favorite       bool             `json:"favorite"`
	WornDates      []string         `json:"worn_dates"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

// SuggestedOutfit is an AI-generated outfit suggestion returned inside a stylist chat turn.
type SuggestedOutfit struct {
	Name       string   `json:"name"`
	Reasoning  string   `json:"reasoning"`
	ItemIDs    []string `json:"item_ids"`
	StylingTip string   `json:"styling_tip"`
	WeatherFit string   `json:"weather_fit"`
}

// StylistThread represents a chat thread in core.stylist_threads.
type StylistThread struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// StylistMessage represents a single turn in core.stylist_messages.
type StylistMessage struct {
	ID               string            `json:"id"`
	ThreadID         string            `json:"thread_id"`
	Role             string            `json:"role"`
	Content          string            `json:"content"`
	SuggestedOutfits []SuggestedOutfit `json:"suggested_outfits"`
	WeatherSnapshot  *WeatherSnapshot  `json:"weather_snapshot,omitempty"`
	Model            string            `json:"model"`
	CreatedAt        time.Time         `json:"created_at"`
}

// PackingItem represents a single checklist item inside a packing trip.
type PackingItem struct {
	ID             string `json:"id"`
	WardrobeItemID string `json:"wardrobe_item_id,omitempty"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Quantity       int    `json:"quantity"`
	Packed         bool   `json:"packed"`
	Notes          string `json:"notes,omitempty"`
}

// DayPlan represents one day's outfit plan on a packing trip.
type DayPlan struct {
	Day           int      `json:"day"`
	Label         string   `json:"label"`
	Weather       string   `json:"weather"`
	OutfitItemIDs []string `json:"outfit_item_ids"`
	Notes         string   `json:"notes"`
}

// PackingChatMessage stores conversational refinements for a trip.
type PackingChatMessage struct {
	Role      string `json:"role"`
	Content   string `json:"content"`
	Model     string `json:"model,omitempty"`
	CreatedAt string `json:"created_at"`
}

// PackingTrip represents a trip in core.packing_trips.
type PackingTrip struct {
	ID              string               `json:"id"`
	UserID          string               `json:"user_id"`
	Title           string               `json:"title"`
	Destination     string               `json:"destination"`
	DestLat         *float64             `json:"dest_lat,omitempty"`
	DestLon         *float64             `json:"dest_lon,omitempty"`
	StartDate       string               `json:"start_date,omitempty"`
	EndDate         string               `json:"end_date,omitempty"`
	DaysCount       int                  `json:"days_count"`
	OccasionNotes   string               `json:"occasion_notes"`
	WeatherForecast *WeatherSnapshot     `json:"weather_forecast,omitempty"`
	PackingItems    []PackingItem        `json:"packing_items"`
	DayPlans        []DayPlan            `json:"day_plans"`
	ChatHistory     []PackingChatMessage `json:"chat_history"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
}

// GarmentAnalysis holds Gemini Vision auto-tagging output.
type GarmentAnalysis struct {
	Title        string   `json:"title"`
	Category     string   `json:"category"`
	GarmentSlot  string   `json:"garment_slot"`
	Subcategory  string   `json:"subcategory"`
	Colors       []string `json:"colors"`
	Pattern      string   `json:"pattern"`
	FabricWeight string   `json:"fabric_weight"`
	Formality    string   `json:"formality"`
	Seasons      []string `json:"seasons"`
	Tags         []string `json:"tags"`
	Notes        string   `json:"notes"`
}

// --- Personal Space Tiles ---

// SpaceChecklistItem is a single toggleable item inside a checklist block.
type SpaceChecklistItem struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Checked bool   `json:"checked"`
}

// SpaceBlock is a modular content block inside a Personal Space tile.
type SpaceBlock struct {
	ID        string               `json:"id"`
	Type      string               `json:"type"` // text | checklist | link | album_link | photo
	Title     string               `json:"title"`
	Content   string               `json:"content,omitempty"`
	Items     []SpaceChecklistItem `json:"items,omitempty"`
	URL       string               `json:"url,omitempty"`
	ImagePath string               `json:"image_path,omitempty"`
	ImageURL  string               `json:"image_url,omitempty"`
	CreatedAt string               `json:"created_at,omitempty"`
}

// SpaceTile represents a customizable Personal Space tile in core.space_tiles.
type SpaceTile struct {
	ID          string       `json:"id"`
	UserID      string       `json:"user_id"`
	Title       string       `json:"title"`
	Slug        string       `json:"slug"`
	Icon        string       `json:"icon"`
	ColorAccent string       `json:"color_accent"`
	Description string       `json:"description"`
	Blocks      []SpaceBlock `json:"blocks"`
	Pinned      bool         `json:"pinned"`
	SortOrder   int          `json:"sort_order"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// PopulateBlockURLs derives authenticated photo URLs for any photo blocks in the tile.
func (t *SpaceTile) PopulateBlockURLs() {
	if t == nil || t.ID == "" {
		return
	}
	for i := range t.Blocks {
		if t.Blocks[i].Type == "photo" && t.Blocks[i].ImagePath != "" {
			parts := strings.Split(t.Blocks[i].ImagePath, "/")
			fname := parts[len(parts)-1]
			t.Blocks[i].ImageURL = "/api/space/photos/" + t.ID + "/" + fname
		}
	}
}

// --- Tile-Linked AI Routines ---

// RoutineSummary holds structured summary data from a routine's latest run.
type RoutineSummary struct {
	Message      string   `json:"message,omitempty"`
	AddedCount   int      `json:"added_count"`
	UpdatedCount int      `json:"updated_count"`
	RemovedCount int      `json:"removed_count"`
	Highlights   []string `json:"highlights,omitempty"`
	FinishedAt   string   `json:"finished_at,omitempty"`
}

// RoutineLogEntry records a timestamped log line during a routine run.
type RoutineLogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"` // info | ok | warn | error
	Message string `json:"message"`
}

// AIRoutine represents a saved tile-linked AI routine in core.ai_routines.
type AIRoutine struct {
	ID            string          `json:"id"`
	UserID        string          `json:"user_id"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	RoutineType   string          `json:"routine_type"`
	LinkedTileIDs []string        `json:"linked_tile_ids"`
	Instructions  string          `json:"instructions"`
	Schedule      string          `json:"schedule"`
	Enabled       bool            `json:"enabled"`
	AutoPolish    bool            `json:"auto_polish"`
	SyncRemovals  bool            `json:"sync_removals"`
	LastRunAt     *time.Time      `json:"last_run_at,omitempty"`
	LastStatus    string          `json:"last_status"`
	LastSummary   *RoutineSummary `json:"last_summary,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// RoutineRun represents a single execution record in core.routine_runs.
type RoutineRun struct {
	ID           string            `json:"id"`
	RoutineID    string            `json:"routine_id"`
	UserID       string            `json:"user_id"`
	Status       string            `json:"status"`
	AddedCount   int               `json:"added_count"`
	UpdatedCount int               `json:"updated_count"`
	RemovedCount int               `json:"removed_count"`
	LogEntries   []RoutineLogEntry `json:"log_entries"`
	ErrorMessage string            `json:"error_message,omitempty"`
	StartedAt    time.Time         `json:"started_at"`
	FinishedAt   *time.Time        `json:"finished_at,omitempty"`
}

// --- Virtual Try-On Fitting Room ---

// TryOnAvatar represents a user's private full-body fitting room model.
type TryOnAvatar struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Label             string    `json:"label"`
	OriginalImagePath string    `json:"-"`
	PreparedImagePath string    `json:"-"`
	ActiveVariant     string    `json:"active_variant"`
	PrepNotes         string    `json:"prep_notes"`
	IsDefault         bool      `json:"is_default"`
	HasOriginal       bool      `json:"has_original"`
	HasPrepared       bool      `json:"has_prepared"`
	ActiveImageURL    string    `json:"active_image_url"`
	OriginalImageURL  string    `json:"original_image_url,omitempty"`
	PreparedImageURL  string    `json:"prepared_image_url,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// PopulateURLs sets authenticated image URLs on the fitting room avatar.
func (a *TryOnAvatar) PopulateURLs() {
	if a == nil || a.ID == "" {
		return
	}
	v := itoa64(a.UpdatedAt.Unix())
	a.HasOriginal = a.OriginalImagePath != ""
	a.HasPrepared = a.PreparedImagePath != ""
	if a.HasOriginal {
		a.OriginalImageURL = "/api/tryon/avatars/" + a.ID + "/image/original?v=" + v
	}
	if a.HasPrepared {
		a.PreparedImageURL = "/api/tryon/avatars/" + a.ID + "/image/prepared?v=" + v
	}
	if a.ActiveVariant == "prepared" && a.HasPrepared {
		a.ActiveImageURL = a.PreparedImageURL
	} else if a.HasOriginal {
		a.ActiveImageURL = a.OriginalImageURL
	}
}

// TryOnSelectedItem represents one garment layered into a Try-On render session.
type TryOnSelectedItem struct {
	Source   string `json:"source"` // closet | explore
	ID       string `json:"id"`
	Slot     string `json:"slot"`
	Title    string `json:"title"`
	ImageURL string `json:"image_url,omitempty"`
}

// TryOnSession represents a generated virtual try-on look in core.tryon_sessions.
type TryOnSession struct {
	ID              string              `json:"id"`
	UserID          string              `json:"user_id"`
	AvatarID        *string             `json:"avatar_id,omitempty"`
	Name            string              `json:"name"`
	SelectedItems   []TryOnSelectedItem `json:"selected_items"`
	ResultImagePath string              `json:"-"`
	ResultImageURL  string              `json:"result_image_url"`
	Notes           string              `json:"notes"`
	Favorite        bool                `json:"favorite"`
	CreatedAt       time.Time           `json:"created_at"`
}

// PopulateURL sets the authenticated render image URL on a try-on session.
func (s *TryOnSession) PopulateURL() {
	if s != nil && s.ID != "" && s.ResultImagePath != "" {
		s.ResultImageURL = "/api/tryon/sessions/" + s.ID + "/image"
	}
}

// --- AI Style Explore & Smart Shopper ---

// ExploreRecommendation represents a discovered real shoppable item in core.explore_recommendations.
type ExploreRecommendation struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	LinkedTileIDs     []string  `json:"linked_tile_ids"`
	Mode              string    `json:"mode"` // match_style | expand_style
	Prompt            string    `json:"prompt"`
	Title             string    `json:"title"`
	Brand             string    `json:"brand"`
	Retailer          string    `json:"retailer"`
	Category          string    `json:"category"`
	GarmentSlot       string    `json:"garment_slot"`
	Color             string    `json:"color"`
	PriceEstimate     string    `json:"price_estimate"`
	ProductURL        string    `json:"product_url"`
	ImageURL          string    `json:"image_url"`
	CachedImagePath   string    `json:"-"`
	DisplayImageURL   string    `json:"display_image_url"`
	WhyItFits         string    `json:"why_it_fits"`
	StyleTags         []string  `json:"style_tags"`
	SavedWishlist     bool      `json:"saved_wishlist"`
	AffiliateReadyURL string    `json:"affiliate_ready_url"`
	CreatedAt         time.Time `json:"created_at"`
}

// PopulateURLs sets DisplayImageURL (preferring local cached image for reliable Try-On & rendering).
func (r *ExploreRecommendation) PopulateURLs() {
	if r == nil || r.ID == "" {
		return
	}
	if r.CachedImagePath != "" {
		r.DisplayImageURL = "/api/explore/recommendations/" + r.ID + "/image"
	} else {
		r.DisplayImageURL = r.ImageURL
	}
	if r.AffiliateReadyURL == "" {
		r.AffiliateReadyURL = r.ProductURL
	}
}

// ExploreStyleProfile summarizes the user's style derived from linked Personal Space tiles & Closet.
type ExploreStyleProfile struct {
	Headline       string   `json:"headline"`
	Summary        string   `json:"summary"`
	SignatureVibes []string `json:"signature_vibes"`
	ColorPalette   []string `json:"color_palette"`
	ModeNote       string   `json:"mode_note,omitempty"`
}

// --- Normalizers ---

func normalizeCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "_")
	if ValidCategories[s] {
		return s
	}
	switch {
	case strings.Contains(s, "shirt"), strings.Contains(s, "blouse"), strings.Contains(s, "sweater"), strings.Contains(s, "tee"), strings.Contains(s, "tank"), strings.Contains(s, "knit"), strings.Contains(s, "cardigan"):
		return "top"
	case strings.Contains(s, "pant"), strings.Contains(s, "jean"), strings.Contains(s, "skirt"), strings.Contains(s, "short"), strings.Contains(s, "trouser"), strings.Contains(s, "legging"):
		return "bottom"
	case strings.Contains(s, "dress"), strings.Contains(s, "jumpsuit"), strings.Contains(s, "romper"):
		return "dress"
	case strings.Contains(s, "coat"), strings.Contains(s, "jacket"), strings.Contains(s, "blazer"), strings.Contains(s, "trench"), strings.Contains(s, "parka"), strings.Contains(s, "vest"):
		return "outerwear"
	case strings.Contains(s, "shoe"), strings.Contains(s, "boot"), strings.Contains(s, "sneaker"), strings.Contains(s, "heel"), strings.Contains(s, "flat"), strings.Contains(s, "sandal"), strings.Contains(s, "loafer"):
		return "shoes"
	case strings.Contains(s, "bag"), strings.Contains(s, "tote"), strings.Contains(s, "purse"), strings.Contains(s, "clutch"), strings.Contains(s, "backpack"), strings.Contains(s, "crossbody"):
		return "bag"
	case strings.Contains(s, "active"), strings.Contains(s, "workout"), strings.Contains(s, "athletic"), strings.Contains(s, "yoga"), strings.Contains(s, "gym"):
		return "activewear"
	case strings.Contains(s, "hat"), strings.Contains(s, "scarf"), strings.Contains(s, "belt"), strings.Contains(s, "jewel"), strings.Contains(s, "sunglass"), strings.Contains(s, "watch"), strings.Contains(s, "earring"), strings.Contains(s, "necklace"), strings.Contains(s, "sock"), strings.Contains(s, "bra"), strings.Contains(s, "underwear"):
		return "accessory"
	default:
		return "other"
	}
}

// NormalizeGarmentSlot maps explicit slot or garment category/subcategory/title into one of the 9 Try-On slots.
func NormalizeGarmentSlot(rawSlot, category, subcategory, title string) string {
	s := strings.ToLower(strings.TrimSpace(rawSlot))
	s = strings.ReplaceAll(s, " ", "_")
	if ValidGarmentSlots[s] {
		return s
	}
	hay := strings.ToLower(strings.TrimSpace(rawSlot + " " + subcategory + " " + title))
	switch {
	case strings.Contains(hay, "bralette") || strings.Contains(hay, "sports bra") || hasWord(hay, "bra"):
		return "bra"
	case strings.Contains(hay, "underwear") || strings.Contains(hay, "panties") || strings.Contains(hay, "brief") || strings.Contains(hay, "thong") || strings.Contains(hay, "lingerie") || strings.Contains(hay, "boxer"):
		return "underwear"
	case strings.Contains(hay, "sock") || strings.Contains(hay, "tights") || strings.Contains(hay, "stocking") || strings.Contains(hay, "hosiery"):
		return "socks"
	}
	switch normalizeCategory(category) {
	case "top":
		return "upper"
	case "bottom":
		return "lower"
	case "dress":
		return "dress"
	case "outerwear":
		return "outerwear"
	case "shoes":
		return "shoes"
	case "activewear":
		if strings.Contains(hay, "legging") || strings.Contains(hay, "short") || strings.Contains(hay, "pant") || strings.Contains(hay, "jogger") {
			return "lower"
		}
		return "upper"
	case "bag", "accessory":
		return "accessory"
	}
	// Fallback keyword check on title/subcategory
	switch {
	case strings.Contains(hay, "coat") || strings.Contains(hay, "jacket") || strings.Contains(hay, "blazer") || strings.Contains(hay, "cardigan") || strings.Contains(hay, "trench"):
		return "outerwear"
	case strings.Contains(hay, "dress") || strings.Contains(hay, "jumpsuit") || strings.Contains(hay, "romper"):
		return "dress"
	case strings.Contains(hay, "pant") || strings.Contains(hay, "jean") || strings.Contains(hay, "skirt") || strings.Contains(hay, "short") || strings.Contains(hay, "trouser") || strings.Contains(hay, "legging"):
		return "lower"
	case strings.Contains(hay, "shoe") || strings.Contains(hay, "boot") || strings.Contains(hay, "sneaker") || strings.Contains(hay, "heel") || strings.Contains(hay, "sandal") || strings.Contains(hay, "loafer") || strings.Contains(hay, "flat"):
		return "shoes"
	case strings.Contains(hay, "shirt") || strings.Contains(hay, "top") || strings.Contains(hay, "blouse") || strings.Contains(hay, "sweater") || strings.Contains(hay, "tee") || strings.Contains(hay, "tank") || strings.Contains(hay, "hoodie") || strings.Contains(hay, "pullover"):
		return "upper"
	default:
		return "accessory"
	}
}

func hasWord(hay, word string) bool {
	fields := strings.FieldsFunc(hay, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for _, f := range fields {
		if f == word {
			return true
		}
	}
	return false
}

func normalizeWeight(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if ValidFabricWeights[s] {
		return s
	}
	return "medium"
}

func normalizeFormality(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	if ValidFormalities[s] {
		return s
	}
	return "casual"
}

func cleanStringSlice(in []string, maxLen int) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(in))
	for _, v := range in {
		s := strings.TrimSpace(v)
		if s == "" {
			continue
		}
		key := strings.ToLower(s)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, s)
		if maxLen > 0 && len(out) >= maxLen {
			break
		}
	}
	return out
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

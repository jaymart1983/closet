package domain

import (
	"strings"
	"time"
)

// Options configures optional Closet AI and build metadata settings.
type Options struct {
	GeminiAPIKey     string
	GeminiModel      string
	GeminiImageModel string
	AppCommit        string
}

// AIEnabled reports whether Gemini API credentials are present.
func (o Options) AIEnabled() bool {
	return strings.TrimSpace(o.GeminiAPIKey) != ""
}

// ValidCategories enumerates allowed wardrobe item categories.
var ValidCategories = map[string]bool{
	"top": true, "bottom": true, "dress": true, "outerwear": true,
	"shoes": true, "bag": true, "accessory": true, "activewear": true, "other": true,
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
	"upload": true, "camera": true, "share": true, "google_photos": true, "shared_album": true,
}

// WardrobeItem represents a single garment or accessory in core.wardrobe_items.
type WardrobeItem struct {
	ID                 string     `json:"id"`
	UserID             string     `json:"user_id"`
	Title              string     `json:"title"`
	Category           string     `json:"category"`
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
	Date            string  `json:"date"`
	TempHigh        float64 `json:"temp_high"`
	TempLow         float64 `json:"temp_low"`
	PrecipProb      int     `json:"precip_prob"`
	WeatherCode     int     `json:"weather_code"`
	Condition       string  `json:"condition"`
	Icon            string  `json:"icon"`
	WindSpeedMax    float64 `json:"wind_speed_max"`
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
	Subcategory  string   `json:"subcategory"`
	Colors       []string `json:"colors"`
	Pattern      string   `json:"pattern"`
	FabricWeight string   `json:"fabric_weight"`
	Formality    string   `json:"formality"`
	Seasons      []string `json:"seasons"`
	Tags         []string `json:"tags"`
	Notes        string   `json:"notes"`
}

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
	case strings.Contains(s, "hat"), strings.Contains(s, "scarf"), strings.Contains(s, "belt"), strings.Contains(s, "jewel"), strings.Contains(s, "sunglass"), strings.Contains(s, "watch"), strings.Contains(s, "earring"), strings.Contains(s, "necklace"):
		return "accessory"
	default:
		return "other"
	}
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

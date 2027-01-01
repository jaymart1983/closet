package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jaymart1983/homelab-ops/platform/pkg/config"
)

// ErrNotFound is returned when a requested domain record does not exist or belongs to another user.
var ErrNotFound = errors.New("not found")

// Service orchestrates Closet's PostgreSQL persistence, image processing, Gemini AI, weather, routines, try-on, explore, and ingest flows.
type Service struct {
	DB       *pgxpool.Pool
	Cfg      *config.Config
	Storage  *Storage
	Opts     Options
	AI       *AIClient
	Weather  *WeatherClient
	cancelBg context.CancelFunc
}

// NewService creates a Closet domain Service.
func NewService(pool *pgxpool.Pool, cfg *config.Config, storage *Storage, opts Options) *Service {
	return &Service{
		DB:      pool,
		Cfg:     cfg,
		Storage: storage,
		Opts:    opts,
		AI:      NewAIClientFromConfig(cfg, opts.GeminiAPIKey, opts.GeminiModel, opts.GeminiImageModel),
		Weather: NewWeatherClient(),
	}
}

// Close releases any background resources.
func (s *Service) Close() {
	if s.cancelBg != nil {
		s.cancelBg()
	}
}

// --- Wardrobe Items ---

// ItemFilter filters wardrobe queries.
type ItemFilter struct {
	Category       string
	GarmentSlot    string
	Search         string
	FavoriteOnly   bool
	IncludeLaundry bool
	ExcludeLaundry bool
	IncludeArchive bool
	Limit          int
}

const wardrobeItemCols = `id, user_id, title, category, garment_slot, subcategory, colors, pattern, fabric_weight, formality,
		       seasons, tags, notes, original_image_path, cutout_image_path, polished_image_path,
		       active_image_variant, source_type, source_ref, source_tile_id, source_album_url, source_image_hash,
		       in_laundry, wear_count, last_worn_at, favorite, archived, created_at, updated_at`

// ListItems returns wardrobe items belonging to userID.
func (s *Service) ListItems(ctx context.Context, userID string, f ItemFilter) ([]WardrobeItem, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 250
	}
	var conds []string
	var args []any
	argN := 1

	conds = append(conds, fmt.Sprintf("user_id = $%d", argN))
	args = append(args, userID)
	argN++

	if !f.IncludeArchive {
		conds = append(conds, "archived = FALSE")
	}
	if f.Category != "" && f.Category != "all" {
		conds = append(conds, fmt.Sprintf("category = $%d", argN))
		args = append(args, f.Category)
		argN++
	}
	if f.GarmentSlot != "" && f.GarmentSlot != "all" {
		conds = append(conds, fmt.Sprintf("garment_slot = $%d", argN))
		args = append(args, f.GarmentSlot)
		argN++
	}
	if f.FavoriteOnly {
		conds = append(conds, "favorite = TRUE")
	}
	if f.ExcludeLaundry {
		conds = append(conds, "in_laundry = FALSE")
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		conds = append(conds, fmt.Sprintf(
			"(LOWER(title) LIKE $%d OR LOWER(subcategory) LIKE $%d OR LOWER(garment_slot) LIKE $%d OR LOWER(pattern) LIKE $%d OR LOWER(notes) LIKE $%d OR LOWER(colors::text) LIKE $%d OR LOWER(tags::text) LIKE $%d)",
			argN, argN, argN, argN, argN, argN, argN,
		))
		args = append(args, like)
		argN++
	}

	query := fmt.Sprintf(`
		SELECT %s
		FROM core.wardrobe_items
		WHERE %s
		ORDER BY favorite DESC, created_at DESC
		LIMIT $%d
	`, wardrobeItemCols, strings.Join(conds, " AND "), argN)
	args = append(args, f.Limit)

	rows, err := s.DB.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WardrobeItem, 0)
	for rows.Next() {
		it, err := scanWardrobeItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// GetItem fetches a single wardrobe item owned by userID.
func (s *Service) GetItem(ctx context.Context, userID, itemID string) (*WardrobeItem, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT `+wardrobeItemCols+`
		FROM core.wardrobe_items
		WHERE id = $1 AND user_id = $2
	`, itemID, userID)
	it, err := scanWardrobeItem(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &it, nil
}

// ItemCreateMeta holds provenance metadata when creating a wardrobe item from raw image bytes.
type ItemCreateMeta struct {
	SourceType      string
	SourceRef       string
	FallbackTitle   string
	SourceTileID    *string
	SourceAlbumURL  string
	SourceImageHash string
}

// CreateItemFromBytes processes raw image bytes -> saves original + instant cutout ->
// runs Gemini Vision auto-tagging -> inserts into core.wardrobe_items.
func (s *Service) CreateItemFromBytes(ctx context.Context, userID string, rawBytes []byte, sourceType, sourceRef, fallbackTitle string) (*WardrobeItem, error) {
	return s.CreateItemFromBytesWithMeta(ctx, userID, rawBytes, ItemCreateMeta{
		SourceType:    sourceType,
		SourceRef:     sourceRef,
		FallbackTitle: fallbackTitle,
	})
}

// CreateItemFromBytesWithMeta creates a wardrobe item with full provenance tracking for Personal Space & AI Routines.
func (s *Service) CreateItemFromBytesWithMeta(ctx context.Context, userID string, rawBytes []byte, meta ItemCreateMeta) (*WardrobeItem, error) {
	sourceType := meta.SourceType
	if !ValidSourceTypes[sourceType] {
		sourceType = "upload"
	}
	imageHash := strings.TrimSpace(meta.SourceImageHash)
	if imageHash == "" {
		imageHash = ComputeContentHash(rawBytes)
	}

	processed, err := ProcessUploadedGarment(rawBytes)
	if err != nil {
		return nil, err
	}

	itemID := uuid.NewString()
	origRel, err := s.Storage.SaveItemFile(userID, itemID, "original"+processed.OriginalExt, processed.OriginalBytes)
	if err != nil {
		return nil, fmt.Errorf("save original image: %w", err)
	}
	cutoutRel, err := s.Storage.SaveItemFile(userID, itemID, "cutout.png", processed.CutoutPNG)
	if err != nil {
		return nil, fmt.Errorf("save cutout image: %w", err)
	}

	// Default metadata (refined by Gemini Vision if enabled)
	title := strings.TrimSpace(meta.FallbackTitle)
	if title == "" {
		title = "New Wardrobe Piece"
	}
	category := "other"
	garmentSlot := NormalizeGarmentSlot("", category, "", title)
	subcategory := ""
	colors := []string{"neutral"}
	pattern := "solid"
	fabricWeight := "medium"
	formality := "casual"
	seasons := []string{"spring", "summer", "fall", "winter"}
	tags := []string{}
	notes := ""

	if s.AI.Enabled() {
		aiCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		analysis, aiErr := s.AI.AnalyzeGarment(aiCtx, userID, processed.OriginalBytes, processed.OriginalMIME)
		cancel()
		if aiErr == nil && analysis != nil {
			title = analysis.Title
			category = analysis.Category
			garmentSlot = analysis.GarmentSlot
			subcategory = analysis.Subcategory
			colors = analysis.Colors
			pattern = analysis.Pattern
			fabricWeight = analysis.FabricWeight
			formality = analysis.Formality
			seasons = analysis.Seasons
			tags = analysis.Tags
			notes = analysis.Notes
		} else if aiErr != nil {
			slog.Warn("gemini garment auto-tag failed; saving with default metadata", "err", aiErr)
		}
	}

	colorsJSON, _ := json.Marshal(colors)
	seasonsJSON, _ := json.Marshal(seasons)
	tagsJSON, _ := json.Marshal(tags)

	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.wardrobe_items (
			id, user_id, title, category, garment_slot, subcategory, colors, pattern, fabric_weight, formality,
			seasons, tags, notes, original_image_path, cutout_image_path, polished_image_path,
			active_image_variant, source_type, source_ref, source_tile_id, source_album_url, source_image_hash
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15, '',
			'cutout', $16, $17, $18, $19, $20
		)
		RETURNING `+wardrobeItemCols,
		itemID, userID, title, category, garmentSlot, subcategory, colorsJSON, pattern, fabricWeight, formality,
		seasonsJSON, tagsJSON, notes, origRel, cutoutRel, sourceType, meta.SourceRef, meta.SourceTileID, meta.SourceAlbumURL, imageHash)

	it, err := scanWardrobeItem(row)
	if err != nil {
		_ = s.Storage.DeleteItemDir(userID, itemID)
		return nil, err
	}
	return &it, nil
}

// ItemPatch describes partial updates to a wardrobe item.
type ItemPatch struct {
	Title              *string   `json:"title"`
	Category           *string   `json:"category"`
	GarmentSlot        *string   `json:"garment_slot"`
	Subcategory        *string   `json:"subcategory"`
	Colors             *[]string `json:"colors"`
	Pattern            *string   `json:"pattern"`
	FabricWeight       *string   `json:"fabric_weight"`
	Formality          *string   `json:"formality"`
	Seasons            *[]string `json:"seasons"`
	Tags               *[]string `json:"tags"`
	Notes              *string   `json:"notes"`
	ActiveImageVariant *string   `json:"active_image_variant"`
	InLaundry          *bool     `json:"in_laundry"`
	Favorite           *bool     `json:"favorite"`
	Archived           *bool     `json:"archived"`
	LogWornNow         bool      `json:"log_worn_now"`
}

// UpdateItem applies partial updates to a user's wardrobe item.
func (s *Service) UpdateItem(ctx context.Context, userID, itemID string, p ItemPatch) (*WardrobeItem, error) {
	cur, err := s.GetItem(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}

	if p.Title != nil && strings.TrimSpace(*p.Title) != "" {
		cur.Title = strings.TrimSpace(*p.Title)
	}
	if p.Category != nil {
		cur.Category = normalizeCategory(*p.Category)
	}
	if p.Subcategory != nil {
		cur.Subcategory = strings.TrimSpace(*p.Subcategory)
	}
	if p.GarmentSlot != nil && ValidGarmentSlots[strings.ToLower(strings.TrimSpace(*p.GarmentSlot))] {
		cur.GarmentSlot = strings.ToLower(strings.TrimSpace(*p.GarmentSlot))
	} else if p.Category != nil || p.Subcategory != nil {
		cur.GarmentSlot = NormalizeGarmentSlot(cur.GarmentSlot, cur.Category, cur.Subcategory, cur.Title)
	}
	if p.Colors != nil {
		cur.Colors = cleanStringSlice(*p.Colors, 8)
	}
	if p.Pattern != nil {
		cur.Pattern = strings.TrimSpace(*p.Pattern)
	}
	if p.FabricWeight != nil {
		cur.FabricWeight = normalizeWeight(*p.FabricWeight)
	}
	if p.Formality != nil {
		cur.Formality = normalizeFormality(*p.Formality)
	}
	if p.Seasons != nil {
		cur.Seasons = cleanStringSlice(*p.Seasons, 4)
	}
	if p.Tags != nil {
		cur.Tags = cleanStringSlice(*p.Tags, 15)
	}
	if p.Notes != nil {
		cur.Notes = strings.TrimSpace(*p.Notes)
	}
	if p.ActiveImageVariant != nil && ValidImageVariants[*p.ActiveImageVariant] {
		cur.ActiveImageVariant = *p.ActiveImageVariant
	}
	if p.InLaundry != nil {
		cur.InLaundry = *p.InLaundry
	}
	if p.Favorite != nil {
		cur.Favorite = *p.Favorite
	}
	if p.Archived != nil {
		cur.Archived = *p.Archived
	}
	if p.LogWornNow {
		cur.WearCount++
		now := time.Now().UTC()
		cur.LastWornAt = &now
	}

	colorsJSON, _ := json.Marshal(cur.Colors)
	seasonsJSON, _ := json.Marshal(cur.Seasons)
	tagsJSON, _ := json.Marshal(cur.Tags)

	row := s.DB.QueryRow(ctx, `
		UPDATE core.wardrobe_items
		SET title = $3, category = $4, garment_slot = $5, subcategory = $6, colors = $7, pattern = $8,
		    fabric_weight = $9, formality = $10, seasons = $11, tags = $12, notes = $13,
		    active_image_variant = $14, in_laundry = $15, wear_count = $16, last_worn_at = $17,
		    favorite = $18, archived = $19, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING `+wardrobeItemCols,
		itemID, userID, cur.Title, cur.Category, cur.GarmentSlot, cur.Subcategory, colorsJSON, cur.Pattern,
		cur.FabricWeight, cur.Formality, seasonsJSON, tagsJSON, cur.Notes,
		cur.ActiveImageVariant, cur.InLaundry, cur.WearCount, cur.LastWornAt,
		cur.Favorite, cur.Archived)

	updated, err := scanWardrobeItem(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// StudioPolishItem generates a boutique flat-lay studio photograph via Gemini image generation,
// saves polished.png, and activates active_image_variant = 'polished'.
func (s *Service) StudioPolishItem(ctx context.Context, userID, itemID string) (*WardrobeItem, error) {
	item, err := s.GetItem(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}
	if item.OriginalImagePath == "" {
		return nil, errors.New("item has no original image")
	}
	origBytes, _, err := s.Storage.ReadFile(item.OriginalImagePath)
	if err != nil {
		return nil, fmt.Errorf("read original image: %w", err)
	}
	mime := "image/jpeg"
	if strings.HasSuffix(strings.ToLower(item.OriginalImagePath), ".png") {
		mime = "image/png"
	}

	polishedBytes, err := s.AI.StudioPolishGarment(ctx, origBytes, mime)
	if err != nil {
		return nil, err
	}

	polishedRel, err := s.Storage.SaveItemFile(userID, itemID, "polished.png", polishedBytes)
	if err != nil {
		return nil, fmt.Errorf("save polished image: %w", err)
	}

	row := s.DB.QueryRow(ctx, `
		UPDATE core.wardrobe_items
		SET polished_image_path = $3, active_image_variant = 'polished', updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING `+wardrobeItemCols, itemID, userID, polishedRel)
	updated, err := scanWardrobeItem(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// ReanalyzeItem re-runs Gemini Vision metadata tagging on an existing item.
func (s *Service) ReanalyzeItem(ctx context.Context, userID, itemID string) (*WardrobeItem, error) {
	item, err := s.GetItem(ctx, userID, itemID)
	if err != nil {
		return nil, err
	}
	origBytes, _, err := s.Storage.ReadFile(item.OriginalImagePath)
	if err != nil {
		return nil, err
	}
	mime := "image/jpeg"
	if strings.HasSuffix(strings.ToLower(item.OriginalImagePath), ".png") {
		mime = "image/png"
	}
	analysis, err := s.AI.AnalyzeGarment(ctx, userID, origBytes, mime)
	if err != nil {
		return nil, err
	}
	return s.UpdateItem(ctx, userID, itemID, ItemPatch{
		Title:        &analysis.Title,
		Category:     &analysis.Category,
		GarmentSlot:  &analysis.GarmentSlot,
		Subcategory:  &analysis.Subcategory,
		Colors:       &analysis.Colors,
		Pattern:      &analysis.Pattern,
		FabricWeight: &analysis.FabricWeight,
		Formality:    &analysis.Formality,
		Seasons:      &analysis.Seasons,
		Tags:         &analysis.Tags,
		Notes:        &analysis.Notes,
	})
}

// DeleteItem deletes a wardrobe item record and its stored images.
func (s *Service) DeleteItem(ctx context.Context, userID, itemID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.wardrobe_items WHERE id = $1 AND user_id = $2`, itemID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = s.Storage.DeleteItemDir(userID, itemID)
	return nil
}

// --- Stylist Preferences ---

// GetPreferences returns user preferences, auto-seeding defaults on first access.
func (s *Service) GetPreferences(ctx context.Context, userID string) (*StylistPreferences, error) {
	var p StylistPreferences
	var considRaw []byte
	err := s.DB.QueryRow(ctx, `
		SELECT user_id, home_location, home_lat, home_lon, temp_unit,
		       enable_laundry_tracking, considerations, custom_style_rules, updated_at
		FROM core.stylist_preferences
		WHERE user_id = $1
	`, userID).Scan(
		&p.UserID, &p.HomeLocation, &p.HomeLat, &p.HomeLon, &p.TempUnit,
		&p.EnableLaundryTracking, &considRaw, &p.CustomStyleRules, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		defaults := DefaultConsiderations()
		defJSON, _ := json.Marshal(defaults)
		err = s.DB.QueryRow(ctx, `
			INSERT INTO core.stylist_preferences (user_id, temp_unit, enable_laundry_tracking, considerations)
			VALUES ($1, 'F', FALSE, $2)
			ON CONFLICT (user_id) DO UPDATE SET updated_at = core.stylist_preferences.updated_at
			RETURNING user_id, home_location, home_lat, home_lon, temp_unit,
			          enable_laundry_tracking, considerations, custom_style_rules, updated_at
		`, userID, defJSON).Scan(
			&p.UserID, &p.HomeLocation, &p.HomeLat, &p.HomeLon, &p.TempUnit,
			&p.EnableLaundryTracking, &considRaw, &p.CustomStyleRules, &p.UpdatedAt,
		)
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(considRaw, &p.Considerations)
	if len(p.Considerations) == 0 {
		p.Considerations = DefaultConsiderations()
	}
	return &p, nil
}

// SavePreferences updates stylist preferences, auto-geocoding HomeLocation if it changed.
func (s *Service) SavePreferences(ctx context.Context, userID string, in StylistPreferences) (*StylistPreferences, error) {
	cur, err := s.GetPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	loc := strings.TrimSpace(in.HomeLocation)
	lat, lon := in.HomeLat, in.HomeLon
	if loc != "" && (loc != cur.HomeLocation || lat == nil || lon == nil) {
		if geo, gErr := s.Weather.Geocode(ctx, loc); gErr == nil && geo != nil {
			loc = geo.DisplayLabel()
			la, lo := geo.Latitude, geo.Longitude
			lat, lon = &la, &lo
		}
	}
	if loc == "" {
		lat, lon = nil, nil
	}

	unit := "F"
	if strings.EqualFold(strings.TrimSpace(in.TempUnit), "C") {
		unit = "C"
	}
	consid := in.Considerations
	if len(consid) == 0 {
		consid = DefaultConsiderations()
	}
	considJSON, _ := json.Marshal(consid)

	var out StylistPreferences
	var outConsid []byte
	err = s.DB.QueryRow(ctx, `
		UPDATE core.stylist_preferences
		SET home_location = $2, home_lat = $3, home_lon = $4, temp_unit = $5,
		    enable_laundry_tracking = $6, considerations = $7, custom_style_rules = $8, updated_at = now()
		WHERE user_id = $1
		RETURNING user_id, home_location, home_lat, home_lon, temp_unit,
		          enable_laundry_tracking, considerations, custom_style_rules, updated_at
	`, userID, loc, lat, lon, unit, in.EnableLaundryTracking, considJSON, strings.TrimSpace(in.CustomStyleRules)).Scan(
		&out.UserID, &out.HomeLocation, &out.HomeLat, &out.HomeLon, &out.TempUnit,
		&out.EnableLaundryTracking, &outConsid, &out.CustomStyleRules, &out.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(outConsid, &out.Considerations)
	return &out, nil
}

// FetchUserLiveWeather fetches current local weather for the user's configured home location or an explicit override.
func (s *Service) FetchUserLiveWeather(ctx context.Context, userID, locationOverride string) (*WeatherSnapshot, error) {
	prefs, err := s.GetPreferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(locationOverride) != "" {
		geo, err := s.Weather.Geocode(ctx, locationOverride)
		if err != nil {
			return nil, err
		}
		return s.Weather.FetchForecast(ctx, geo.DisplayLabel(), geo.Latitude, geo.Longitude, prefs.TempUnit, "", "", 5)
	}
	if prefs.HomeLat == nil || prefs.HomeLon == nil {
		if prefs.HomeLocation != "" {
			geo, err := s.Weather.Geocode(ctx, prefs.HomeLocation)
			if err != nil {
				return nil, err
			}
			return s.Weather.FetchForecast(ctx, geo.DisplayLabel(), geo.Latitude, geo.Longitude, prefs.TempUnit, "", "", 5)
		}
		return nil, nil
	}
	return s.Weather.FetchForecast(ctx, prefs.HomeLocation, *prefs.HomeLat, *prefs.HomeLon, prefs.TempUnit, "", "", 5)
}

// --- Saved Outfits ---

// ListOutfits returns saved outfits for userID.
func (s *Service) ListOutfits(ctx context.Context, userID string) ([]Outfit, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, name, occasion, notes, item_ids, weather_context, favorite, worn_dates, created_at, updated_at
		FROM core.outfits
		WHERE user_id = $1
		ORDER BY favorite DESC, updated_at DESC
		LIMIT 100
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	outfits := make([]Outfit, 0)
	for rows.Next() {
		o, err := scanOutfit(rows)
		if err != nil {
			return nil, err
		}
		outfits = append(outfits, o)
	}
	return outfits, rows.Err()
}

// CreateOutfit saves a curated or AI-suggested outfit.
func (s *Service) CreateOutfit(ctx context.Context, userID string, name, occasion, notes string, itemIDs []string, weather *WeatherSnapshot) (*Outfit, error) {
	if strings.TrimSpace(name) == "" {
		name = "Saved Outfit"
	}
	idsJSON, _ := json.Marshal(cleanStringSlice(itemIDs, 20))
	weatherJSON := []byte(`{}`)
	if weather != nil {
		weatherJSON, _ = json.Marshal(weather)
	}
	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.outfits (user_id, name, occasion, notes, item_ids, weather_context)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, user_id, name, occasion, notes, item_ids, weather_context, favorite, worn_dates, created_at, updated_at
	`, userID, strings.TrimSpace(name), strings.TrimSpace(occasion), strings.TrimSpace(notes), idsJSON, weatherJSON)
	o, err := scanOutfit(row)
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// UpdateOutfit updates an existing saved outfit (name, occasion, notes, item_ids, favorite, or log worn today).
func (s *Service) UpdateOutfit(ctx context.Context, userID, outfitID string, name, occasion, notes *string, itemIDs *[]string, favorite *bool, wearToday bool) (*Outfit, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, name, occasion, notes, item_ids, weather_context, favorite, worn_dates, created_at, updated_at
		FROM core.outfits WHERE id = $1 AND user_id = $2
	`, outfitID, userID)
	cur, err := scanOutfit(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	if name != nil && strings.TrimSpace(*name) != "" {
		cur.Name = strings.TrimSpace(*name)
	}
	if occasion != nil {
		cur.Occasion = strings.TrimSpace(*occasion)
	}
	if notes != nil {
		cur.Notes = strings.TrimSpace(*notes)
	}
	if itemIDs != nil {
		cur.ItemIDs = cleanStringSlice(*itemIDs, 20)
	}
	if favorite != nil {
		cur.Favorite = *favorite
	}
	if wearToday {
		today := time.Now().Format("2006-01-02")
		cur.WornDates = append(cur.WornDates, today)
		// Also increment wear_count & last_worn_at on constituent items
		for _, id := range cur.ItemIDs {
			_, _ = s.DB.Exec(ctx, `
				UPDATE core.wardrobe_items SET wear_count = wear_count + 1, last_worn_at = now(), updated_at = now()
				WHERE id = $1 AND user_id = $2
			`, id, userID)
		}
	}

	idsJSON, _ := json.Marshal(cur.ItemIDs)
	wornJSON, _ := json.Marshal(cur.WornDates)
	row = s.DB.QueryRow(ctx, `
		UPDATE core.outfits
		SET name = $3, occasion = $4, notes = $5, item_ids = $6, favorite = $7, worn_dates = $8, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, name, occasion, notes, item_ids, weather_context, favorite, worn_dates, created_at, updated_at
	`, outfitID, userID, cur.Name, cur.Occasion, cur.Notes, idsJSON, cur.Favorite, wornJSON)
	updated, err := scanOutfit(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteOutfit deletes a saved outfit.
func (s *Service) DeleteOutfit(ctx context.Context, userID, outfitID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.outfits WHERE id = $1 AND user_id = $2`, outfitID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- AI Stylist Threads & Chat ---

// ListStylistThreads lists conversation threads for userID.
func (s *Service) ListStylistThreads(ctx context.Context, userID string) ([]StylistThread, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, title, created_at, updated_at
		FROM core.stylist_threads
		WHERE user_id = $1
		ORDER BY updated_at DESC
		LIMIT 40
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StylistThread, 0)
	for rows.Next() {
		var t StylistThread
		if err := rows.Scan(&t.ID, &t.UserID, &t.Title, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetStylistThreadMessages returns messages in a thread owned by userID.
func (s *Service) GetStylistThreadMessages(ctx context.Context, userID, threadID string) (*StylistThread, []StylistMessage, error) {
	var t StylistThread
	err := s.DB.QueryRow(ctx, `
		SELECT id, user_id, title, created_at, updated_at
		FROM core.stylist_threads WHERE id = $1 AND user_id = $2
	`, threadID, userID).Scan(&t.ID, &t.UserID, &t.Title, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}

	rows, err := s.DB.Query(ctx, `
		SELECT id, thread_id, role, content, suggested_outfits, weather_snapshot, model, created_at
		FROM core.stylist_messages
		WHERE thread_id = $1
		ORDER BY created_at ASC
	`, threadID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	msgs := make([]StylistMessage, 0)
	for rows.Next() {
		var m StylistMessage
		var outfitsRaw, weatherRaw []byte
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.Role, &m.Content, &outfitsRaw, &weatherRaw, &m.Model, &m.CreatedAt); err != nil {
			return nil, nil, err
		}
		_ = json.Unmarshal(outfitsRaw, &m.SuggestedOutfits)
		if m.SuggestedOutfits == nil {
			m.SuggestedOutfits = []SuggestedOutfit{}
		}
		if len(weatherRaw) > 2 {
			var ws WeatherSnapshot
			if err := json.Unmarshal(weatherRaw, &ws); err == nil && (ws.Location != "" || ws.Summary != "") {
				m.WeatherSnapshot = &ws
			}
		}
		msgs = append(msgs, m)
	}
	return &t, msgs, rows.Err()
}

// DeleteStylistThread deletes a stylist chat thread.
func (s *Service) DeleteStylistThread(ctx context.Context, userID, threadID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.stylist_threads WHERE id = $1 AND user_id = $2`, threadID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SendStylistMessage appends a user message, fetches live weather if enabled, calls Gemini Stylist,
// and saves both turns in core.stylist_messages.
func (s *Service) SendStylistMessage(ctx context.Context, userID, threadID, prompt, model, locationOverride string) (*StylistThread, *StylistMessage, *StylistMessage, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, nil, nil, errors.New("message cannot be empty")
	}

	var thread *StylistThread
	var history []StylistMessage
	if threadID != "" {
		var err error
		thread, history, err = s.GetStylistThreadMessages(ctx, userID, threadID)
		if err != nil {
			return nil, nil, nil, err
		}
	} else {
		title := prompt
		if len(title) > 54 {
			title = title[:51] + "..."
		}
		var t StylistThread
		err := s.DB.QueryRow(ctx, `
			INSERT INTO core.stylist_threads (user_id, title) VALUES ($1, $2)
			RETURNING id, user_id, title, created_at, updated_at
		`, userID, title).Scan(&t.ID, &t.UserID, &t.Title, &t.CreatedAt, &t.UpdatedAt)
		if err != nil {
			return nil, nil, nil, err
		}
		thread = &t
	}

	prefs, err := s.GetPreferences(ctx, userID)
	if err != nil {
		return nil, nil, nil, err
	}

	// Check if live weather consideration is enabled
	weatherEnabled := false
	for _, c := range prefs.Considerations {
		if c.ID == "live_weather" && c.Enabled {
			weatherEnabled = true
			break
		}
	}

	var weather *WeatherSnapshot
	if weatherEnabled || strings.TrimSpace(locationOverride) != "" {
		wCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		ws, wErr := s.FetchUserLiveWeather(wCtx, userID, locationOverride)
		cancel()
		if wErr == nil {
			weather = ws
		}
	}

	// Exclude in_laundry items ONLY when enable_laundry_tracking is enabled!
	items, err := s.ListItems(ctx, userID, ItemFilter{
		ExcludeLaundry: prefs.EnableLaundryTracking,
		Limit:          300,
	})
	if err != nil {
		return nil, nil, nil, err
	}

	// Persist user message
	var userMsg StylistMessage
	err = s.DB.QueryRow(ctx, `
		INSERT INTO core.stylist_messages (thread_id, role, content)
		VALUES ($1, 'user', $2)
		RETURNING id, thread_id, role, content, created_at
	`, thread.ID, prompt).Scan(&userMsg.ID, &userMsg.ThreadID, &userMsg.Role, &userMsg.Content, &userMsg.CreatedAt)
	if err != nil {
		return nil, nil, nil, err
	}
	userMsg.SuggestedOutfits = []SuggestedOutfit{}

	spaceStyleCtx := s.BuildSpaceContextForStylist(ctx, userID)
	aiResp, usedModel, err := s.AI.StylistChat(ctx, userID, thread.ID, model, prefs, weather, items, history, spaceStyleCtx, prompt)
	if err != nil {
		return thread, &userMsg, nil, err
	}

	outfitsJSON, _ := json.Marshal(aiResp.Outfits)
	weatherJSON := []byte(`{}`)
	if weather != nil {
		weatherJSON, _ = json.Marshal(weather)
	}

	var asstMsg StylistMessage
	err = s.DB.QueryRow(ctx, `
		INSERT INTO core.stylist_messages (thread_id, role, content, suggested_outfits, weather_snapshot, model)
		VALUES ($1, 'assistant', $2, $3, $4, $5)
		RETURNING id, thread_id, role, content, model, created_at
	`, thread.ID, aiResp.Message, outfitsJSON, weatherJSON, usedModel).Scan(
		&asstMsg.ID, &asstMsg.ThreadID, &asstMsg.Role, &asstMsg.Content, &asstMsg.Model, &asstMsg.CreatedAt,
	)
	if err != nil {
		return thread, &userMsg, nil, err
	}
	asstMsg.SuggestedOutfits = aiResp.Outfits
	asstMsg.WeatherSnapshot = weather

	_, _ = s.DB.Exec(ctx, `UPDATE core.stylist_threads SET updated_at = now() WHERE id = $1`, thread.ID)
	thread.UpdatedAt = time.Now().UTC()

	return thread, &userMsg, &asstMsg, nil
}

// --- Smart Packing Trips ---

// ListPackingTrips returns packing trips for userID.
func (s *Service) ListPackingTrips(ctx context.Context, userID string) ([]PackingTrip, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, title, destination, dest_lat, dest_lon,
		       COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''),
		       COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		       days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history,
		       created_at, updated_at
		FROM core.packing_trips
		WHERE user_id = $1
		ORDER BY updated_at DESC
		LIMIT 50
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	trips := make([]PackingTrip, 0)
	for rows.Next() {
		tr, err := scanPackingTrip(rows)
		if err != nil {
			return nil, err
		}
		trips = append(trips, tr)
	}
	return trips, rows.Err()
}

// GetPackingTrip loads a single packing trip owned by userID.
func (s *Service) GetPackingTrip(ctx context.Context, userID, tripID string) (*PackingTrip, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, title, destination, dest_lat, dest_lon,
		       COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''),
		       COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		       days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history,
		       created_at, updated_at
		FROM core.packing_trips
		WHERE id = $1 AND user_id = $2
	`, tripID, userID)
	tr, err := scanPackingTrip(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &tr, nil
}

// CreatePackingTripRequest defines parameters for building an AI packing trip.
type CreatePackingTripRequest struct {
	Title         string `json:"title"`
	Destination   string `json:"destination"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	DaysCount     int    `json:"days_count"`
	OccasionNotes string `json:"occasion_notes"`
	Prompt        string `json:"prompt"`
	Model         string `json:"model"`
}

// CreatePackingTrip fetches destination weather, calls Gemini to build a capsule packing list + day plans, and saves the trip.
func (s *Service) CreatePackingTrip(ctx context.Context, userID string, req CreatePackingTripRequest) (*PackingTrip, error) {
	dest := strings.TrimSpace(req.Destination)
	occasion := strings.TrimSpace(req.OccasionNotes)
	prompt := strings.TrimSpace(req.Prompt)
	if dest == "" && prompt == "" {
		return nil, errors.New("please provide a destination or trip description")
	}

	days := req.DaysCount
	if req.StartDate != "" && req.EndDate != "" {
		if t1, err1 := time.Parse("2006-01-02", req.StartDate); err1 == nil {
			if t2, err2 := time.Parse("2006-01-02", req.EndDate); err2 == nil && !t2.Before(t1) {
				days = int(t2.Sub(t1).Hours()/24) + 1
			}
		}
	}
	if days <= 0 {
		days = 4
	}
	if days > 30 {
		days = 30
	}

	prefs, _ := s.GetPreferences(ctx, userID)
	tempUnit := "F"
	if prefs != nil && prefs.TempUnit == "C" {
		tempUnit = "C"
	}

	var latPtr, lonPtr *float64
	var forecast *WeatherSnapshot
	resolvedDest := dest
	if dest != "" {
		wCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		if geo, err := s.Weather.Geocode(wCtx, dest); err == nil && geo != nil {
			resolvedDest = geo.DisplayLabel()
			la, lo := geo.Latitude, geo.Longitude
			latPtr, lonPtr = &la, &lo
			fcDays := days + 2
			if fcDays < 7 {
				fcDays = 7
			}
			if fc, fErr := s.Weather.FetchForecast(wCtx, resolvedDest, la, lo, tempUnit, req.StartDate, req.EndDate, fcDays); fErr == nil {
				forecast = fc
			}
		}
		cancel()
	}

	items, err := s.ListItems(ctx, userID, ItemFilter{Limit: 300})
	if err != nil {
		return nil, err
	}

	travelEssentials := s.BuildTravelEssentialsForPacking(ctx, userID)
	aiRes, usedModel, err := s.AI.GeneratePackingPlan(
		ctx, userID, "", req.Model, resolvedDest, req.StartDate, req.EndDate, days, occasion, forecast, items, travelEssentials, nil, prompt,
	)
	if err != nil {
		return nil, err
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSpace(aiRes.Title)
	}
	if title == "" {
		if resolvedDest != "" {
			title = fmt.Sprintf("%s (%d days)", resolvedDest, days)
		} else {
			title = "Smart Packing List"
		}
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	userTurn := prompt
	if userTurn == "" {
		userTurn = fmt.Sprintf("Packing for %s (%d days): %s", resolvedDest, days, occasion)
	}
	chatHistory := []PackingChatMessage{
		{Role: "user", Content: userTurn, CreatedAt: nowStr},
		{Role: "assistant", Content: aiRes.Message, Model: usedModel, CreatedAt: nowStr},
	}

	weatherJSON := []byte(`{}`)
	if forecast != nil {
		weatherJSON, _ = json.Marshal(forecast)
	}
	itemsJSON, _ := json.Marshal(aiRes.PackingItems)
	daysJSON, _ := json.Marshal(aiRes.DayPlans)
	chatJSON, _ := json.Marshal(chatHistory)

	var startDateArg, endDateArg any
	if req.StartDate != "" {
		startDateArg = req.StartDate
	}
	if req.EndDate != "" {
		endDateArg = req.EndDate
	}

	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.packing_trips (
			user_id, title, destination, dest_lat, dest_lon, start_date, end_date,
			days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING id, user_id, title, destination, dest_lat, dest_lon,
		          COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''),
		          COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		          days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history,
		          created_at, updated_at
	`, userID, title, resolvedDest, latPtr, lonPtr, startDateArg, endDateArg,
		days, occasion, weatherJSON, itemsJSON, daysJSON, chatJSON)

	tr, err := scanPackingTrip(row)
	if err != nil {
		return nil, err
	}
	return &tr, nil
}

// UpdatePackingTrip saves edits to checklist items, packed checkoffs, title, or day plans.
func (s *Service) UpdatePackingTrip(ctx context.Context, userID, tripID string, title *string, packingItems *[]PackingItem, dayPlans *[]DayPlan) (*PackingTrip, error) {
	cur, err := s.GetPackingTrip(ctx, userID, tripID)
	if err != nil {
		return nil, err
	}
	if title != nil && strings.TrimSpace(*title) != "" {
		cur.Title = strings.TrimSpace(*title)
	}
	if packingItems != nil {
		for i := range *packingItems {
			if (*packingItems)[i].ID == "" {
				(*packingItems)[i].ID = uuid.NewString()
			}
			if (*packingItems)[i].Quantity <= 0 {
				(*packingItems)[i].Quantity = 1
			}
		}
		cur.PackingItems = *packingItems
	}
	if dayPlans != nil {
		cur.DayPlans = *dayPlans
	}

	itemsJSON, _ := json.Marshal(cur.PackingItems)
	daysJSON, _ := json.Marshal(cur.DayPlans)

	row := s.DB.QueryRow(ctx, `
		UPDATE core.packing_trips
		SET title = $3, packing_items = $4, day_plans = $5, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, title, destination, dest_lat, dest_lon,
		          COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''),
		          COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		          days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history,
		          created_at, updated_at
	`, tripID, userID, cur.Title, itemsJSON, daysJSON)
	tr, err := scanPackingTrip(row)
	if err != nil {
		return nil, err
	}
	return &tr, nil
}

// RefinePackingTrip applies a natural-language follow-up chat instruction to an existing trip via Gemini.
func (s *Service) RefinePackingTrip(ctx context.Context, userID, tripID, message, model string) (*PackingTrip, error) {
	cur, err := s.GetPackingTrip(ctx, userID, tripID)
	if err != nil {
		return nil, err
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return nil, errors.New("message cannot be empty")
	}

	items, err := s.ListItems(ctx, userID, ItemFilter{Limit: 300})
	if err != nil {
		return nil, err
	}

	travelEssentials := s.BuildTravelEssentialsForPacking(ctx, userID)
	aiRes, usedModel, err := s.AI.GeneratePackingPlan(
		ctx, userID, "packing:"+cur.ID, model, cur.Destination, cur.StartDate, cur.EndDate, cur.DaysCount, cur.OccasionNotes,
		cur.WeatherForecast, items, travelEssentials, cur, message,
	)
	if err != nil {
		return nil, err
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	cur.ChatHistory = append(cur.ChatHistory,
		PackingChatMessage{Role: "user", Content: message, CreatedAt: nowStr},
		PackingChatMessage{Role: "assistant", Content: aiRes.Message, Model: usedModel, CreatedAt: nowStr},
	)
	if strings.TrimSpace(aiRes.Title) != "" {
		cur.Title = strings.TrimSpace(aiRes.Title)
	}
	cur.PackingItems = aiRes.PackingItems
	cur.DayPlans = aiRes.DayPlans

	itemsJSON, _ := json.Marshal(cur.PackingItems)
	daysJSON, _ := json.Marshal(cur.DayPlans)
	chatJSON, _ := json.Marshal(cur.ChatHistory)

	row := s.DB.QueryRow(ctx, `
		UPDATE core.packing_trips
		SET title = $3, packing_items = $4, day_plans = $5, chat_history = $6, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, title, destination, dest_lat, dest_lon,
		          COALESCE(to_char(start_date, 'YYYY-MM-DD'), ''),
		          COALESCE(to_char(end_date, 'YYYY-MM-DD'), ''),
		          days_count, occasion_notes, weather_forecast, packing_items, day_plans, chat_history,
		          created_at, updated_at
	`, tripID, userID, cur.Title, itemsJSON, daysJSON, chatJSON)
	tr, err := scanPackingTrip(row)
	if err != nil {
		return nil, err
	}
	return &tr, nil
}

// DeletePackingTrip deletes a trip.
func (s *Service) DeletePackingTrip(ctx context.Context, userID, tripID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.packing_trips WHERE id = $1 AND user_id = $2`, tripID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// --- SQL Scanners ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanWardrobeItem(r rowScanner) (WardrobeItem, error) {
	var it WardrobeItem
	var colorsRaw, seasonsRaw, tagsRaw []byte
	err := r.Scan(
		&it.ID, &it.UserID, &it.Title, &it.Category, &it.GarmentSlot, &it.Subcategory,
		&colorsRaw, &it.Pattern, &it.FabricWeight, &it.Formality,
		&seasonsRaw, &tagsRaw, &it.Notes,
		&it.OriginalImagePath, &it.CutoutImagePath, &it.PolishedImagePath,
		&it.ActiveImageVariant, &it.SourceType, &it.SourceRef,
		&it.SourceTileID, &it.SourceAlbumURL, &it.SourceImageHash,
		&it.InLaundry, &it.WearCount, &it.LastWornAt,
		&it.Favorite, &it.Archived, &it.CreatedAt, &it.UpdatedAt,
	)
	if err != nil {
		return it, err
	}
	_ = json.Unmarshal(colorsRaw, &it.Colors)
	_ = json.Unmarshal(seasonsRaw, &it.Seasons)
	_ = json.Unmarshal(tagsRaw, &it.Tags)
	if it.Colors == nil {
		it.Colors = []string{}
	}
	if it.Seasons == nil {
		it.Seasons = []string{}
	}
	if it.Tags == nil {
		it.Tags = []string{}
	}
	if !ValidGarmentSlots[it.GarmentSlot] {
		it.GarmentSlot = NormalizeGarmentSlot(it.GarmentSlot, it.Category, it.Subcategory, it.Title)
	}
	it.PopulateImageURLs()
	return it, nil
}

func scanOutfit(r rowScanner) (Outfit, error) {
	var o Outfit
	var idsRaw, weatherRaw, wornRaw []byte
	err := r.Scan(
		&o.ID, &o.UserID, &o.Name, &o.Occasion, &o.Notes,
		&idsRaw, &weatherRaw, &o.Favorite, &wornRaw, &o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		return o, err
	}
	_ = json.Unmarshal(idsRaw, &o.ItemIDs)
	_ = json.Unmarshal(wornRaw, &o.WornDates)
	if o.ItemIDs == nil {
		o.ItemIDs = []string{}
	}
	if o.WornDates == nil {
		o.WornDates = []string{}
	}
	if len(weatherRaw) > 2 {
		var ws WeatherSnapshot
		if err := json.Unmarshal(weatherRaw, &ws); err == nil && (ws.Location != "" || ws.Summary != "") {
			o.WeatherContext = &ws
		}
	}
	return o, nil
}

func scanPackingTrip(r rowScanner) (PackingTrip, error) {
	var tr PackingTrip
	var weatherRaw, itemsRaw, daysRaw, chatRaw []byte
	err := r.Scan(
		&tr.ID, &tr.UserID, &tr.Title, &tr.Destination, &tr.DestLat, &tr.DestLon,
		&tr.StartDate, &tr.EndDate, &tr.DaysCount, &tr.OccasionNotes,
		&weatherRaw, &itemsRaw, &daysRaw, &chatRaw, &tr.CreatedAt, &tr.UpdatedAt,
	)
	if err != nil {
		return tr, err
	}
	if len(weatherRaw) > 2 {
		var ws WeatherSnapshot
		if err := json.Unmarshal(weatherRaw, &ws); err == nil && (ws.Location != "" || ws.Summary != "") {
			tr.WeatherForecast = &ws
		}
	}
	_ = json.Unmarshal(itemsRaw, &tr.PackingItems)
	_ = json.Unmarshal(daysRaw, &tr.DayPlans)
	_ = json.Unmarshal(chatRaw, &tr.ChatHistory)
	if tr.PackingItems == nil {
		tr.PackingItems = []PackingItem{}
	}
	if tr.DayPlans == nil {
		tr.DayPlans = []DayPlan{}
	}
	if tr.ChatHistory == nil {
		tr.ChatHistory = []PackingChatMessage{}
	}
	return tr, nil
}

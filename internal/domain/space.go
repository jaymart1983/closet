package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// EnsureStarterTiles seeds 3 helpful Personal Space starter tiles on first load if a user has 0 tiles,
// and ensures the default "Sync Closet from Personal Space" routine is linked to the Closet Clothes tile.
func (s *Service) EnsureStarterTiles(ctx context.Context, userID string) error {
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT COUNT(*) FROM core.space_tiles WHERE user_id = $1`, userID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)

	closetTileID := uuid.NewString()
	closetBlocks := []SpaceBlock{
		{
			ID:        uuid.NewString(),
			Type:      "album_link",
			Title:     "My Closet Google Photos Album",
			Content:   "Paste your shared Google Photos closet album link here (photos.app.goo.gl/...). Your Sync Closet routine watches this album to add & polish new clothes and archive removed ones.",
			URL:       "",
			CreatedAt: nowStr,
		},
		{
			ID:        uuid.NewString(),
			Type:      "text",
			Title:     "Closet Notes",
			Content:   "Drop quick wardrobe photos directly onto this tile or link your Google Photos album above, then run your AI Routine!",
			CreatedAt: nowStr,
		},
	}

	styleTileID := uuid.NewString()
	styleBlocks := []SpaceBlock{
		{
			ID:        uuid.NewString(),
			Type:      "text",
			Title:     "My Personal Style",
			Content:   "Effortless, timeless, comfortable layers with warm neutral tones, flattering tailoring, and versatile pieces I can dress up or down.",
			CreatedAt: nowStr,
		},
		{
			ID:        uuid.NewString(),
			Type:      "album_link",
			Title:     "Outfit Inspiration Album",
			Content:   "Paste a shared Google Photos album of outfits you love so AI Explore & Shopper can study your taste.",
			URL:       "",
			CreatedAt: nowStr,
		},
	}

	travelTileID := uuid.NewString()
	travelBlocks := []SpaceBlock{
		{
			ID:    uuid.NewString(),
			Type:  "checklist",
			Title: "Always Pack Essentials",
			Items: []SpaceChecklistItem{
				{ID: uuid.NewString(), Text: "Phone charger & portable power bank", Checked: false},
				{ID: uuid.NewString(), Text: "Toiletries & daily skincare pouch", Checked: false},
				{ID: uuid.NewString(), Text: "Underwear & socks (days + 2 extra)", Checked: false},
				{ID: uuid.NewString(), Text: "Comfortable pajamas / sleepwear", Checked: false},
				{ID: uuid.NewString(), Text: "Sunglasses & travel jewelry case", Checked: false},
				{ID: uuid.NewString(), Text: "Medications, lip balm & mini steamer", Checked: false},
			},
			CreatedAt: nowStr,
		},
	}

	type seedRow struct {
		id, title, slug, icon, accent, desc string
		blocks                              []SpaceBlock
		sortOrder                           int
	}
	seeds := []seedRow{
		{
			id: closetTileID, title: "Closet Clothes", slug: "closet-clothes", icon: "👗", accent: "teal",
			desc: "Your source-of-truth album & photos synced automatically into My Closet.", blocks: closetBlocks, sortOrder: 1,
		},
		{
			id: styleTileID, title: "My Style", slug: "my-style", icon: "✨", accent: "rose",
			desc: "Your aesthetic notes & outfit inspiration boards used by AI Stylist and Explore.", blocks: styleBlocks, sortOrder: 2,
		},
		{
			id: travelTileID, title: "Travel Essentials", slug: "travel-essentials", icon: "🧳", accent: "amber",
			desc: "Reusable essentials checklists automatically included in every Smart Packing List.", blocks: travelBlocks, sortOrder: 3,
		},
	}

	for _, sd := range seeds {
		bj, _ := json.Marshal(sd.blocks)
		if _, err := s.DB.Exec(ctx, `
			INSERT INTO core.space_tiles (id, user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, TRUE, $9)
		`, sd.id, userID, sd.title, sd.slug, sd.icon, sd.accent, sd.desc, bj, sd.sortOrder); err != nil {
			return err
		}
	}

	// Pre-seed the default "Sync Closet from Personal Space" routine linked to Closet Clothes
	_ = s.EnsureStarterRoutine(ctx, userID, closetTileID)
	return nil
}

// ListSpaceTiles returns all Personal Space tiles for userID (auto-seeding starter tiles on first load).
func (s *Service) ListSpaceTiles(ctx context.Context, userID string) ([]SpaceTile, error) {
	if err := s.EnsureStarterTiles(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order, created_at, updated_at
		FROM core.space_tiles
		WHERE user_id = $1
		ORDER BY pinned DESC, sort_order ASC, updated_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tiles := make([]SpaceTile, 0)
	for rows.Next() {
		t, err := scanSpaceTile(rows)
		if err != nil {
			return nil, err
		}
		tiles = append(tiles, t)
	}
	return tiles, rows.Err()
}

// GetSpaceTile fetches a single Personal Space tile owned by userID.
func (s *Service) GetSpaceTile(ctx context.Context, userID, tileID string) (*SpaceTile, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order, created_at, updated_at
		FROM core.space_tiles
		WHERE id = $1 AND user_id = $2
	`, tileID, userID)
	t, err := scanSpaceTile(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

// SpaceTileInput describes create/update fields for a Personal Space tile.
type SpaceTileInput struct {
	Title       *string       `json:"title"`
	Icon        *string       `json:"icon"`
	ColorAccent *string       `json:"color_accent"`
	Description *string       `json:"description"`
	Blocks      *[]SpaceBlock `json:"blocks"`
	Pinned      *bool         `json:"pinned"`
	SortOrder   *int          `json:"sort_order"`
}

func normalizeBlocks(in []SpaceBlock) []SpaceBlock {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	out := make([]SpaceBlock, 0, len(in))
	for _, b := range in {
		if strings.TrimSpace(b.ID) == "" {
			b.ID = uuid.NewString()
		}
		switch b.Type {
		case "text", "checklist", "link", "album_link", "photo":
		default:
			b.Type = "text"
		}
		b.Title = strings.TrimSpace(b.Title)
		b.Content = strings.TrimSpace(b.Content)
		b.URL = strings.TrimSpace(b.URL)
		if b.CreatedAt == "" {
			b.CreatedAt = nowStr
		}
		if b.Type == "checklist" {
			if b.Items == nil {
				b.Items = []SpaceChecklistItem{}
			}
			for j := range b.Items {
				if strings.TrimSpace(b.Items[j].ID) == "" {
					b.Items[j].ID = uuid.NewString()
				}
				b.Items[j].Text = strings.TrimSpace(b.Items[j].Text)
			}
		}
		out = append(out, b)
	}
	return out
}

// CreateSpaceTile creates a new Personal Space tile.
func (s *Service) CreateSpaceTile(ctx context.Context, userID string, in SpaceTileInput) (*SpaceTile, error) {
	title := "Untitled Tile"
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		title = strings.TrimSpace(*in.Title)
	}
	icon := "✨"
	if in.Icon != nil && strings.TrimSpace(*in.Icon) != "" {
		icon = strings.TrimSpace(*in.Icon)
	}
	accent := "teal"
	if in.ColorAccent != nil && strings.TrimSpace(*in.ColorAccent) != "" {
		accent = strings.TrimSpace(*in.ColorAccent)
	}
	desc := ""
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	pinned := false
	if in.Pinned != nil {
		pinned = *in.Pinned
	}
	sortOrder := 50
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	blocks := []SpaceBlock{}
	if in.Blocks != nil {
		blocks = normalizeBlocks(*in.Blocks)
	}
	blocksJSON, _ := json.Marshal(blocks)

	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.space_tiles (user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order, created_at, updated_at
	`, userID, title, slugify(title), icon, accent, desc, blocksJSON, pinned, sortOrder)
	t, err := scanSpaceTile(row)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateSpaceTile updates an existing Personal Space tile.
func (s *Service) UpdateSpaceTile(ctx context.Context, userID, tileID string, in SpaceTileInput) (*SpaceTile, error) {
	cur, err := s.GetSpaceTile(ctx, userID, tileID)
	if err != nil {
		return nil, err
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		cur.Title = strings.TrimSpace(*in.Title)
		if cur.Slug == "" {
			cur.Slug = slugify(cur.Title)
		}
	}
	if in.Icon != nil && strings.TrimSpace(*in.Icon) != "" {
		cur.Icon = strings.TrimSpace(*in.Icon)
	}
	if in.ColorAccent != nil && strings.TrimSpace(*in.ColorAccent) != "" {
		cur.ColorAccent = strings.TrimSpace(*in.ColorAccent)
	}
	if in.Description != nil {
		cur.Description = strings.TrimSpace(*in.Description)
	}
	if in.Pinned != nil {
		cur.Pinned = *in.Pinned
	}
	if in.SortOrder != nil {
		cur.SortOrder = *in.SortOrder
	}
	if in.Blocks != nil {
		// Preserve existing server-managed image_path on photo blocks if client omitted image_path
		existingPaths := make(map[string]string)
		for _, b := range cur.Blocks {
			if b.ID != "" && b.ImagePath != "" {
				existingPaths[b.ID] = b.ImagePath
			}
		}
		nextBlocks := normalizeBlocks(*in.Blocks)
		for i := range nextBlocks {
			if nextBlocks[i].Type == "photo" && nextBlocks[i].ImagePath == "" {
				if prev, ok := existingPaths[nextBlocks[i].ID]; ok {
					nextBlocks[i].ImagePath = prev
				}
			}
		}
		cur.Blocks = nextBlocks
	}
	blocksJSON, _ := json.Marshal(cur.Blocks)

	row := s.DB.QueryRow(ctx, `
		UPDATE core.space_tiles
		SET title = $3, slug = $4, icon = $5, color_accent = $6, description = $7,
		    blocks = $8, pinned = $9, sort_order = $10, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, title, slug, icon, color_accent, description, blocks, pinned, sort_order, created_at, updated_at
	`, tileID, userID, cur.Title, cur.Slug, cur.Icon, cur.ColorAccent, cur.Description, blocksJSON, cur.Pinned, cur.SortOrder)
	updated, err := scanSpaceTile(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteSpaceTile removes a Personal Space tile and its stored space photos.
func (s *Service) DeleteSpaceTile(ctx context.Context, userID, tileID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.space_tiles WHERE id = $1 AND user_id = $2`, tileID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = s.Storage.DeleteScopedDir(userID, "space", tileID)
	return nil
}

// UploadSpaceTilePhoto saves an uploaded/pasted image under /data/closet/<user_id>/space/<tile_id>/
// and appends a photo block to the tile.
func (s *Service) UploadSpaceTilePhoto(ctx context.Context, userID, tileID, caption, origFilename string, rawBytes []byte) (*SpaceTile, *SpaceBlock, error) {
	tile, err := s.GetSpaceTile(ctx, userID, tileID)
	if err != nil {
		return nil, nil, err
	}
	if len(rawBytes) == 0 {
		return nil, nil, errors.New("empty image upload")
	}
	mime := http.DetectContentType(rawBytes)
	ext := ".jpg"
	switch mime {
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	case "image/jpeg":
		ext = ".jpg"
	default:
		return nil, nil, errors.New("unsupported image format; upload JPEG, PNG, or WebP")
	}

	blockID := uuid.NewString()
	fname := blockID + ext
	relPath, err := s.Storage.SaveScopedFile(userID, "space", tileID, fname, rawBytes)
	if err != nil {
		return nil, nil, err
	}

	title := strings.TrimSpace(caption)
	if title == "" {
		base := strings.TrimSuffix(filepath.Base(origFilename), filepath.Ext(origFilename))
		if base != "" && base != "." {
			title = base
		} else {
			title = "Photo"
		}
	}

	blk := SpaceBlock{
		ID:        blockID,
		Type:      "photo",
		Title:     title,
		ImagePath: relPath,
		ImageURL:  "/api/space/photos/" + tileID + "/" + fname,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	nextBlocks := append(tile.Blocks, blk)
	updated, err := s.UpdateSpaceTile(ctx, userID, tileID, SpaceTileInput{Blocks: &nextBlocks})
	if err != nil {
		_ = s.Storage.DeleteFile(relPath)
		return nil, nil, err
	}
	return updated, &blk, nil
}

// ReadSpaceTilePhoto reads an authenticated space photo file owned by userID.
func (s *Service) ReadSpaceTilePhoto(ctx context.Context, userID, tileID, filename string) ([]byte, string, error) {
	if _, err := s.GetSpaceTile(ctx, userID, tileID); err != nil {
		return nil, "", err
	}
	fSeg, err := sanitizeSegment(filename)
	if err != nil {
		return nil, "", ErrNotFound
	}
	rel := filepath.ToSlash(filepath.Join(userID, "space", tileID, fSeg))
	return s.Storage.ReadFile(rel)
}

// BuildSpaceContextForStylist returns concise text notes from the user's "My Style" tile (or style-related tiles).
func (s *Service) BuildSpaceContextForStylist(ctx context.Context, userID string) string {
	tiles, err := s.ListSpaceTiles(ctx, userID)
	if err != nil {
		return ""
	}
	var sb strings.Builder
	for _, t := range tiles {
		lowTitle := strings.ToLower(t.Title)
		if t.Slug == "my-style" || strings.Contains(lowTitle, "style") || strings.Contains(lowTitle, "fashion") {
			for _, b := range t.Blocks {
				if b.Type == "text" && strings.TrimSpace(b.Content) != "" {
					sb.WriteString(fmt.Sprintf("[%s — %s]: %s\n", t.Title, b.Title, b.Content))
				} else if b.Type == "checklist" && len(b.Items) > 0 {
					var parts []string
					for _, it := range b.Items {
						if strings.TrimSpace(it.Text) != "" {
							parts = append(parts, it.Text)
						}
					}
					if len(parts) > 0 {
						sb.WriteString(fmt.Sprintf("[%s — %s]: %s\n", t.Title, b.Title, strings.Join(parts, "; ")))
					}
				}
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

// BuildTravelEssentialsForPacking collects checklist items from Travel Essentials / packing tiles.
func (s *Service) BuildTravelEssentialsForPacking(ctx context.Context, userID string) []string {
	tiles, err := s.ListSpaceTiles(ctx, userID)
	if err != nil {
		return nil
	}
	var items []string
	for _, t := range tiles {
		low := strings.ToLower(t.Title + " " + t.Slug)
		if strings.Contains(low, "travel") || strings.Contains(low, "packing") || strings.Contains(low, "trip") {
			for _, b := range t.Blocks {
				if b.Type == "checklist" {
					for _, ci := range b.Items {
						if txt := strings.TrimSpace(ci.Text); txt != "" {
							items = append(items, txt)
						}
					}
				}
			}
		}
	}
	return cleanStringSlice(items, 40)
}

// SummarizeTilesAsText formats a set of Personal Space tiles into readable LLM context.
func SummarizeTilesAsText(tiles []SpaceTile) string {
	if len(tiles) == 0 {
		return "No Personal Space tiles linked."
	}
	var sb strings.Builder
	for _, t := range tiles {
		sb.WriteString(fmt.Sprintf("## Tile: %s %s\n", t.Icon, t.Title))
		if t.Description != "" {
			sb.WriteString("Description: " + t.Description + "\n")
		}
		for _, b := range t.Blocks {
			switch b.Type {
			case "text":
				if b.Content != "" {
					sb.WriteString(fmt.Sprintf("- Note (%s): %s\n", b.Title, b.Content))
				}
			case "checklist":
				var checked, unchecked []string
				for _, ci := range b.Items {
					if ci.Text == "" {
						continue
					}
					if ci.Checked {
						checked = append(checked, ci.Text)
					} else {
						unchecked = append(unchecked, ci.Text)
					}
				}
				all := append(unchecked, checked...)
				if len(all) > 0 {
					sb.WriteString(fmt.Sprintf("- Checklist (%s): %s\n", b.Title, strings.Join(all, ", ")))
				}
			case "link":
				if b.URL != "" {
					sb.WriteString(fmt.Sprintf("- Link (%s): %s %s\n", b.Title, b.URL, b.Content))
				}
			case "album_link":
				if b.URL != "" {
					sb.WriteString(fmt.Sprintf("- Google Photos Album (%s): %s\n", b.Title, b.URL))
				}
			case "photo":
				sb.WriteString(fmt.Sprintf("- Attached Photo: %s\n", b.Title))
			}
		}
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func scanSpaceTile(r rowScanner) (SpaceTile, error) {
	var t SpaceTile
	var blocksRaw []byte
	err := r.Scan(
		&t.ID, &t.UserID, &t.Title, &t.Slug, &t.Icon, &t.ColorAccent,
		&t.Description, &blocksRaw, &t.Pinned, &t.SortOrder, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return t, err
	}
	_ = json.Unmarshal(blocksRaw, &t.Blocks)
	if t.Blocks == nil {
		t.Blocks = []SpaceBlock{}
	}
	t.PopulateBlockURLs()
	return t, nil
}

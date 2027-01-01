package domain

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// BuildAffiliateURL wraps a clean product URL with an optional future affiliate template (e.g. "https://.../?url={url}"),
// returning the clean product URL untouched when no affiliate wrapper is configured.
func BuildAffiliateURL(productURL, template string) string {
	clean := strings.TrimSpace(productURL)
	if clean == "" {
		return ""
	}
	tpl := strings.TrimSpace(template)
	if tpl == "" {
		return clean
	}
	if strings.Contains(tpl, "{url}") {
		return strings.ReplaceAll(tpl, "{url}", url.QueryEscape(clean))
	}
	return clean
}

func sanitizeShoppingURL(raw, brand, title string, groundingURLs []string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && strings.EqualFold(u.Scheme, "https") && u.Hostname() != "" && !strings.Contains(strings.ToLower(u.Hostname()), "example.com") {
		return u.String()
	}
	// Try matching a real grounded web URL by brand keyword if present
	lowBrand := strings.ToLower(strings.TrimSpace(brand))
	if lowBrand != "" {
		for _, gu := range groundingURLs {
			if strings.Contains(strings.ToLower(gu), strings.ReplaceAll(lowBrand, " ", "")) {
				return gu
			}
		}
	}
	// Clean Google Shopping search fallback so every card has a working real shopping link
	q := strings.TrimSpace(brand + " " + title)
	if q == "" {
		q = "women fashion"
	}
	return "https://www.google.com/search?tbm=shop&q=" + url.QueryEscape(q)
}

// ExploreDiscoverRequest defines parameters for AI Style Explore & Shopper discovery.
type ExploreDiscoverRequest struct {
	LinkedTileIDs []string `json:"linked_tile_ids"`
	Mode          string   `json:"mode"` // match_style | expand_style
	Prompt        string   `json:"prompt"`
	GarmentSlot   string   `json:"garment_slot"`
	Budget        string   `json:"budget"`
	Model         string   `json:"model"`
}

// DiscoverExplore evaluates linked Personal Space tiles (text, checklists, photos & inspo album samples)
// plus the user's Closet summary, calls Gemini with Google Search grounding, caches/generates garment cards
// so every item is Virtual Try-On ready, and saves recommendations.
func (s *Service) DiscoverExplore(ctx context.Context, userID string, req ExploreDiscoverRequest) (*ExploreStyleProfile, []ExploreRecommendation, string, error) {
	mode := "match_style"
	if req.Mode == "expand_style" {
		mode = "expand_style"
	}

	// Ensure tiles exist and collect linked tiles (default to My Style + Closet Clothes if none selected)
	allTiles, err := s.ListSpaceTiles(ctx, userID)
	if err != nil {
		return nil, nil, "", err
	}
	linkedIDs := cleanStringSlice(req.LinkedTileIDs, 20)
	linkedSet := make(map[string]bool)
	for _, id := range linkedIDs {
		linkedSet[id] = true
	}
	var linkedTiles []SpaceTile
	if len(linkedSet) > 0 {
		for _, t := range allTiles {
			if linkedSet[t.ID] {
				linkedTiles = append(linkedTiles, t)
			}
		}
	} else {
		for _, t := range allTiles {
			if t.Slug == "my-style" || t.Slug == "closet-clothes" {
				linkedTiles = append(linkedTiles, t)
				linkedIDs = append(linkedIDs, t.ID)
			}
		}
	}

	tilesText := SummarizeTilesAsText(linkedTiles)

	// Gather up to 4 representative inspo images from linked tiles (photo blocks + album_link samples)
	inspoImages := make([]InlineImageInput, 0, 4)
	for _, t := range linkedTiles {
		for _, b := range t.Blocks {
			if len(inspoImages) >= 4 {
				break
			}
			if b.Type == "photo" && b.ImagePath != "" {
				if data, _, rErr := s.Storage.ReadFile(b.ImagePath); rErr == nil && len(data) > 0 {
					inspoImages = append(inspoImages, InlineImageInput{
						Label:    b.Title,
						MIMEType: http.DetectContentType(data),
						Bytes:    data,
					})
				}
			} else if b.Type == "album_link" && strings.TrimSpace(b.URL) != "" {
				aCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				photos, pErr := PreviewSharedAlbum(aCtx, b.URL)
				cancel()
				if pErr == nil {
					for i, ph := range photos {
						if i >= 2 || len(inspoImages) >= 4 {
							break
						}
						dCtx, dCancel := context.WithTimeout(ctx, 8*time.Second)
						raw, dErr := DownloadGooglePhoto(dCtx, ph.BaseURL, 640)
						dCancel()
						if dErr == nil && len(raw) > 0 {
							inspoImages = append(inspoImages, InlineImageInput{
								Label:    t.Title + " inspo",
								MIMEType: http.DetectContentType(raw),
								Bytes:    raw,
							})
						}
					}
				}
			}
		}
	}

	// Build concise Closet summary
	closetItems, _ := s.ListItems(ctx, userID, ItemFilter{Limit: 120})
	closetCompact := buildCompactCatalog(closetItems, false)
	closetJSON, _ := json.Marshal(closetCompact)

	aiResp, usedModel, err := s.AI.ExploreShopWithGrounding(
		ctx, userID, req.Model, mode, req.Prompt, req.GarmentSlot, req.Budget,
		tilesText, string(closetJSON), inspoImages,
	)
	if err != nil {
		return nil, nil, usedModel, err
	}

	linkedJSON, _ := json.Marshal(linkedIDs)
	recs := make([]ExploreRecommendation, len(aiResp.Recommendations))

	// Populate & cache/generate garment card images with bounded concurrency so every card is Try-On ready!
	var wg sync.WaitGroup
	sem := make(chan struct{}, 3)

	for i, item := range aiResp.Recommendations {
		recID := uuid.NewString()
		affURL := BuildAffiliateURL(item.ProductURL, s.Opts.AffiliateWrapURL)
		recs[i] = ExploreRecommendation{
			ID:                recID,
			UserID:            userID,
			LinkedTileIDs:     linkedIDs,
			Mode:              mode,
			Prompt:            strings.TrimSpace(req.Prompt),
			Title:             item.Title,
			Brand:             item.Brand,
			Retailer:          item.Retailer,
			Category:          item.Category,
			GarmentSlot:       item.GarmentSlot,
			Color:             item.Color,
			PriceEstimate:     item.PriceEstimate,
			ProductURL:        item.ProductURL,
			ImageURL:          item.ImageURL,
			WhyItFits:         item.WhyItFits,
			StyleTags:         item.StyleTags,
			SavedWishlist:     false,
			AffiliateReadyURL: affURL,
		}

		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			r := &recs[idx]
			var imgBytes []byte
			var ext string

			// 1. Try downloading real product image if Gemini found one
			if strings.HasPrefix(r.ImageURL, "https://") {
				dlCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
				raw, mime, dlErr := DownloadPublicImage(dlCtx, r.ImageURL)
				cancel()
				if dlErr == nil && len(raw) > 0 {
					imgBytes = raw
					ext = extForMIME(mime)
				}
			}

			// 2. Fallback: generate a clean studio garment flat-lay preview card so Try-On ALWAYS works!
			if len(imgBytes) == 0 && s.AI.ImageEnabled() {
				gCtx, cancel := context.WithTimeout(ctx, 35*time.Second)
				gen, gErr := s.AI.GenerateGarmentPreviewCard(gCtx, r.Title, r.Brand, r.Color, r.GarmentSlot)
				cancel()
				if gErr == nil && len(gen) > 0 {
					imgBytes = gen
					ext = ".png"
				}
			}

			if len(imgBytes) > 0 {
				if ext == "" {
					ext = ".png"
				}
				if rel, sErr := s.Storage.SaveScopedFile(userID, "explore", "", r.ID+ext, imgBytes); sErr == nil {
					r.CachedImagePath = rel
				}
			}
		}(i)
	}
	wg.Wait()

	saved := make([]ExploreRecommendation, 0, len(recs))
	for _, r := range recs {
		tagsJSON, _ := json.Marshal(r.StyleTags)
		row := s.DB.QueryRow(ctx, `
			INSERT INTO core.explore_recommendations (
				id, user_id, linked_tile_ids, mode, prompt, title, brand, retailer,
				category, garment_slot, color, price_estimate, product_url, image_url,
				cached_image_path, why_it_fits, style_tags, saved_wishlist, affiliate_ready_url
			) VALUES (
				$1, $2, $3, $4, $5, $6, $7, $8,
				$9, $10, $11, $12, $13, $14,
				$15, $16, $17, FALSE, $18
			)
			RETURNING id, user_id, linked_tile_ids, mode, prompt, title, brand, retailer,
			          category, garment_slot, color, price_estimate, product_url, image_url,
			          cached_image_path, why_it_fits, style_tags, saved_wishlist, affiliate_ready_url, created_at
		`, r.ID, userID, linkedJSON, r.Mode, r.Prompt, r.Title, r.Brand, r.Retailer,
			r.Category, r.GarmentSlot, r.Color, r.PriceEstimate, r.ProductURL, r.ImageURL,
			r.CachedImagePath, r.WhyItFits, tagsJSON, r.AffiliateReadyURL)
		rec, sErr := scanExploreRec(row)
		if sErr == nil {
			saved = append(saved, rec)
		}
	}

	return &aiResp.StyleProfile, saved, usedModel, nil
}

// ListExploreRecommendations lists saved Explore recommendations (optionally wishlist-only).
func (s *Service) ListExploreRecommendations(ctx context.Context, userID string, wishlistOnly bool, limit int) ([]ExploreRecommendation, error) {
	if limit <= 0 || limit > 120 {
		limit = 60
	}
	query := `
		SELECT id, user_id, linked_tile_ids, mode, prompt, title, brand, retailer,
		       category, garment_slot, color, price_estimate, product_url, image_url,
		       cached_image_path, why_it_fits, style_tags, saved_wishlist, affiliate_ready_url, created_at
		FROM core.explore_recommendations
		WHERE user_id = $1
	`
	if wishlistOnly {
		query += ` AND saved_wishlist = TRUE`
	}
	query += ` ORDER BY saved_wishlist DESC, created_at DESC LIMIT $2`

	rows, err := s.DB.Query(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ExploreRecommendation, 0)
	for rows.Next() {
		r, err := scanExploreRec(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetExploreRecommendation fetches one recommendation owned by userID.
func (s *Service) GetExploreRecommendation(ctx context.Context, userID, recID string) (*ExploreRecommendation, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, linked_tile_ids, mode, prompt, title, brand, retailer,
		       category, garment_slot, color, price_estimate, product_url, image_url,
		       cached_image_path, why_it_fits, style_tags, saved_wishlist, affiliate_ready_url, created_at
		FROM core.explore_recommendations
		WHERE id = $1 AND user_id = $2
	`, recID, userID)
	r, err := scanExploreRec(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &r, nil
}

// ToggleExploreWishlist toggles or sets saved_wishlist on an Explore recommendation.
func (s *Service) ToggleExploreWishlist(ctx context.Context, userID, recID string, wishlist *bool) (*ExploreRecommendation, error) {
	cur, err := s.GetExploreRecommendation(ctx, userID, recID)
	if err != nil {
		return nil, err
	}
	next := !cur.SavedWishlist
	if wishlist != nil {
		next = *wishlist
	}
	row := s.DB.QueryRow(ctx, `
		UPDATE core.explore_recommendations
		SET saved_wishlist = $3
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, linked_tile_ids, mode, prompt, title, brand, retailer,
		          category, garment_slot, color, price_estimate, product_url, image_url,
		          cached_image_path, why_it_fits, style_tags, saved_wishlist, affiliate_ready_url, created_at
	`, recID, userID, next)
	updated, err := scanExploreRec(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteExploreRecommendation deletes a recommendation and its cached image.
func (s *Service) DeleteExploreRecommendation(ctx context.Context, userID, recID string) error {
	cur, err := s.GetExploreRecommendation(ctx, userID, recID)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM core.explore_recommendations WHERE id = $1 AND user_id = $2`, recID, userID)
	if err != nil {
		return err
	}
	_ = s.Storage.DeleteFile(cur.CachedImagePath)
	return nil
}

// EnsureExploreItemImage returns the cached image bytes for an Explore recommendation,
// fetching or generating and caching it on demand if missing.
func (s *Service) EnsureExploreItemImage(ctx context.Context, userID string, rec *ExploreRecommendation) ([]byte, string, error) {
	if rec == nil {
		return nil, "", ErrNotFound
	}
	if rec.CachedImagePath != "" {
		if data, _, err := s.Storage.ReadFile(rec.CachedImagePath); err == nil && len(data) > 0 {
			return data, http.DetectContentType(data), nil
		}
	}

	var imgBytes []byte
	var mime string
	if strings.HasPrefix(rec.ImageURL, "https://") {
		if raw, m, err := DownloadPublicImage(ctx, rec.ImageURL); err == nil && len(raw) > 0 {
			imgBytes = raw
			mime = m
		}
	}
	if len(imgBytes) == 0 && s.AI.ImageEnabled() {
		gen, err := s.AI.GenerateGarmentPreviewCard(ctx, rec.Title, rec.Brand, rec.Color, rec.GarmentSlot)
		if err != nil {
			return nil, "", err
		}
		imgBytes = gen
		mime = "image/png"
	}
	if len(imgBytes) == 0 {
		return nil, "", errors.New("no image available for this item")
	}

	rel, err := s.Storage.SaveScopedFile(userID, "explore", "", rec.ID+extForMIME(mime), imgBytes)
	if err == nil {
		rec.CachedImagePath = rel
		rec.PopulateURLs()
		_, _ = s.DB.Exec(ctx, `UPDATE core.explore_recommendations SET cached_image_path = $3 WHERE id = $1 AND user_id = $2`, rec.ID, userID, rel)
	}
	return imgBytes, mime, nil
}

func extForMIME(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	default:
		return ".png"
	}
}

func scanExploreRec(r rowScanner) (ExploreRecommendation, error) {
	var rec ExploreRecommendation
	var linkedRaw, tagsRaw []byte
	err := r.Scan(
		&rec.ID, &rec.UserID, &linkedRaw, &rec.Mode, &rec.Prompt,
		&rec.Title, &rec.Brand, &rec.Retailer, &rec.Category, &rec.GarmentSlot,
		&rec.Color, &rec.PriceEstimate, &rec.ProductURL, &rec.ImageURL,
		&rec.CachedImagePath, &rec.WhyItFits, &tagsRaw, &rec.SavedWishlist,
		&rec.AffiliateReadyURL, &rec.CreatedAt,
	)
	if err != nil {
		return rec, err
	}
	_ = json.Unmarshal(linkedRaw, &rec.LinkedTileIDs)
	_ = json.Unmarshal(tagsRaw, &rec.StyleTags)
	if rec.LinkedTileIDs == nil {
		rec.LinkedTileIDs = []string{}
	}
	if rec.StyleTags == nil {
		rec.StyleTags = []string{}
	}
	rec.PopulateURLs()
	return rec, nil
}

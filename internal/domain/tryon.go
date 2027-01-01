package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ListTryOnAvatars returns all fitting room avatars owned by userID.
func (s *Service) ListTryOnAvatars(ctx context.Context, userID string) ([]TryOnAvatar, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, label, original_image_path, prepared_image_path,
		       active_variant, prep_notes, is_default, created_at, updated_at
		FROM core.tryon_avatars
		WHERE user_id = $1
		ORDER BY is_default DESC, updated_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TryOnAvatar, 0)
	for rows.Next() {
		a, err := scanTryOnAvatar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetTryOnAvatar loads one fitting room avatar owned by userID.
func (s *Service) GetTryOnAvatar(ctx context.Context, userID, avatarID string) (*TryOnAvatar, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, label, original_image_path, prepared_image_path,
		       active_variant, prep_notes, is_default, created_at, updated_at
		FROM core.tryon_avatars
		WHERE id = $1 AND user_id = $2
	`, avatarID, userID)
	a, err := scanTryOnAvatar(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &a, nil
}

// CreateTryOnAvatar stores a private full-body photo under /data/closet/<user_id>/avatars/<id>/original.*
// and creates a core.tryon_avatars record.
func (s *Service) CreateTryOnAvatar(ctx context.Context, userID, label string, rawBytes []byte) (*TryOnAvatar, error) {
	if len(rawBytes) == 0 {
		return nil, errors.New("empty image upload")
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
		return nil, errors.New("please upload a JPEG, PNG, or WebP full-body photo")
	}

	if strings.TrimSpace(label) == "" {
		label = "My Fitting Model"
	}

	avatarID := uuid.NewString()
	origRel, err := s.Storage.SaveScopedFile(userID, "avatars", avatarID, "original"+ext, rawBytes)
	if err != nil {
		return nil, fmt.Errorf("save avatar image: %w", err)
	}

	// Mark as default if user has no default avatar yet
	var existingCount int
	_ = s.DB.QueryRow(ctx, `SELECT COUNT(*) FROM core.tryon_avatars WHERE user_id = $1`, userID).Scan(&existingCount)
	isDefault := existingCount == 0

	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.tryon_avatars (
			id, user_id, label, original_image_path, prepared_image_path, active_variant, is_default
		) VALUES ($1, $2, $3, $4, '', 'original', $5)
		RETURNING id, user_id, label, original_image_path, prepared_image_path,
		          active_variant, prep_notes, is_default, created_at, updated_at
	`, avatarID, userID, strings.TrimSpace(label), origRel, isDefault)
	a, err := scanTryOnAvatar(row)
	if err != nil {
		_ = s.Storage.DeleteScopedDir(userID, "avatars", avatarID)
		return nil, err
	}
	return &a, nil
}

// UpdateTryOnAvatar updates label, active_variant (prepared/original), or default flag.
func (s *Service) UpdateTryOnAvatar(ctx context.Context, userID, avatarID string, label, activeVariant *string, isDefault *bool) (*TryOnAvatar, error) {
	cur, err := s.GetTryOnAvatar(ctx, userID, avatarID)
	if err != nil {
		return nil, err
	}
	if label != nil && strings.TrimSpace(*label) != "" {
		cur.Label = strings.TrimSpace(*label)
	}
	if activeVariant != nil && (*activeVariant == "prepared" || *activeVariant == "original") {
		if *activeVariant == "prepared" && cur.PreparedImagePath != "" {
			cur.ActiveVariant = "prepared"
		} else if *activeVariant == "original" {
			cur.ActiveVariant = "original"
		}
	}
	if isDefault != nil && *isDefault {
		_, _ = s.DB.Exec(ctx, `UPDATE core.tryon_avatars SET is_default = FALSE WHERE user_id = $1`, userID)
		cur.IsDefault = true
	}

	row := s.DB.QueryRow(ctx, `
		UPDATE core.tryon_avatars
		SET label = $3, active_variant = $4, is_default = $5, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, label, original_image_path, prepared_image_path,
		          active_variant, prep_notes, is_default, created_at, updated_at
	`, avatarID, userID, cur.Label, cur.ActiveVariant, cur.IsDefault)
	updated, err := scanTryOnAvatar(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// PrepareTryOnAvatar runs Gemini studio fitting-room preparation on the uploaded avatar.
func (s *Service) PrepareTryOnAvatar(ctx context.Context, userID, avatarID, mode string) (*TryOnAvatar, error) {
	cur, err := s.GetTryOnAvatar(ctx, userID, avatarID)
	if err != nil {
		return nil, err
	}
	if cur.OriginalImagePath == "" {
		return nil, errors.New("avatar has no original image")
	}
	origBytes, _, err := s.Storage.ReadFile(cur.OriginalImagePath)
	if err != nil {
		return nil, err
	}
	mime := http.DetectContentType(origBytes)
	prepBytes, err := s.AI.PrepareFittingAvatar(ctx, origBytes, mime, mode)
	if err != nil {
		return nil, err
	}
	prepRel, err := s.Storage.SaveScopedFile(userID, "avatars", avatarID, "prepared.png", prepBytes)
	if err != nil {
		return nil, fmt.Errorf("save prepared avatar: %w", err)
	}

	notes := "Studio lighting, warm neutral backdrop & seamless basewear prepared."
	if mode == "lighting_only" {
		notes = "Studio lighting & clean neutral fitting-room backdrop prepared."
	}

	row := s.DB.QueryRow(ctx, `
		UPDATE core.tryon_avatars
		SET prepared_image_path = $3, active_variant = 'prepared', prep_notes = $4, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, label, original_image_path, prepared_image_path,
		          active_variant, prep_notes, is_default, created_at, updated_at
	`, avatarID, userID, prepRel, notes)
	updated, err := scanTryOnAvatar(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteTryOnAvatar deletes a fitting room avatar and its private images.
func (s *Service) DeleteTryOnAvatar(ctx context.Context, userID, avatarID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.tryon_avatars WHERE id = $1 AND user_id = $2`, avatarID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = s.Storage.DeleteScopedDir(userID, "avatars", avatarID)
	return nil
}

// RenderTryOnRequest selects an avatar and garments from Closet and/or Explore.
type RenderTryOnRequest struct {
	AvatarID      string              `json:"avatar_id"`
	Name          string              `json:"name"`
	Notes         string              `json:"notes"`
	SelectedItems []TryOnSelectedItem `json:"selected_items"`
}

// RenderTryOn generates a realistic composite Virtual Try-On image and persists the session.
func (s *Service) RenderTryOn(ctx context.Context, userID string, req RenderTryOnRequest) (*TryOnSession, error) {
	if len(req.SelectedItems) == 0 {
		return nil, errors.New("select at least one garment to try on")
	}
	if len(req.SelectedItems) > 6 {
		req.SelectedItems = req.SelectedItems[:6]
	}

	var avatar *TryOnAvatar
	var err error
	if strings.TrimSpace(req.AvatarID) != "" {
		avatar, err = s.GetTryOnAvatar(ctx, userID, req.AvatarID)
	} else {
		list, lErr := s.ListTryOnAvatars(ctx, userID)
		if lErr == nil && len(list) > 0 {
			avatar = &list[0]
		}
	}
	if err != nil || avatar == nil {
		return nil, errors.New("upload a full-body fitting model photo first")
	}

	avatarPath := avatar.OriginalImagePath
	if avatar.ActiveVariant == "prepared" && avatar.PreparedImagePath != "" {
		avatarPath = avatar.PreparedImagePath
	}
	avatarBytes, _, err := s.Storage.ReadFile(avatarPath)
	if err != nil {
		return nil, fmt.Errorf("read avatar photo: %w", err)
	}
	avatarMime := http.DetectContentType(avatarBytes)

	resolvedItems := make([]TryOnSelectedItem, 0, len(req.SelectedItems))
	garmentInputs := make([]TryOnGarmentInput, 0, len(req.SelectedItems))

	for _, sel := range req.SelectedItems {
		switch sel.Source {
		case "explore":
			rec, gErr := s.GetExploreRecommendation(ctx, userID, sel.ID)
			if gErr != nil {
				continue
			}
			imgBytes, imgMime, imgErr := s.EnsureExploreItemImage(ctx, userID, rec)
			if imgErr != nil || len(imgBytes) == 0 {
				continue
			}
			resolvedItems = append(resolvedItems, TryOnSelectedItem{
				Source:   "explore",
				ID:       rec.ID,
				Slot:     rec.GarmentSlot,
				Title:    rec.Title,
				ImageURL: rec.DisplayImageURL,
			})
			garmentInputs = append(garmentInputs, TryOnGarmentInput{
				Slot:     rec.GarmentSlot,
				Title:    fmt.Sprintf("%s (%s, %s)", rec.Title, rec.Brand, rec.Color),
				MIMEType: imgMime,
				Bytes:    imgBytes,
			})
		default: // closet
			it, gErr := s.GetItem(ctx, userID, sel.ID)
			if gErr != nil {
				continue
			}
			imgPath := it.PolishedImagePath
			if imgPath == "" {
				imgPath = it.CutoutImagePath
			}
			if imgPath == "" {
				imgPath = it.OriginalImagePath
			}
			if imgPath == "" {
				continue
			}
			imgBytes, _, rErr := s.Storage.ReadFile(imgPath)
			if rErr != nil {
				continue
			}
			resolvedItems = append(resolvedItems, TryOnSelectedItem{
				Source:   "closet",
				ID:       it.ID,
				Slot:     it.GarmentSlot,
				Title:    it.Title,
				ImageURL: it.ActiveImageURL,
			})
			garmentInputs = append(garmentInputs, TryOnGarmentInput{
				Slot:     it.GarmentSlot,
				Title:    it.Title,
				MIMEType: http.DetectContentType(imgBytes),
				Bytes:    imgBytes,
			})
		}
	}

	if len(garmentInputs) == 0 {
		return nil, errors.New("could not load images for the selected garments")
	}

	resultBytes, err := s.AI.RenderVirtualTryOn(ctx, avatarBytes, avatarMime, garmentInputs)
	if err != nil {
		return nil, err
	}

	sessionID := uuid.NewString()
	resRel, err := s.Storage.SaveScopedFile(userID, "tryon", "", sessionID+".png", resultBytes)
	if err != nil {
		return nil, fmt.Errorf("save try-on result: %w", err)
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		var titles []string
		for _, r := range resolvedItems {
			titles = append(titles, r.Title)
			if len(titles) >= 2 {
				break
			}
		}
		name = strings.Join(titles, " + ")
		if len(resolvedItems) > 2 {
			name += fmt.Sprintf(" (+%d)", len(resolvedItems)-2)
		}
	}

	selJSON, _ := json.Marshal(resolvedItems)
	avatarIDCopy := avatar.ID
	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.tryon_sessions (id, user_id, avatar_id, name, selected_items, result_image_path, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, user_id, avatar_id, name, selected_items, result_image_path, notes, favorite, created_at
	`, sessionID, userID, &avatarIDCopy, name, selJSON, resRel, strings.TrimSpace(req.Notes))
	sess, err := scanTryOnSession(row)
	if err != nil {
		_ = s.Storage.DeleteFile(resRel)
		return nil, err
	}
	return &sess, nil
}

// ListTryOnSessions returns recent Virtual Try-On renders for userID.
func (s *Service) ListTryOnSessions(ctx context.Context, userID string) ([]TryOnSession, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, avatar_id, name, selected_items, result_image_path, notes, favorite, created_at
		FROM core.tryon_sessions
		WHERE user_id = $1
		ORDER BY favorite DESC, created_at DESC
		LIMIT 60
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TryOnSession, 0)
	for rows.Next() {
		ss, err := scanTryOnSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ss)
	}
	return out, rows.Err()
}

// GetTryOnSession returns one try-on session owned by userID.
func (s *Service) GetTryOnSession(ctx context.Context, userID, sessionID string) (*TryOnSession, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, avatar_id, name, selected_items, result_image_path, notes, favorite, created_at
		FROM core.tryon_sessions
		WHERE id = $1 AND user_id = $2
	`, sessionID, userID)
	ss, err := scanTryOnSession(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &ss, nil
}

// UpdateTryOnSession updates name, notes, or favorite flag on a try-on session.
func (s *Service) UpdateTryOnSession(ctx context.Context, userID, sessionID string, name, notes *string, favorite *bool) (*TryOnSession, error) {
	cur, err := s.GetTryOnSession(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	if name != nil && strings.TrimSpace(*name) != "" {
		cur.Name = strings.TrimSpace(*name)
	}
	if notes != nil {
		cur.Notes = strings.TrimSpace(*notes)
	}
	if favorite != nil {
		cur.Favorite = *favorite
	}
	row := s.DB.QueryRow(ctx, `
		UPDATE core.tryon_sessions
		SET name = $3, notes = $4, favorite = $5
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, avatar_id, name, selected_items, result_image_path, notes, favorite, created_at
	`, sessionID, userID, cur.Name, cur.Notes, cur.Favorite)
	updated, err := scanTryOnSession(row)
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// DeleteTryOnSession deletes a try-on session and its generated image.
func (s *Service) DeleteTryOnSession(ctx context.Context, userID, sessionID string) error {
	cur, err := s.GetTryOnSession(ctx, userID, sessionID)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `DELETE FROM core.tryon_sessions WHERE id = $1 AND user_id = $2`, sessionID, userID)
	if err != nil {
		return err
	}
	_ = s.Storage.DeleteFile(cur.ResultImagePath)
	return nil
}

func scanTryOnAvatar(r rowScanner) (TryOnAvatar, error) {
	var a TryOnAvatar
	err := r.Scan(
		&a.ID, &a.UserID, &a.Label, &a.OriginalImagePath, &a.PreparedImagePath,
		&a.ActiveVariant, &a.PrepNotes, &a.IsDefault, &a.CreatedAt, &a.UpdatedAt,
	)
	if err != nil {
		return a, err
	}
	a.PopulateURLs()
	return a, nil
}

func scanTryOnSession(r rowScanner) (TryOnSession, error) {
	var ss TryOnSession
	var selRaw []byte
	err := r.Scan(
		&ss.ID, &ss.UserID, &ss.AvatarID, &ss.Name, &selRaw,
		&ss.ResultImagePath, &ss.Notes, &ss.Favorite, &ss.CreatedAt,
	)
	if err != nil {
		return ss, err
	}
	_ = json.Unmarshal(selRaw, &ss.SelectedItems)
	if ss.SelectedItems == nil {
		ss.SelectedItems = []TryOnSelectedItem{}
	}
	ss.PopulateURL()
	return ss, nil
}

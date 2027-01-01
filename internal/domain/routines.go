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
)

const maxRoutineNewPhotosPerRun = 24

// EnsureStarterRoutine creates the default "Sync Closet from Personal Space" routine if the user has 0 routines.
func (s *Service) EnsureStarterRoutine(ctx context.Context, userID, closetTileID string) error {
	var count int
	if err := s.DB.QueryRow(ctx, `SELECT COUNT(*) FROM core.ai_routines WHERE user_id = $1`, userID).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	linked := []string{}
	if closetTileID != "" {
		linked = append(linked, closetTileID)
	} else {
		// Look up user's closet-clothes tile if any
		var tid string
		if err := s.DB.QueryRow(ctx, `SELECT id FROM core.space_tiles WHERE user_id = $1 AND slug = 'closet-clothes' LIMIT 1`, userID).Scan(&tid); err == nil && tid != "" {
			linked = append(linked, tid)
		}
	}
	linkedJSON, _ := json.Marshal(linked)
	_, err := s.DB.Exec(ctx, `
		INSERT INTO core.ai_routines (
			user_id, name, description, routine_type, linked_tile_ids, instructions,
			schedule, enabled, auto_polish, sync_removals
		) VALUES (
			$1,
			'Sync Closet from Personal Space',
			'Automatically imports new garments from your linked Closet Clothes tile & shared Google Photos album, removes backgrounds with Studio Polish for Virtual Try-On, and archives removed photos.',
			'closet_sync',
			$2,
			'Review photos in my Closet Clothes tile; when I add or remove photos, sync my Closet: remove background, flatten garment, adjust lighting, auto-tag garment slot, and prep for Virtual Try-On.',
			'manual',
			TRUE,
			TRUE,
			TRUE
		)
	`, userID, linkedJSON)
	return err
}

// ListRoutines returns all AI routines for userID (auto-seeding starter tiles & default routine on first load).
func (s *Service) ListRoutines(ctx context.Context, userID string) ([]AIRoutine, error) {
	_ = s.EnsureStarterTiles(ctx, userID)
	_ = s.EnsureStarterRoutine(ctx, userID, "")

	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, name, description, routine_type, linked_tile_ids, instructions,
		       schedule, enabled, auto_polish, sync_removals, last_run_at, last_status, last_summary,
		       created_at, updated_at
		FROM core.ai_routines
		WHERE user_id = $1
		ORDER BY created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AIRoutine, 0)
	for rows.Next() {
		rt, err := scanAIRoutine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rt)
	}
	return out, rows.Err()
}

// GetRoutine fetches one AI routine owned by userID.
func (s *Service) GetRoutine(ctx context.Context, userID, routineID string) (*AIRoutine, error) {
	row := s.DB.QueryRow(ctx, `
		SELECT id, user_id, name, description, routine_type, linked_tile_ids, instructions,
		       schedule, enabled, auto_polish, sync_removals, last_run_at, last_status, last_summary,
		       created_at, updated_at
		FROM core.ai_routines
		WHERE id = $1 AND user_id = $2
	`, routineID, userID)
	rt, err := scanAIRoutine(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rt, nil
}

// RoutineInput describes create/update fields for an AI Routine.
type RoutineInput struct {
	Name          *string   `json:"name"`
	Description   *string   `json:"description"`
	RoutineType   *string   `json:"routine_type"`
	LinkedTileIDs *[]string `json:"linked_tile_ids"`
	Instructions  *string   `json:"instructions"`
	Schedule      *string   `json:"schedule"`
	Enabled       *bool     `json:"enabled"`
	AutoPolish    *bool     `json:"auto_polish"`
	SyncRemovals  *bool     `json:"sync_removals"`
}

// CreateRoutine creates a new tile-linked AI routine.
func (s *Service) CreateRoutine(ctx context.Context, userID string, in RoutineInput) (*AIRoutine, error) {
	name := "New AI Routine"
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		name = strings.TrimSpace(*in.Name)
	}
	desc := ""
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	rtype := "closet_sync"
	if in.RoutineType != nil && ValidRoutineTypes[*in.RoutineType] {
		rtype = *in.RoutineType
	}
	linked := []string{}
	if in.LinkedTileIDs != nil {
		linked = cleanStringSlice(*in.LinkedTileIDs, 20)
	}
	instr := ""
	if in.Instructions != nil {
		instr = strings.TrimSpace(*in.Instructions)
	}
	sched := "manual"
	if in.Schedule != nil && ValidRoutineSchedules[*in.Schedule] {
		sched = *in.Schedule
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	autoPolish := true
	if in.AutoPolish != nil {
		autoPolish = *in.AutoPolish
	}
	syncRemovals := true
	if in.SyncRemovals != nil {
		syncRemovals = *in.SyncRemovals
	}

	linkedJSON, _ := json.Marshal(linked)
	row := s.DB.QueryRow(ctx, `
		INSERT INTO core.ai_routines (
			user_id, name, description, routine_type, linked_tile_ids, instructions,
			schedule, enabled, auto_polish, sync_removals
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, user_id, name, description, routine_type, linked_tile_ids, instructions,
		          schedule, enabled, auto_polish, sync_removals, last_run_at, last_status, last_summary,
		          created_at, updated_at
	`, userID, name, desc, rtype, linkedJSON, instr, sched, enabled, autoPolish, syncRemovals)
	rt, err := scanAIRoutine(row)
	if err != nil {
		return nil, err
	}
	return &rt, nil
}

// UpdateRoutine modifies an existing AI routine.
func (s *Service) UpdateRoutine(ctx context.Context, userID, routineID string, in RoutineInput) (*AIRoutine, error) {
	cur, err := s.GetRoutine(ctx, userID, routineID)
	if err != nil {
		return nil, err
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		cur.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		cur.Description = strings.TrimSpace(*in.Description)
	}
	if in.RoutineType != nil && ValidRoutineTypes[*in.RoutineType] {
		cur.RoutineType = *in.RoutineType
	}
	if in.LinkedTileIDs != nil {
		cur.LinkedTileIDs = cleanStringSlice(*in.LinkedTileIDs, 20)
	}
	if in.Instructions != nil {
		cur.Instructions = strings.TrimSpace(*in.Instructions)
	}
	if in.Schedule != nil && ValidRoutineSchedules[*in.Schedule] {
		cur.Schedule = *in.Schedule
	}
	if in.Enabled != nil {
		cur.Enabled = *in.Enabled
	}
	if in.AutoPolish != nil {
		cur.AutoPolish = *in.AutoPolish
	}
	if in.SyncRemovals != nil {
		cur.SyncRemovals = *in.SyncRemovals
	}

	linkedJSON, _ := json.Marshal(cur.LinkedTileIDs)
	row := s.DB.QueryRow(ctx, `
		UPDATE core.ai_routines
		SET name = $3, description = $4, routine_type = $5, linked_tile_ids = $6,
		    instructions = $7, schedule = $8, enabled = $9, auto_polish = $10, sync_removals = $11,
		    updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, name, description, routine_type, linked_tile_ids, instructions,
		          schedule, enabled, auto_polish, sync_removals, last_run_at, last_status, last_summary,
		          created_at, updated_at
	`, routineID, userID, cur.Name, cur.Description, cur.RoutineType, linkedJSON,
		cur.Instructions, cur.Schedule, cur.Enabled, cur.AutoPolish, cur.SyncRemovals)
	rt, err := scanAIRoutine(row)
	if err != nil {
		return nil, err
	}
	return &rt, nil
}

// DeleteRoutine deletes a routine and its run history.
func (s *Service) DeleteRoutine(ctx context.Context, userID, routineID string) error {
	ct, err := s.DB.Exec(ctx, `DELETE FROM core.ai_routines WHERE id = $1 AND user_id = $2`, routineID, userID)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListRoutineRuns returns recent run logs for a routine owned by userID.
func (s *Service) ListRoutineRuns(ctx context.Context, userID, routineID string, limit int) ([]RoutineRun, error) {
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	rows, err := s.DB.Query(ctx, `
		SELECT id, routine_id, user_id, status, added_count, updated_count, removed_count,
		       log_entries, error_message, started_at, finished_at
		FROM core.routine_runs
		WHERE routine_id = $1 AND user_id = $2
		ORDER BY started_at DESC
		LIMIT $3
	`, routineID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RoutineRun, 0)
	for rows.Next() {
		rr, err := scanRoutineRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rr)
	}
	return out, rows.Err()
}

// RunRoutine executes an AI routine immediately and records a detailed RoutineRun.
func (s *Service) RunRoutine(ctx context.Context, userID, routineID string) (*AIRoutine, *RoutineRun, error) {
	rt, err := s.GetRoutine(ctx, userID, routineID)
	if err != nil {
		return nil, nil, err
	}

	runID := uuid.NewString()
	logs := make([]RoutineLogEntry, 0, 16)
	addLog := func(level, msg string) {
		logs = append(logs, RoutineLogEntry{
			Time:    time.Now().UTC().Format(time.RFC3339),
			Level:   level,
			Message: msg,
		})
	}

	addLog("info", fmt.Sprintf("Started routine %q (%s)", rt.Name, rt.RoutineType))
	_, err = s.DB.Exec(ctx, `
		INSERT INTO core.routine_runs (id, routine_id, user_id, status, log_entries)
		VALUES ($1, $2, $3, 'running', '[]'::jsonb)
	`, runID, rt.ID, userID)
	if err != nil {
		return nil, nil, err
	}

	// Gather linked Personal Space tiles
	linkedTiles := make([]SpaceTile, 0, len(rt.LinkedTileIDs))
	for _, tid := range rt.LinkedTileIDs {
		t, gErr := s.GetSpaceTile(ctx, userID, tid)
		if gErr == nil && t != nil {
			linkedTiles = append(linkedTiles, *t)
		}
	}

	var (
		addedCount   int
		updatedCount int
		removedCount int
		summary      *RoutineSummary
		runErr       error
	)

	switch rt.RoutineType {
	case "closet_sync":
		addedCount, updatedCount, removedCount, summary, runErr = s.execClosetSyncRoutine(ctx, userID, rt, linkedTiles, addLog)
	default:
		summary, runErr = s.execAIRoutine(ctx, userID, rt, linkedTiles, addLog)
	}

	status := "completed"
	errMsg := ""
	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
		addLog("error", "Routine failed: "+errMsg)
		if summary == nil {
			summary = &RoutineSummary{Message: errMsg, FinishedAt: time.Now().UTC().Format(time.RFC3339)}
		}
	} else {
		if summary == nil {
			summary = &RoutineSummary{
				Message:      fmt.Sprintf("Completed: %d added, %d updated, %d archived.", addedCount, updatedCount, removedCount),
				AddedCount:   addedCount,
				UpdatedCount: updatedCount,
				RemovedCount: removedCount,
				FinishedAt:   time.Now().UTC().Format(time.RFC3339),
			}
		}
		addLog("ok", summary.Message)
	}

	logsJSON, _ := json.Marshal(logs)
	summaryJSON, _ := json.Marshal(summary)

	row := s.DB.QueryRow(ctx, `
		UPDATE core.routine_runs
		SET status = $2, added_count = $3, updated_count = $4, removed_count = $5,
		    log_entries = $6, error_message = $7, finished_at = now()
		WHERE id = $1
		RETURNING id, routine_id, user_id, status, added_count, updated_count, removed_count,
		          log_entries, error_message, started_at, finished_at
	`, runID, status, addedCount, updatedCount, removedCount, logsJSON, errMsg)
	runRec, scanErr := scanRoutineRun(row)
	if scanErr != nil {
		return nil, nil, scanErr
	}

	rtRow := s.DB.QueryRow(ctx, `
		UPDATE core.ai_routines
		SET last_run_at = now(), last_status = $3, last_summary = $4, updated_at = now()
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, name, description, routine_type, linked_tile_ids, instructions,
		          schedule, enabled, auto_polish, sync_removals, last_run_at, last_status, last_summary,
		          created_at, updated_at
	`, rt.ID, userID, status, summaryJSON)
	updatedRt, rtErr := scanAIRoutine(rtRow)
	if rtErr != nil {
		return nil, &runRec, rtErr
	}
	return &updatedRt, &runRec, nil
}

func (s *Service) execClosetSyncRoutine(
	ctx context.Context,
	userID string,
	rt *AIRoutine,
	tiles []SpaceTile,
	addLog func(level, msg string),
) (added, updated, removed int, summary *RoutineSummary, err error) {
	if len(tiles) == 0 {
		msg := "No Personal Space tiles linked to this routine. Link your Closet Clothes tile first."
		addLog("warn", msg)
		return 0, 0, 0, &RoutineSummary{Message: msg, FinishedAt: time.Now().UTC().Format(time.RFC3339)}, nil
	}

	// Load all active wardrobe items for deduplication & removal diffing
	allActive, err := s.ListItems(ctx, userID, ItemFilter{Limit: 500})
	if err != nil {
		return 0, 0, 0, nil, err
	}

	existingByRef := make(map[string]WardrobeItem)
	existingByHash := make(map[string]WardrobeItem)
	for _, it := range allActive {
		if it.SourceRef != "" {
			existingByRef[StablePhotoKey(it.SourceRef)] = it
		}
		if it.SourceImageHash != "" {
			existingByHash[it.SourceImageHash] = it
		}
	}

	var highlights []string
	totalSourcesChecked := 0

	for _, tile := range tiles {
		addLog("info", fmt.Sprintf("Scanning tile %q (%d blocks)", tile.Title, len(tile.Blocks)))

		currentKeysForTile := make(map[string]bool)
		currentHashesForTile := make(map[string]bool)
		tileAlbumFetchErrors := 0
		tileHadAnySource := false
		albumCountOnTile := 0
		albumPhotosFoundOnTile := 0

		// 1. Scan Google Photos shared album links in this tile
		for _, blk := range tile.Blocks {
			if blk.Type != "album_link" {
				continue
			}
			rawURL := strings.TrimSpace(blk.URL)
			if rawURL == "" {
				continue
			}
			albumCountOnTile++
			tileHadAnySource = true
			totalSourcesChecked++

			photos, pErr := PreviewSharedAlbum(ctx, rawURL)
			if pErr != nil {
				tileAlbumFetchErrors++
				addLog("warn", fmt.Sprintf("Could not fetch album %q: %v", blk.Title, pErr))
				continue
			}
			albumPhotosFoundOnTile += len(photos)
			addLog("info", fmt.Sprintf("Album %q has %d photos", blk.Title, len(photos)))

			for _, ph := range photos {
				key := StablePhotoKey(ph.BaseURL)
				currentKeysForTile[key] = true

				if existing, ok := existingByRef[key]; ok {
					if existing.SourceImageHash != "" {
						currentHashesForTile[existing.SourceImageHash] = true
					}
					// If auto_polish is enabled and item has not been polished yet, polish up to budget
					if rt.AutoPolish && !existing.HasPolished && s.AI.ImageEnabled() && (added+updated) < maxRoutineNewPhotosPerRun {
						if _, polErr := s.StudioPolishItem(ctx, userID, existing.ID); polErr == nil {
							updated++
							addLog("ok", fmt.Sprintf("Studio Polished existing item %q", existing.Title))
						}
					}
					continue
				}

				if added >= maxRoutineNewPhotosPerRun {
					continue
				}

				rawImg, dlErr := DownloadGooglePhoto(ctx, ph.BaseURL, 1600)
				if dlErr != nil {
					addLog("warn", fmt.Sprintf("Skipped photo %s: download error (%v)", ph.ID, dlErr))
					continue
				}
				hash := ComputeContentHash(rawImg)
				currentHashesForTile[hash] = true

				if existing, ok := existingByHash[hash]; ok {
					// Already exists by content hash (e.g. uploaded earlier) — link metadata
					existingByRef[key] = existing
					continue
				}

				tileIDCopy := tile.ID
				item, cErr := s.CreateItemFromBytesWithMeta(ctx, userID, rawImg, ItemCreateMeta{
					SourceType:      "routine_sync",
					SourceRef:       key,
					SourceTileID:    &tileIDCopy,
					SourceAlbumURL:  rawURL,
					SourceImageHash: hash,
				})
				if cErr != nil {
					addLog("warn", fmt.Sprintf("Import failed for %s: %v", ph.ID, cErr))
					continue
				}
				added++
				existingByRef[key] = *item
				existingByHash[hash] = *item
				addLog("ok", fmt.Sprintf("Added %q (%s)", item.Title, item.GarmentSlot))

				if rt.AutoPolish && s.AI.ImageEnabled() {
					if polItem, polErr := s.StudioPolishItem(ctx, userID, item.ID); polErr == nil {
						addLog("ok", fmt.Sprintf("Studio Polished %q for Virtual Try-On", polItem.Title))
						highlights = append(highlights, "Added & polished "+polItem.Title)
					} else {
						addLog("warn", fmt.Sprintf("Studio Polish skipped for %q: %v", item.Title, polErr))
						highlights = append(highlights, "Added "+item.Title)
					}
				} else {
					highlights = append(highlights, "Added "+item.Title)
				}
			}
		}

		// 2. Scan directly uploaded photo blocks in this tile
		for _, blk := range tile.Blocks {
			if blk.Type != "photo" || blk.ImagePath == "" {
				continue
			}
			tileHadAnySource = true
			totalSourcesChecked++
			photoKey := "tile_photo:" + blk.ID
			currentKeysForTile[photoKey] = true

			rawImg, _, rErr := s.Storage.ReadFile(blk.ImagePath)
			if rErr != nil {
				addLog("warn", fmt.Sprintf("Could not read tile photo %q", blk.Title))
				continue
			}
			hash := ComputeContentHash(rawImg)
			currentHashesForTile[hash] = true

			if existing, ok := existingByRef[photoKey]; ok {
				if rt.AutoPolish && !existing.HasPolished && s.AI.ImageEnabled() && (added+updated) < maxRoutineNewPhotosPerRun {
					if _, polErr := s.StudioPolishItem(ctx, userID, existing.ID); polErr == nil {
						updated++
						addLog("ok", fmt.Sprintf("Studio Polished %q", existing.Title))
					}
				}
				continue
			}
			if existing, ok := existingByHash[hash]; ok {
				existingByRef[photoKey] = existing
				continue
			}
			if added >= maxRoutineNewPhotosPerRun {
				continue
			}

			tileIDCopy := tile.ID
			item, cErr := s.CreateItemFromBytesWithMeta(ctx, userID, rawImg, ItemCreateMeta{
				SourceType:      "space_tile",
				SourceRef:       photoKey,
				FallbackTitle:   blk.Title,
				SourceTileID:    &tileIDCopy,
				SourceImageHash: hash,
			})
			if cErr != nil {
				addLog("warn", fmt.Sprintf("Failed to import tile photo %q: %v", blk.Title, cErr))
				continue
			}
			added++
			existingByRef[photoKey] = *item
			existingByHash[hash] = *item
			addLog("ok", fmt.Sprintf("Added %q from tile %q", item.Title, tile.Title))

			if rt.AutoPolish && s.AI.ImageEnabled() {
				if polItem, polErr := s.StudioPolishItem(ctx, userID, item.ID); polErr == nil {
					addLog("ok", fmt.Sprintf("Studio Polished %q for Virtual Try-On", polItem.Title))
					highlights = append(highlights, "Added & polished "+polItem.Title)
				} else {
					highlights = append(highlights, "Added "+item.Title)
				}
			} else {
				highlights = append(highlights, "Added "+item.Title)
			}
		}

		// 3. Diff removals: archive previously synced items from this tile that are no longer present
		//    ONLY when album fetches had 0 errors AND either albums returned >= 1 photo or tile has no album links (pure photo blocks).
		safeToSyncRemovals := rt.SyncRemovals && tileAlbumFetchErrors == 0 && (albumCountOnTile == 0 || albumPhotosFoundOnTile > 0)
		if safeToSyncRemovals && tileHadAnySource {
			for _, it := range allActive {
				if it.SourceTileID == nil || *it.SourceTileID != tile.ID {
					continue
				}
				refKey := StablePhotoKey(it.SourceRef)
				if currentKeysForTile[refKey] || (it.SourceImageHash != "" && currentHashesForTile[it.SourceImageHash]) {
					continue
				}
				archived := true
				if _, uErr := s.UpdateItem(ctx, userID, it.ID, ItemPatch{Archived: &archived}); uErr == nil {
					removed++
					addLog("info", fmt.Sprintf("Archived removed item %q (no longer in %q)", it.Title, tile.Title))
					highlights = append(highlights, "Archived "+it.Title)
				}
			}
		}
	}

	var msg string
	if totalSourcesChecked == 0 {
		msg = "Linked tile(s) have no album links or photos yet. Paste your Google Photos shared album link or upload a photo in Personal Space, then click Run Now."
	} else {
		msg = fmt.Sprintf("Sync complete: %d added, %d polished/updated, %d archived.", added, updated, removed)
	}
	return added, updated, removed, &RoutineSummary{
		Message:      msg,
		AddedCount:   added,
		UpdatedCount: updated,
		RemovedCount: removed,
		Highlights:   cleanStringSlice(highlights, 8),
		FinishedAt:   time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *Service) execAIRoutine(
	ctx context.Context,
	userID string,
	rt *AIRoutine,
	tiles []SpaceTile,
	addLog func(level, msg string),
) (*RoutineSummary, error) {
	tilesText := SummarizeTilesAsText(tiles)
	items, _ := s.ListItems(ctx, userID, ItemFilter{Limit: 120})
	compact := buildCompactCatalog(items, false)
	wardrobeJSON, _ := json.Marshal(compact)

	addLog("info", fmt.Sprintf("Analyzing %d linked tile(s) and %d closet piece(s) with AI", len(tiles), len(items)))
	return s.AI.RunCustomRoutineAI(ctx, userID, rt, tilesText, string(wardrobeJSON))
}

// StartRoutineScheduler runs a lightweight background goroutine checking due scheduled AI routines.
func (s *Service) StartRoutineScheduler(ctx context.Context) {
	schedCtx, cancel := context.WithCancel(ctx)
	s.cancelBg = cancel

	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-schedCtx.Done():
				return
			case <-ticker.C:
				s.runDueScheduledRoutines(schedCtx)
			}
		}
	}()
}

func (s *Service) runDueScheduledRoutines(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("routine scheduler panic recovered", "panic", r)
		}
	}()

	rows, err := s.DB.Query(ctx, `
		SELECT id, user_id, schedule, last_run_at
		FROM core.ai_routines
		WHERE enabled = TRUE AND schedule <> 'manual'
	`)
	if err != nil {
		slog.Warn("routine scheduler query failed", "err", err)
		return
	}
	type dueRow struct {
		id, userID, schedule string
		lastRunAt            *time.Time
	}
	var due []dueRow
	now := time.Now().UTC()
	for rows.Next() {
		var r dueRow
		if err := rows.Scan(&r.id, &r.userID, &r.schedule, &r.lastRunAt); err != nil {
			continue
		}
		var interval time.Duration
		switch r.schedule {
		case "hourly":
			interval = time.Hour
		case "every_6h":
			interval = 6 * time.Hour
		case "daily":
			interval = 24 * time.Hour
		default:
			continue
		}
		if r.lastRunAt == nil || now.Sub(*r.lastRunAt) >= interval {
			due = append(due, r)
		}
	}
	rows.Close()

	for _, d := range due {
		if ctx.Err() != nil {
			return
		}
		runCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		if _, _, err := s.RunRoutine(runCtx, d.userID, d.id); err != nil {
			slog.Warn("scheduled routine execution failed", "routine_id", d.id, "err", err)
		}
		cancel()
	}
}

func scanAIRoutine(r rowScanner) (AIRoutine, error) {
	var rt AIRoutine
	var linkedRaw, summaryRaw []byte
	err := r.Scan(
		&rt.ID, &rt.UserID, &rt.Name, &rt.Description, &rt.RoutineType,
		&linkedRaw, &rt.Instructions, &rt.Schedule, &rt.Enabled,
		&rt.AutoPolish, &rt.SyncRemovals, &rt.LastRunAt, &rt.LastStatus,
		&summaryRaw, &rt.CreatedAt, &rt.UpdatedAt,
	)
	if err != nil {
		return rt, err
	}
	_ = json.Unmarshal(linkedRaw, &rt.LinkedTileIDs)
	if rt.LinkedTileIDs == nil {
		rt.LinkedTileIDs = []string{}
	}
	if len(summaryRaw) > 2 {
		var sum RoutineSummary
		if err := json.Unmarshal(summaryRaw, &sum); err == nil && (sum.Message != "" || sum.AddedCount > 0 || sum.RemovedCount > 0 || len(sum.Highlights) > 0) {
			rt.LastSummary = &sum
		}
	}
	return rt, nil
}

func scanRoutineRun(r rowScanner) (RoutineRun, error) {
	var rr RoutineRun
	var logsRaw []byte
	err := r.Scan(
		&rr.ID, &rr.RoutineID, &rr.UserID, &rr.Status,
		&rr.AddedCount, &rr.UpdatedCount, &rr.RemovedCount,
		&logsRaw, &rr.ErrorMessage, &rr.StartedAt, &rr.FinishedAt,
	)
	if err != nil {
		return rr, err
	}
	_ = json.Unmarshal(logsRaw, &rr.LogEntries)
	if rr.LogEntries == nil {
		rr.LogEntries = []RoutineLogEntry{}
	}
	return rr, nil
}

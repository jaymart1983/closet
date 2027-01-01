package domain

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/jaymart1983/homelab-ops/platform/pkg/auth"
)

const maxItemUploadBytes = 25 << 20 // 25 MiB per photo

// RegisterRoutes mounts all Closet HTTP API endpoints onto mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux, authSvc *auth.Service) {
	reqAuth := func(h http.HandlerFunc) http.Handler {
		return authSvc.RequireAuth(h)
	}

	// Unauthenticated app metadata & capabilities (zero PII/secrets)
	metaHandler := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{
			"app_slug":          s.Cfg.AppSlug,
			"app_name":          s.Cfg.AppName,
			"public_origin":     s.Cfg.PublicOrigin,
			"version":           s.Opts.AppCommit,
			"google_enabled":    authSvc.GoogleEnabled(),
			"dev_login_enabled": s.Cfg.DevLogin,
			"ai_enabled":        s.AI.Enabled(),
			"ai_model":          s.Opts.GeminiModel,
			"image_model":       s.Opts.GeminiImageModel,
		})
	}
	mux.HandleFunc("GET /api/meta", metaHandler)
	mux.HandleFunc("GET /api/capabilities", metaHandler)

	// Personal Space Tiles
	mux.Handle("GET /api/space/tiles", reqAuth(s.handleListSpaceTiles))
	mux.Handle("POST /api/space/tiles", reqAuth(s.handleCreateSpaceTile))
	mux.Handle("GET /api/space/tiles/{id}", reqAuth(s.handleGetSpaceTile))
	mux.Handle("PATCH /api/space/tiles/{id}", reqAuth(s.handleUpdateSpaceTile))
	mux.Handle("DELETE /api/space/tiles/{id}", reqAuth(s.handleDeleteSpaceTile))
	mux.Handle("POST /api/space/tiles/{id}/photos", reqAuth(s.handleUploadSpaceTilePhoto))
	mux.Handle("GET /api/space/photos/{tileID}/{filename}", reqAuth(s.handleServeSpacePhoto))

	// Tile-Linked AI Routines
	mux.Handle("GET /api/routines", reqAuth(s.handleListRoutines))
	mux.Handle("POST /api/routines", reqAuth(s.handleCreateRoutine))
	mux.Handle("GET /api/routines/{id}", reqAuth(s.handleGetRoutine))
	mux.Handle("PATCH /api/routines/{id}", reqAuth(s.handleUpdateRoutine))
	mux.Handle("DELETE /api/routines/{id}", reqAuth(s.handleDeleteRoutine))
	mux.Handle("POST /api/routines/{id}/run", reqAuth(s.handleRunRoutine))
	mux.Handle("GET /api/routines/{id}/runs", reqAuth(s.handleListRoutineRuns))

	// Virtual Try-On Fitting Room
	mux.Handle("GET /api/tryon/avatars", reqAuth(s.handleListTryOnAvatars))
	mux.Handle("POST /api/tryon/avatars", reqAuth(s.handleUploadTryOnAvatar))
	mux.Handle("PATCH /api/tryon/avatars/{id}", reqAuth(s.handleUpdateTryOnAvatar))
	mux.Handle("DELETE /api/tryon/avatars/{id}", reqAuth(s.handleDeleteTryOnAvatar))
	mux.Handle("POST /api/tryon/avatars/{id}/prepare", reqAuth(s.handlePrepareTryOnAvatar))
	mux.Handle("GET /api/tryon/avatars/{id}/image/{variant}", reqAuth(s.handleServeTryOnAvatarImage))
	mux.Handle("POST /api/tryon/render", reqAuth(s.handleRenderTryOn))
	mux.Handle("GET /api/tryon/sessions", reqAuth(s.handleListTryOnSessions))
	mux.Handle("PATCH /api/tryon/sessions/{id}", reqAuth(s.handleUpdateTryOnSession))
	mux.Handle("DELETE /api/tryon/sessions/{id}", reqAuth(s.handleDeleteTryOnSession))
	mux.Handle("GET /api/tryon/sessions/{id}/image", reqAuth(s.handleServeTryOnSessionImage))

	// AI Style Explore & Smart Shopper
	mux.Handle("POST /api/explore/discover", reqAuth(s.handleExploreDiscover))
	mux.Handle("GET /api/explore/recommendations", reqAuth(s.handleListExploreRecs))
	mux.Handle("PATCH /api/explore/recommendations/{id}", reqAuth(s.handleToggleExploreWishlist))
	mux.Handle("DELETE /api/explore/recommendations/{id}", reqAuth(s.handleDeleteExploreRec))
	mux.Handle("GET /api/explore/recommendations/{id}/image", reqAuth(s.handleServeExploreImage))

	// Wardrobe items & images
	mux.Handle("GET /api/items", reqAuth(s.handleListItems))
	mux.Handle("POST /api/items/upload", reqAuth(s.handleUploadItems))
	mux.Handle("GET /api/items/{id}", reqAuth(s.handleGetItem))
	mux.Handle("PATCH /api/items/{id}", reqAuth(s.handleUpdateItem))
	mux.Handle("DELETE /api/items/{id}", reqAuth(s.handleDeleteItem))
	mux.Handle("POST /api/items/{id}/studio-polish", reqAuth(s.handleStudioPolish))
	mux.Handle("POST /api/items/{id}/reanalyze", reqAuth(s.handleReanalyzeItem))
	mux.Handle("GET /api/items/{id}/image/{variant}", reqAuth(s.handleServeItemImage))

	// Stylist preferences & live local weather
	mux.Handle("GET /api/preferences", reqAuth(s.handleGetPreferences))
	mux.Handle("PUT /api/preferences", reqAuth(s.handleSavePreferences))
	mux.Handle("GET /api/weather", reqAuth(s.handleGetWeather))

	// Saved outfits
	mux.Handle("GET /api/outfits", reqAuth(s.handleListOutfits))
	mux.Handle("POST /api/outfits", reqAuth(s.handleCreateOutfit))
	mux.Handle("PATCH /api/outfits/{id}", reqAuth(s.handleUpdateOutfit))
	mux.Handle("DELETE /api/outfits/{id}", reqAuth(s.handleDeleteOutfit))

	// AI Stylist chat threads
	mux.Handle("GET /api/stylist/threads", reqAuth(s.handleListStylistThreads))
	mux.Handle("GET /api/stylist/threads/{id}", reqAuth(s.handleGetStylistThread))
	mux.Handle("DELETE /api/stylist/threads/{id}", reqAuth(s.handleDeleteStylistThread))
	mux.Handle("POST /api/stylist/chat", reqAuth(s.handleStylistChat))

	// AI Smart Packing Lists
	mux.Handle("GET /api/packing/trips", reqAuth(s.handleListPackingTrips))
	mux.Handle("POST /api/packing/trips", reqAuth(s.handleCreatePackingTrip))
	mux.Handle("GET /api/packing/trips/{id}", reqAuth(s.handleGetPackingTrip))
	mux.Handle("PATCH /api/packing/trips/{id}", reqAuth(s.handleUpdatePackingTrip))
	mux.Handle("POST /api/packing/trips/{id}/chat", reqAuth(s.handleRefinePackingTrip))
	mux.Handle("DELETE /api/packing/trips/{id}", reqAuth(s.handleDeletePackingTrip))

	// Ingest Path 1: Zero-Auth Public Google Photos Shared Album URL Importer
	mux.Handle("POST /api/import/shared-album/preview", reqAuth(s.handleSharedAlbumPreview))
	mux.Handle("POST /api/import/shared-album/import", reqAuth(s.handleSharedAlbumImport))

	// Ingest Path 2: Server fallback for PWA Web Share Target POST /share
	mux.HandleFunc("POST /share", s.handleShareTargetFallback(authSvc))
}

func currentUserID(r *http.Request) (string, bool) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok || u == nil || u.ID == "" {
		return "", false
	}
	return u.ID, true
}

// --- Wardrobe Handlers ---

func (s *Service) handleListItems(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	q := r.URL.Query()
	items, err := s.ListItems(r.Context(), uid, ItemFilter{
		Category:       strings.TrimSpace(q.Get("category")),
		GarmentSlot:    strings.TrimSpace(q.Get("garment_slot")),
		Search:         strings.TrimSpace(q.Get("q")),
		FavoriteOnly:   q.Get("favorite") == "true" || q.Get("favorite") == "1",
		ExcludeLaundry: q.Get("exclude_laundry") == "true" || q.Get("exclude_laundry") == "1",
		IncludeArchive: q.Get("include_archived") == "true" || q.Get("include_archived") == "1",
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Service) handleUploadItems(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 120<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	sourceType := strings.TrimSpace(r.FormValue("source_type"))
	if !ValidSourceTypes[sourceType] {
		sourceType = "upload"
	}

	files := r.MultipartForm.File["photos"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		files = r.MultipartForm.File["media"]
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "no image files received")
		return
	}

	created := make([]WardrobeItem, 0, len(files))
	errs := make([]string, 0)

	for _, fh := range files {
		if len(created) >= 24 {
			break
		}
		f, err := fh.Open()
		if err != nil {
			errs = append(errs, fh.Filename+": could not open file")
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxItemUploadBytes))
		_ = f.Close()
		if err != nil {
			errs = append(errs, fh.Filename+": read failed")
			continue
		}
		fallbackTitle := strings.TrimSuffix(filepath.Base(fh.Filename), filepath.Ext(fh.Filename))
		item, err := s.CreateItemFromBytes(r.Context(), uid, raw, sourceType, fh.Filename, fallbackTitle)
		if err != nil {
			errs = append(errs, fh.Filename+": "+err.Error())
			continue
		}
		created = append(created, *item)
	}

	if len(created) == 0 && len(errs) > 0 {
		writeErr(w, http.StatusBadRequest, strings.Join(errs, "; "))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"items":  created,
		"errors": errs,
	})
}

func (s *Service) handleGetItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	item, err := s.GetItem(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Service) handleUpdateItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var patch ItemPatch
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	item, err := s.UpdateItem(r.Context(), uid, r.PathValue("id"), patch)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Service) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteItem(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleStudioPolish(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !s.AI.ImageEnabled() {
		writeErr(w, http.StatusServiceUnavailable, "Studio Polish requires GEMINI_API_KEY")
		return
	}
	item, err := s.StudioPolishItem(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Studio Polish failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Service) handleReanalyzeItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	item, err := s.ReanalyzeItem(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}

func (s *Service) handleServeItemImage(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	item, err := s.GetItem(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	variant := r.PathValue("variant")
	var relPath string
	switch variant {
	case "original":
		relPath = item.OriginalImagePath
	case "cutout":
		relPath = item.CutoutImagePath
		if relPath == "" {
			relPath = item.OriginalImagePath
		}
	case "polished":
		relPath = item.PolishedImagePath
	default:
		http.NotFound(w, r)
		return
	}
	if relPath == "" {
		http.NotFound(w, r)
		return
	}

	data, etag, err := s.Storage.ReadFile(relPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	_, _ = w.Write(data)
}

// --- Preferences & Weather Handlers ---

func (s *Service) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	prefs, err := s.GetPreferences(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": prefs})
}

func (s *Service) handleSavePreferences(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in StylistPreferences
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	prefs, err := s.SavePreferences(r.Context(), uid, in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": prefs})
}

func (s *Service) handleGetWeather(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	loc := strings.TrimSpace(r.URL.Query().Get("location"))
	ws, err := s.FetchUserLiveWeather(r.Context(), uid, loc)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"weather": ws})
}

// --- Outfits Handlers ---

func (s *Service) handleListOutfits(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	outfits, err := s.ListOutfits(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"outfits": outfits})
}

func (s *Service) handleCreateOutfit(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Name           string           `json:"name"`
		Occasion       string           `json:"occasion"`
		Notes          string           `json:"notes"`
		ItemIDs        []string         `json:"item_ids"`
		WeatherContext *WeatherSnapshot `json:"weather_context"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	outfit, err := s.CreateOutfit(r.Context(), uid, req.Name, req.Occasion, req.Notes, req.ItemIDs, req.WeatherContext)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"outfit": outfit})
}

func (s *Service) handleUpdateOutfit(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Name      *string   `json:"name"`
		Occasion  *string   `json:"occasion"`
		Notes     *string   `json:"notes"`
		ItemIDs   *[]string `json:"item_ids"`
		Favorite  *bool     `json:"favorite"`
		WearToday bool      `json:"wear_today"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	outfit, err := s.UpdateOutfit(r.Context(), uid, r.PathValue("id"), req.Name, req.Occasion, req.Notes, req.ItemIDs, req.Favorite, req.WearToday)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "outfit not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"outfit": outfit})
}

func (s *Service) handleDeleteOutfit(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteOutfit(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "outfit not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// --- AI Stylist Handlers ---

func (s *Service) handleListStylistThreads(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	threads, err := s.ListStylistThreads(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": threads})
}

func (s *Service) handleGetStylistThread(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	thread, msgs, err := s.GetStylistThreadMessages(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "thread not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"thread": thread, "messages": msgs})
}

func (s *Service) handleDeleteStylistThread(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteStylistThread(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "thread not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleStylistChat(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		ThreadID string `json:"thread_id"`
		Message  string `json:"message"`
		Model    string `json:"model"`
		Location string `json:"location"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	thread, userMsg, asstMsg, err := s.SendStylistMessage(r.Context(), uid, req.ThreadID, req.Message, req.Model, req.Location)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "thread not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"thread":            thread,
		"user_message":      userMsg,
		"assistant_message": asstMsg,
	})
}

// --- Smart Packing Trip Handlers ---

func (s *Service) handleListPackingTrips(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	trips, err := s.ListPackingTrips(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trips": trips})
}

func (s *Service) handleCreatePackingTrip(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req CreatePackingTripRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	trip, err := s.CreatePackingTrip(r.Context(), uid, req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"trip": trip})
}

func (s *Service) handleGetPackingTrip(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	trip, err := s.GetPackingTrip(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trip": trip})
}

func (s *Service) handleUpdatePackingTrip(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Title        *string        `json:"title"`
		PackingItems *[]PackingItem `json:"packing_items"`
		DayPlans     *[]DayPlan     `json:"day_plans"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	trip, err := s.UpdatePackingTrip(r.Context(), uid, r.PathValue("id"), req.Title, req.PackingItems, req.DayPlans)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trip": trip})
}

func (s *Service) handleRefinePackingTrip(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Message string `json:"message"`
		Model   string `json:"model"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	trip, err := s.RefinePackingTrip(r.Context(), uid, r.PathValue("id"), req.Message, req.Model)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trip": trip})
}

func (s *Service) handleDeletePackingTrip(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeletePackingTrip(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "trip not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// --- Personal Space Tiles Handlers ---

func (s *Service) handleListSpaceTiles(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tiles, err := s.ListSpaceTiles(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tiles": tiles})
}

func (s *Service) handleGetSpaceTile(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tile, err := s.GetSpaceTile(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "tile not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tile": tile})
}

func (s *Service) handleCreateSpaceTile(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in SpaceTileInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	tile, err := s.CreateSpaceTile(r.Context(), uid, in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tile": tile})
}

func (s *Service) handleUpdateSpaceTile(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in SpaceTileInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	tile, err := s.UpdateSpaceTile(r.Context(), uid, r.PathValue("id"), in)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "tile not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tile": tile})
}

func (s *Service) handleDeleteSpaceTile(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteSpaceTile(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "tile not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleUploadSpaceTilePhoto(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	files := r.MultipartForm.File["photo"]
	if len(files) == 0 {
		files = r.MultipartForm.File["photos"]
	}
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "no photo file provided")
		return
	}
	caption := strings.TrimSpace(r.FormValue("title"))
	tileID := r.PathValue("id")

	var updatedTile *SpaceTile
	var lastBlock *SpaceBlock
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(f, maxItemUploadBytes))
		_ = f.Close()
		if err != nil {
			continue
		}
		t, blk, err := s.UploadSpaceTilePhoto(r.Context(), uid, tileID, caption, fh.Filename, raw)
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, "tile not found")
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		updatedTile = t
		lastBlock = blk
	}
	if updatedTile == nil {
		writeErr(w, http.StatusBadRequest, "failed to upload photo")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tile": updatedTile, "block": lastBlock})
}

func (s *Service) handleServeSpacePhoto(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	data, etag, err := s.ReadSpaceTilePhoto(r.Context(), uid, r.PathValue("tileID"), r.PathValue("filename"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveCachedBinary(w, r, data, etag)
}

// --- AI Routines Handlers ---

func (s *Service) handleListRoutines(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	routines, err := s.ListRoutines(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routines": routines})
}

func (s *Service) handleGetRoutine(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	rt, err := s.GetRoutine(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "routine not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routine": rt})
}

func (s *Service) handleCreateRoutine(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in RoutineInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rt, err := s.CreateRoutine(r.Context(), uid, in)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"routine": rt})
}

func (s *Service) handleUpdateRoutine(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in RoutineInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rt, err := s.UpdateRoutine(r.Context(), uid, r.PathValue("id"), in)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "routine not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routine": rt})
}

func (s *Service) handleDeleteRoutine(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteRoutine(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "routine not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleRunRoutine(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	rt, runRec, err := s.RunRoutine(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "routine not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"routine": rt, "run": runRec})
}

func (s *Service) handleListRoutineRuns(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	runs, err := s.ListRoutineRuns(r.Context(), uid, r.PathValue("id"), 20)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

// --- Virtual Try-On Fitting Room Handlers ---

func (s *Service) handleListTryOnAvatars(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	avatars, err := s.ListTryOnAvatars(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"avatars": avatars})
}

func (s *Service) handleUploadTryOnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	files := r.MultipartForm.File["photo"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "no full-body photo provided")
		return
	}
	f, err := files[0].Open()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "could not read uploaded file")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxItemUploadBytes))
	_ = f.Close()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "failed to read image bytes")
		return
	}
	label := strings.TrimSpace(r.FormValue("label"))
	avatar, err := s.CreateTryOnAvatar(r.Context(), uid, label, raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"avatar": avatar})
}

func (s *Service) handleUpdateTryOnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Label         *string `json:"label"`
		ActiveVariant *string `json:"active_variant"`
		IsDefault     *bool   `json:"is_default"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	avatar, err := s.UpdateTryOnAvatar(r.Context(), uid, r.PathValue("id"), req.Label, req.ActiveVariant, req.IsDefault)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "avatar not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"avatar": avatar})
}

func (s *Service) handleDeleteTryOnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteTryOnAvatar(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "avatar not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handlePrepareTryOnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !s.AI.ImageEnabled() {
		writeErr(w, http.StatusServiceUnavailable, "Fitting Room model preparation requires GEMINI_API_KEY")
		return
	}
	var req struct {
		Mode string `json:"mode"` // "full" | "lighting_only"
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)

	avatar, err := s.PrepareTryOnAvatar(r.Context(), uid, r.PathValue("id"), req.Mode)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "avatar not found")
		return
	}
	if errors.Is(err, ErrSafetyFiltered) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code":   "safety_filtered",
			"detail": "Gemini's image safety filter paused on this photo. For the cleanest results, try uploading a full-body photo in fitted neutral athleisure (like a tank top & bike shorts/leggings) — or click 'Lighting & Backdrop Only' mode!",
		})
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Model prep could not finish: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"avatar": avatar})
}

func (s *Service) handleServeTryOnAvatarImage(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	avatar, err := s.GetTryOnAvatar(r.Context(), uid, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var relPath string
	switch r.PathValue("variant") {
	case "prepared":
		relPath = avatar.PreparedImagePath
	case "original":
		relPath = avatar.OriginalImagePath
	default:
		http.NotFound(w, r)
		return
	}
	if relPath == "" {
		http.NotFound(w, r)
		return
	}
	data, etag, err := s.Storage.ReadFile(relPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveCachedBinary(w, r, data, etag)
}

func (s *Service) handleRenderTryOn(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !s.AI.ImageEnabled() {
		writeErr(w, http.StatusServiceUnavailable, "Virtual Try-On requires GEMINI_API_KEY")
		return
	}
	var req RenderTryOnRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	sess, err := s.RenderTryOn(r.Context(), uid, req)
	if errors.Is(err, ErrSafetyFiltered) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"code":   "safety_filtered",
			"detail": "Gemini's image safety filter declined this specific try-on combination. Try selecting outerwear/tops/bottoms together or using a fitted neutral athleisure avatar photo.",
		})
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Virtual Try-On failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"session": sess})
}

func (s *Service) handleListTryOnSessions(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sessions, err := s.ListTryOnSessions(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Service) handleUpdateTryOnSession(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Name     *string `json:"name"`
		Notes    *string `json:"notes"`
		Favorite *bool   `json:"favorite"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	sess, err := s.UpdateTryOnSession(r.Context(), uid, r.PathValue("id"), req.Name, req.Notes, req.Favorite)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "try-on session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (s *Service) handleDeleteTryOnSession(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteTryOnSession(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "try-on session not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleServeTryOnSessionImage(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sess, err := s.GetTryOnSession(r.Context(), uid, r.PathValue("id"))
	if err != nil || sess.ResultImagePath == "" {
		http.NotFound(w, r)
		return
	}
	data, etag, err := s.Storage.ReadFile(sess.ResultImagePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveCachedBinary(w, r, data, etag)
}

// --- AI Style Explore & Smart Shopper Handlers ---

func (s *Service) handleExploreDiscover(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if !s.AI.Enabled() {
		writeErr(w, http.StatusServiceUnavailable, "AI Style Explore requires AI provider configuration")
		return
	}
	var req ExploreDiscoverRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	profile, recs, model, err := s.DiscoverExplore(r.Context(), uid, req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Style Explore failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"style_profile":   profile,
		"recommendations": recs,
		"model":           model,
	})
}

func (s *Service) handleListExploreRecs(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	wishlistOnly := r.URL.Query().Get("wishlist") == "true" || r.URL.Query().Get("wishlist") == "1"
	recs, err := s.ListExploreRecommendations(r.Context(), uid, wishlistOnly, 80)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recommendations": recs})
}

func (s *Service) handleToggleExploreWishlist(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		SavedWishlist *bool `json:"saved_wishlist"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	rec, err := s.ToggleExploreWishlist(r.Context(), uid, r.PathValue("id"), req.SavedWishlist)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "recommendation not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recommendation": rec})
}

func (s *Service) handleDeleteExploreRec(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	err := s.DeleteExploreRecommendation(r.Context(), uid, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "recommendation not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Service) handleServeExploreImage(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	rec, err := s.GetExploreRecommendation(r.Context(), uid, r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if rec.CachedImagePath == "" {
		http.NotFound(w, r)
		return
	}
	data, etag, err := s.Storage.ReadFile(rec.CachedImagePath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	serveCachedBinary(w, r, data, etag)
}

func serveCachedBinary(w http.ResponseWriter, r *http.Request, data []byte, etag string) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(data))
	_, _ = w.Write(data)
}

// --- Ingest Handlers: Zero-Auth Shared Album & Share Target ---

func (s *Service) handleSharedAlbumPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	photos, err := PreviewSharedAlbum(r.Context(), req.URL)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"photos": photos})
}

func (s *Service) handleSharedAlbumImport(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		URLs []string `json:"urls"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.URLs) == 0 {
		writeErr(w, http.StatusBadRequest, "no photo URLs selected")
		return
	}
	created := make([]WardrobeItem, 0, len(req.URLs))
	errs := make([]string, 0)
	for _, rawURL := range req.URLs {
		if len(created) >= 24 {
			break
		}
		raw, err := DownloadGooglePhoto(r.Context(), rawURL, 1600)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		it, err := s.CreateItemFromBytes(r.Context(), uid, raw, "shared_album", StablePhotoKey(rawURL), "")
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		created = append(created, *it)
	}
	if len(created) == 0 && len(errs) > 0 {
		writeErr(w, http.StatusBadRequest, strings.Join(errs, "; "))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": created, "errors": errs})
}

// handleShareTargetFallback accepts direct PWA Web Share Target POST /share when service worker hasn't intercepted it.
func (s *Service) handleShareTargetFallback(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := authSvc.AuthenticateRequest(r)
		if err != nil || user == nil {
			http.Redirect(w, r, "/import", http.StatusSeeOther)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 80<<20)
		if err := r.ParseMultipartForm(24 << 20); err == nil && r.MultipartForm != nil {
			files := r.MultipartForm.File["photos"]
			if len(files) == 0 {
				files = r.MultipartForm.File["media"]
			}
			imported := 0
			for _, fh := range files {
				if imported >= 12 {
					break
				}
				f, openErr := fh.Open()
				if openErr != nil {
					continue
				}
				raw, readErr := io.ReadAll(io.LimitReader(f, maxItemUploadBytes))
				_ = f.Close()
				if readErr != nil {
					continue
				}
				if _, cErr := s.CreateItemFromBytes(r.Context(), user.ID, raw, "share", fh.Filename, ""); cErr == nil {
					imported++
				}
			}
			if imported > 0 {
				http.Redirect(w, r, "/?shared_imported=1", http.StatusSeeOther)
				return
			}
		}
		http.Redirect(w, r, "/import", http.StatusSeeOther)
	}
}

// --- JSON Helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"detail": msg})
}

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
			"app_slug":                 s.Cfg.AppSlug,
			"app_name":                 s.Cfg.AppName,
			"public_origin":            s.Cfg.PublicOrigin,
			"version":                  s.Opts.AppCommit,
			"google_enabled":           authSvc.GoogleEnabled(),
			"dev_login_enabled":        s.Cfg.DevLogin,
			"ai_enabled":               s.Opts.AIEnabled(),
			"ai_model":                 s.Opts.GeminiModel,
			"image_model":              s.Opts.GeminiImageModel,
			"google_photos_configured": s.Picker.Configured(),
		})
	}
	mux.HandleFunc("GET /api/meta", metaHandler)
	mux.HandleFunc("GET /api/capabilities", metaHandler)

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

	// Ingest Path 1: Google Photos Picker API
	mux.Handle("GET /api/import/google-photos/status", reqAuth(s.handleGooglePhotosStatus))
	mux.Handle("GET /api/import/google-photos/oauth/start", reqAuth(s.handleGooglePhotosOAuthStart))
	mux.Handle("GET /api/import/google-photos/oauth/callback", reqAuth(s.handleGooglePhotosOAuthCallback))
	mux.Handle("POST /api/import/google-photos/session", reqAuth(s.handleCreatePickerSession))
	mux.Handle("GET /api/import/google-photos/session/{id}", reqAuth(s.handleGetPickerSession))
	mux.Handle("POST /api/import/google-photos/session/{id}/import", reqAuth(s.handleImportPickerSession))

	// Ingest Path 2: Public Shared Album URL Importer
	mux.Handle("POST /api/import/shared-album/preview", reqAuth(s.handleSharedAlbumPreview))
	mux.Handle("POST /api/import/shared-album/import", reqAuth(s.handleSharedAlbumImport))

	// Ingest Path 3: Server fallback for PWA Web Share Target POST /share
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
	if !s.AI.Enabled() {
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

// --- Ingest Handlers: Google Photos Picker, Shared Album, Share Target ---

func (s *Service) handleGooglePhotosStatus(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":   s.Picker.Configured(),
		"connected":    s.Picker.HasActiveToken(uid),
		"redirect_uri": s.Picker.RedirectURI(),
	})
}

func (s *Service) handleGooglePhotosOAuthStart(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		http.Redirect(w, r, "/import?gphotos_error=sign_in_required", http.StatusSeeOther)
		return
	}
	authURL, err := s.Picker.BuildAuthURL(uid)
	if err != nil {
		http.Redirect(w, r, "/import?gphotos_error="+err.Error(), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Service) handleGooglePhotosOAuthCallback(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		http.Redirect(w, r, "/import?gphotos_error=sign_in_required", http.StatusSeeOther)
		return
	}
	if errCode := r.URL.Query().Get("error"); errCode != "" {
		http.Redirect(w, r, "/import?gphotos_error="+errCode, http.StatusSeeOther)
		return
	}
	state := r.URL.Query().Get("state")
	code := r.URL.Query().Get("code")
	if err := s.Picker.CompleteOAuth(r.Context(), uid, state, code); err != nil {
		http.Redirect(w, r, "/import?gphotos_error=connect_failed", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/import?gphotos=connected", http.StatusSeeOther)
}

func (s *Service) handleCreatePickerSession(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sess, err := s.Picker.CreateSession(r.Context(), uid)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"session": sess})
}

func (s *Service) handleGetPickerSession(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sess, items, err := s.Picker.GetSession(r.Context(), uid, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"session": sess,
		"items":   items,
	})
}

func (s *Service) handleImportPickerSession(w http.ResponseWriter, r *http.Request) {
	uid, ok := currentUserID(r)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	tok, okTok := s.Picker.getToken(uid)
	if !okTok {
		writeErr(w, http.StatusUnauthorized, "Google Photos session expired; please reconnect")
		return
	}
	var req struct {
		Items []PickerMediaItem `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if len(req.Items) == 0 {
		writeErr(w, http.StatusBadRequest, "no photos selected")
		return
	}
	created := make([]WardrobeItem, 0, len(req.Items))
	errs := make([]string, 0)
	for _, pi := range req.Items {
		if len(created) >= 24 {
			break
		}
		raw, err := DownloadGooglePhoto(r.Context(), pi.BaseURL+"=d", tok)
		if err != nil {
			errs = append(errs, pi.ID+": "+err.Error())
			continue
		}
		it, err := s.CreateItemFromBytes(r.Context(), uid, raw, "google_photos", pi.ID, pi.Filename)
		if err != nil {
			errs = append(errs, pi.ID+": "+err.Error())
			continue
		}
		created = append(created, *it)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": created, "errors": errs})
}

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
		raw, err := DownloadGooglePhoto(r.Context(), rawURL, "")
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		it, err := s.CreateItemFromBytes(r.Context(), uid, raw, "shared_album", rawURL, "")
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

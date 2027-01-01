package domain

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	googlePhotosPickerScope  = "https://www.googleapis.com/auth/photospicker.mediaitems.readonly"
	googlePhotosPickerAPI    = "https://photospicker.googleapis.com/v1"
	googleOAuthTokenEndpoint = "https://oauth2.googleapis.com/token"
	googleOAuthAuthEndpoint  = "https://accounts.google.com/o/oauth2/v2/auth"
)

var (
	allowedSharedAlbumHosts = map[string]bool{
		"photos.app.goo.gl": true,
		"photos.google.com": true,
	}
	allowedPhotoImageHosts = map[string]bool{
		"lh3.googleusercontent.com": true,
		"lh4.googleusercontent.com": true,
		"lh5.googleusercontent.com": true,
		"lh6.googleusercontent.com": true,
	}
	lh3PhotoRegex = regexp.MustCompile(`https://lh[3-6]\.googleusercontent\.com/(?:pw/[A-Za-z0-9_-]{30,}|[A-Za-z0-9_-]{50,})`)
)

// SharedAlbumPhoto represents a discovered photo candidate from a public Google Photos shared album.
type SharedAlbumPhoto struct {
	ID         string `json:"id"`
	BaseURL    string `json:"base_url"`
	PreviewURL string `json:"preview_url"`
}

// ValidateSharedAlbumURL strictly enforces HTTPS and Google Photos shared album hostnames (SSRF guard).
func ValidateSharedAlbumURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid shared album URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("shared album URL must use https")
	}
	host := strings.ToLower(u.Hostname())
	if !allowedSharedAlbumHosts[host] {
		return nil, errors.New("only photos.app.goo.gl and photos.google.com shared album links are allowed")
	}
	if u.Port() != "" && u.Port() != "443" {
		return nil, errors.New("non-standard port is not allowed")
	}
	return u, nil
}

// ValidateGooglePhotoDownloadURL strictly allows HTTPS lh3..lh6.googleusercontent.com URLs only.
func ValidateGooglePhotoDownloadURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid photo URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("photo URL must use https")
	}
	host := strings.ToLower(u.Hostname())
	if !allowedPhotoImageHosts[host] {
		return nil, errors.New("photo URL must belong to Google Photos CDN (googleusercontent.com)")
	}
	if u.Port() != "" && u.Port() != "443" {
		return nil, errors.New("non-standard port is not allowed")
	}
	return u, nil
}

// PreviewSharedAlbum fetches a public Google Photos shared album page (with strict SSRF redirect guard)
// and extracts unique photo URLs so the user can preview and select items to import.
func PreviewSharedAlbum(ctx context.Context, rawURL string) ([]SharedAlbumPhoto, error) {
	parsed, err := ValidateSharedAlbumURL(rawURL)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			if _, err := ValidateSharedAlbumURL(req.URL.String()); err != nil {
				return fmt.Errorf("blocked redirect to disallowed host: %w", err)
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ClosetPWA/1.0)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch shared album: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("shared album returned HTTP %d (make sure link sharing is enabled)", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}

	return ExtractSharedAlbumPhotos(string(body)), nil
}

// ExtractSharedAlbumPhotos pulls unique Google Photos image base URLs from shared album HTML.
func ExtractSharedAlbumPhotos(html string) []SharedAlbumPhoto {
	matches := lh3PhotoRegex.FindAllString(html, -1)
	seen := make(map[string]bool)
	out := make([]SharedAlbumPhoto, 0, len(matches))
	for _, m := range matches {
		// Normalize base URL (strip any size suffix)
		base := m
		if idx := strings.Index(base, "="); idx > 0 {
			base = base[:idx]
		}
		if seen[base] {
			continue
		}
		// Skip tiny Google account profile icons (/a/ or /a-/)
		if strings.Contains(base, "/a/") || strings.Contains(base, "/a-/") {
			continue
		}
		seen[base] = true
		id := fmt.Sprintf("p%d", len(out)+1)
		out = append(out, SharedAlbumPhoto{
			ID:         id,
			BaseURL:    base,
			PreviewURL: base + "=w480-h480-c",
		})
		if len(out) >= 120 {
			break
		}
	}
	return out
}

// DownloadGooglePhoto safely downloads a validated Google Photos CDN image (max 20 MiB).
func DownloadGooglePhoto(ctx context.Context, baseURL string, bearerToken string) ([]byte, error) {
	u, err := ValidateGooglePhotoDownloadURL(baseURL)
	if err != nil {
		return nil, err
	}
	downloadURL := u.String()
	if !strings.Contains(downloadURL, "=") {
		downloadURL += "=w1600"
	}

	client := &http.Client{
		Timeout: 25 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			host := strings.ToLower(req.URL.Hostname())
			if !strings.EqualFold(req.URL.Scheme, "https") || (!allowedPhotoImageHosts[host] && !strings.HasSuffix(host, ".googleusercontent.com")) {
				return errors.New("blocked redirect outside googleusercontent.com")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, err
	}
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download photo returned HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20))
}

// --- Google Photos Picker API (incremental OAuth2 + official sessions API) ---

type pickerToken struct {
	AccessToken string
	ExpiresAt   time.Time
}

type pickerOAuthState struct {
	UserID    string
	ExpiresAt time.Time
}

// PhotosPickerManager tracks incremental Google Photos Picker OAuth tokens & CSRF states in memory.
type PhotosPickerManager struct {
	mu           sync.RWMutex
	tokens       map[string]pickerToken
	oauthStates  map[string]pickerOAuthState
	clientID     string
	clientSecret string
	publicOrigin string
	httpClient   *http.Client
}

// NewPhotosPickerManager creates a Google Photos Picker manager.
func NewPhotosPickerManager(clientID, clientSecret, publicOrigin string) *PhotosPickerManager {
	return &PhotosPickerManager{
		tokens:       make(map[string]pickerToken),
		oauthStates:  make(map[string]pickerOAuthState),
		clientID:     strings.TrimSpace(clientID),
		clientSecret: strings.TrimSpace(clientSecret),
		publicOrigin: strings.TrimRight(strings.TrimSpace(publicOrigin), "/"),
		httpClient:   &http.Client{Timeout: 15 * time.Second},
	}
}

// Configured reports whether Google OAuth credentials are available.
func (m *PhotosPickerManager) Configured() bool {
	return m != nil && m.clientID != "" && m.clientSecret != "" && m.publicOrigin != ""
}

// RedirectURI returns the incremental OAuth callback URI for Google Photos Picker.
func (m *PhotosPickerManager) RedirectURI() string {
	return m.publicOrigin + "/api/import/google-photos/oauth/callback"
}

// HasActiveToken reports whether userID currently has an unexpired Photos Picker access token.
func (m *PhotosPickerManager) HasActiveToken(userID string) bool {
	_, ok := m.getToken(userID)
	return ok
}

func (m *PhotosPickerManager) getToken(userID string) (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tokens[userID]
	if !ok || t.AccessToken == "" || time.Now().After(t.ExpiresAt) {
		return "", false
	}
	return t.AccessToken, true
}

// BuildAuthURL generates a Google OAuth2 authorization URL scoped strictly to Photos Picker readonly.
func (m *PhotosPickerManager) BuildAuthURL(userID string) (string, error) {
	if !m.Configured() {
		return "", errors.New("google OAuth is not configured on this server")
	}
	var rb [16]byte
	if _, err := rand.Read(rb[:]); err != nil {
		return "", err
	}
	state := hex.EncodeToString(rb[:])

	m.mu.Lock()
	m.oauthStates[state] = pickerOAuthState{UserID: userID, ExpiresAt: time.Now().Add(10 * time.Minute)}
	m.mu.Unlock()

	q := url.Values{}
	q.Set("client_id", m.clientID)
	q.Set("redirect_uri", m.RedirectURI())
	q.Set("response_type", "code")
	q.Set("scope", googlePhotosPickerScope)
	q.Set("state", state)
	q.Set("access_type", "online")
	q.Set("include_granted_scopes", "true")
	q.Set("prompt", "consent")
	return googleOAuthAuthEndpoint + "?" + q.Encode(), nil
}

// CompleteOAuth validates state and exchanges code for a short-lived Google Photos Picker access token.
func (m *PhotosPickerManager) CompleteOAuth(ctx context.Context, expectedUserID, state, code string) error {
	m.mu.Lock()
	st, ok := m.oauthStates[state]
	delete(m.oauthStates, state)
	m.mu.Unlock()
	if !ok || time.Now().After(st.ExpiresAt) || st.UserID != expectedUserID {
		return errors.New("invalid or expired Google Photos connect state")
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", m.clientID)
	form.Set("client_secret", m.clientSecret)
	form.Set("redirect_uri", m.RedirectURI())
	form.Set("grant_type", "authorization_code")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleOAuthTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("google token exchange failed (HTTP %d)", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.AccessToken == "" {
		return errors.New("google returned invalid access token")
	}
	ttl := time.Duration(tok.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 50 * time.Minute
	}
	m.mu.Lock()
	m.tokens[expectedUserID] = pickerToken{
		AccessToken: tok.AccessToken,
		ExpiresAt:   time.Now().Add(ttl - time.Minute),
	}
	m.mu.Unlock()
	return nil
}

// PickerSession mirrors Google Photos Picker v1 Session resource.
type PickerSession struct {
	ID            string         `json:"id"`
	PickerURI     string         `json:"pickerUri"`
	MediaItemsSet bool           `json:"mediaItemsSet"`
	ExpireTime    string         `json:"expireTime,omitempty"`
	PollingConfig map[string]any `json:"pollingConfig,omitempty"`
}

// PickerMediaItem represents a selected photo returned by Google Photos Picker API.
type PickerMediaItem struct {
	ID         string `json:"id"`
	BaseURL    string `json:"base_url"`
	PreviewURL string `json:"preview_url"`
	Filename   string `json:"filename"`
	MimeType   string `json:"mime_type"`
}

// CreateSession calls POST https://photospicker.googleapis.com/v1/sessions.
func (m *PhotosPickerManager) CreateSession(ctx context.Context, userID string) (*PickerSession, error) {
	token, ok := m.getToken(userID)
	if !ok {
		return nil, errors.New("google photos not connected; click Connect Google Photos first")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googlePhotosPickerAPI+"/sessions", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google photos picker returned HTTP %d (verify Photos Picker API is enabled in Google Cloud)", resp.StatusCode)
	}
	var sess PickerSession
	if err := json.Unmarshal(body, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

// GetSession polls GET https://photospicker.googleapis.com/v1/sessions/{id} and lists items if ready.
func (m *PhotosPickerManager) GetSession(ctx context.Context, userID, sessionID string) (*PickerSession, []PickerMediaItem, error) {
	token, ok := m.getToken(userID)
	if !ok {
		return nil, nil, errors.New("google photos session token expired; reconnect Google Photos")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googlePhotosPickerAPI+"/sessions/"+url.PathEscape(sessionID), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("picker session status HTTP %d", resp.StatusCode)
	}
	var sess PickerSession
	if err := json.Unmarshal(body, &sess); err != nil {
		return nil, nil, err
	}

	var items []PickerMediaItem
	if sess.MediaItemsSet {
		items, err = m.listSessionMediaItems(ctx, token, sessionID)
		if err != nil {
			return &sess, nil, err
		}
	}
	return &sess, items, nil
}

func (m *PhotosPickerManager) listSessionMediaItems(ctx context.Context, token, sessionID string) ([]PickerMediaItem, error) {
	u := googlePhotosPickerAPI + "/mediaItems?sessionId=" + url.QueryEscape(sessionID) + "&pageSize=50"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("picker mediaItems HTTP %d", resp.StatusCode)
	}
	var payload struct {
		MediaItems []struct {
			ID        string `json:"id"`
			MediaFile struct {
				BaseURL  string `json:"baseUrl"`
				MimeType string `json:"mimeType"`
				Filename string `json:"filename"`
			} `json:"mediaFile"`
		} `json:"mediaItems"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	out := make([]PickerMediaItem, 0, len(payload.MediaItems))
	for _, mi := range payload.MediaItems {
		if mi.MediaFile.BaseURL == "" {
			continue
		}
		if mi.MediaFile.MimeType != "" && !strings.HasPrefix(mi.MediaFile.MimeType, "image/") {
			continue
		}
		out = append(out, PickerMediaItem{
			ID:         mi.ID,
			BaseURL:    mi.MediaFile.BaseURL,
			PreviewURL: mi.MediaFile.BaseURL + "=w480-h480-c",
			Filename:   mi.MediaFile.Filename,
			MimeType:   mi.MediaFile.MimeType,
		})
	}
	return out, nil
}

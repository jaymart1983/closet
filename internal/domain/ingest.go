package domain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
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
	StableKey  string `json:"stable_key"`
}

// ComputeContentHash returns a hex SHA-256 digest of raw image bytes for deduplication & diff syncing.
func ComputeContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// StablePhotoKey returns a normalized deduplication key for a Google Photos CDN URL.
func StablePhotoKey(baseURL string) string {
	u := strings.TrimSpace(baseURL)
	if idx := strings.Index(u, "="); idx > 0 {
		u = u[:idx]
	}
	return u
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
// and extracts unique photo URLs so users or AI Routines can preview and sync items.
func PreviewSharedAlbum(ctx context.Context, rawURL string) ([]SharedAlbumPhoto, error) {
	parsed, err := ValidateSharedAlbumURL(rawURL)
	if err != nil {
		return nil, err
	}

	client := &http.Client{
		Timeout: 18 * time.Second,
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
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch shared album: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("shared album returned HTTP %d (make sure link sharing is enabled)", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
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
		base := StablePhotoKey(m)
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
			StableKey:  base,
		})
		if len(out) >= 160 {
			break
		}
	}
	return out
}

// DownloadGooglePhoto safely downloads a validated Google Photos CDN image (max 20 MiB).
func DownloadGooglePhoto(ctx context.Context, baseURL string, maxWidth int) ([]byte, error) {
	u, err := ValidateGooglePhotoDownloadURL(baseURL)
	if err != nil {
		return nil, err
	}
	if maxWidth <= 0 {
		maxWidth = 1600
	}
	downloadURL := u.String()
	if !strings.Contains(downloadURL, "=") {
		downloadURL += fmt.Sprintf("=w%d", maxWidth)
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

// ValidatePublicImageURL validates an external HTTPS image URL and rejects private/loopback/link-local hosts.
func ValidatePublicImageURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, errors.New("invalid URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("image URL must use https")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".ts.net") {
		return nil, errors.New("disallowed host")
	}
	if u.Port() != "" && u.Port() != "443" {
		return nil, errors.New("non-standard port blocked")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedIP(ip) {
			return nil, errors.New("private IP blocked")
		}
		return u, nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("could not resolve host")
	}
	for _, ipa := range ips {
		if isBlockedIP(ipa.IP) {
			return nil, errors.New("host resolves to private/restricted IP")
		}
	}
	return u, nil
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// DownloadPublicImage safely fetches a public retailer/product image (SSRF-guarded, image MIME verified, max 8 MiB).
func DownloadPublicImage(ctx context.Context, rawURL string) ([]byte, string, error) {
	u, err := ValidatePublicImageURL(ctx, rawURL)
	if err != nil {
		return nil, "", err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			_, err := ValidatePublicImageURL(req.Context(), req.URL.String())
			return err
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ClosetPWA/2.0)")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("image fetch HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil || len(raw) < 256 {
		return nil, "", errors.New("empty or truncated image")
	}
	mime := http.DetectContentType(raw)
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
		return raw, mime, nil
	default:
		return nil, "", fmt.Errorf("non-image content type: %s", mime)
	}
}

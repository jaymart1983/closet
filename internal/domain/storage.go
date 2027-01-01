package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Storage manages wardrobe, personal space, try-on, and explore images safely rooted under CLOSET_DATA_DIR.
type Storage struct {
	root string
}

// NewStorage ensures the root directory exists and returns a Storage handle.
func NewStorage(root string) (*Storage, error) {
	abs, err := filepath.Abs(strings.TrimSpace(root))
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create storage root %q: %w", abs, err)
	}
	return &Storage{root: abs}, nil
}

// Root returns the absolute storage directory path.
func (s *Storage) Root() string {
	return s.root
}

func sanitizeSegment(seg string) (string, error) {
	seg = strings.TrimSpace(seg)
	if seg == "" || seg == "." || seg == ".." || strings.ContainsAny(seg, `/\`) {
		return "", errors.New("invalid path segment")
	}
	return seg, nil
}

// SaveItemFile writes bytes under <root>/<userID>/<itemID>/<filename> and returns the relative path.
func (s *Storage) SaveItemFile(userID, itemID, filename string, data []byte) (string, error) {
	return s.saveSegments([]string{userID, itemID, filename}, data)
}

// SaveScopedFile writes bytes under <root>/<userID>/<namespace>/<entityID>/<filename>
// (or <root>/<userID>/<namespace>/<filename> if entityID is empty) and returns the relative path.
func (s *Storage) SaveScopedFile(userID, namespace, entityID, filename string, data []byte) (string, error) {
	segs := []string{userID, namespace}
	if strings.TrimSpace(entityID) != "" {
		segs = append(segs, entityID)
	}
	segs = append(segs, filename)
	return s.saveSegments(segs, data)
}

func (s *Storage) saveSegments(rawSegs []string, data []byte) (string, error) {
	clean := make([]string, 0, len(rawSegs))
	for _, seg := range rawSegs {
		c, err := sanitizeSegment(seg)
		if err != nil {
			return "", err
		}
		clean = append(clean, c)
	}
	rel := filepath.Join(clean...)
	full, err := s.Resolve(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", fmt.Errorf("mkdir storage dir: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return "", fmt.Errorf("write storage file: %w", err)
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("commit storage file: %w", err)
	}
	return filepath.ToSlash(rel), nil
}

// Resolve converts a relative storage path into a validated absolute path inside root.
func (s *Storage) Resolve(relPath string) (string, error) {
	rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if rel == "" || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("invalid relative path")
	}
	full := filepath.Join(s.root, rel)
	prefix := s.root + string(os.PathSeparator)
	if !strings.HasPrefix(full, prefix) {
		return "", errors.New("path escapes storage root")
	}
	return full, nil
}

// ReadFile reads a stored file by relative path and computes a weak ETag.
func (s *Storage) ReadFile(relPath string) ([]byte, string, error) {
	full, err := s.Resolve(relPath)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	return data, etag, nil
}

// DeleteFile removes a single stored file by relative path.
func (s *Storage) DeleteFile(relPath string) error {
	if strings.TrimSpace(relPath) == "" {
		return nil
	}
	full, err := s.Resolve(relPath)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeleteItemDir removes all stored images for a user's wardrobe item.
func (s *Storage) DeleteItemDir(userID, itemID string) error {
	uSeg, err := sanitizeSegment(userID)
	if err != nil {
		return err
	}
	iSeg, err := sanitizeSegment(itemID)
	if err != nil {
		return err
	}
	full, err := s.Resolve(filepath.Join(uSeg, iSeg))
	if err != nil {
		return err
	}
	return os.RemoveAll(full)
}

// DeleteScopedDir removes <root>/<userID>/<namespace>/<entityID>.
func (s *Storage) DeleteScopedDir(userID, namespace, entityID string) error {
	uSeg, err := sanitizeSegment(userID)
	if err != nil {
		return err
	}
	nSeg, err := sanitizeSegment(namespace)
	if err != nil {
		return err
	}
	eSeg, err := sanitizeSegment(entityID)
	if err != nil {
		return err
	}
	full, err := s.Resolve(filepath.Join(uSeg, nSeg, eSeg))
	if err != nil {
		return err
	}
	return os.RemoveAll(full)
}

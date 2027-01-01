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

// Storage manages wardrobe item images safely rooted under CLOSET_DATA_DIR.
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
	uSeg, err := sanitizeSegment(userID)
	if err != nil {
		return "", err
	}
	iSeg, err := sanitizeSegment(itemID)
	if err != nil {
		return "", err
	}
	fSeg, err := sanitizeSegment(filename)
	if err != nil {
		return "", err
	}
	rel := filepath.Join(uSeg, iSeg, fSeg)
	full, err := s.Resolve(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", fmt.Errorf("mkdir item dir: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return "", fmt.Errorf("write item file: %w", err)
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("commit item file: %w", err)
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

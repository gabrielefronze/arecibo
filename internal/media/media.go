package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/gabrielegaetanofronze/arecibo/internal/connector"
	"github.com/gabrielegaetanofronze/arecibo/internal/store"
	"github.com/google/uuid"
)

// MaxBytes is the v1 cap for downloaded and uploaded media.
const MaxBytes = 25 << 20

// Store writes media bytes to disk and records them in SQLite.
type Store struct {
	db  *store.Store
	dir string
}

func New(st *store.Store, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{db: st, dir: dir}, nil
}

func (s *Store) Dir() string { return s.dir }

// Save persists data and returns an attachment pointing at /api/media/{id}.
func (s *Store) Save(ctx context.Context, accountID, filename, mime, kind string, data []byte) (connector.Attachment, error) {
	if s == nil {
		return connector.Attachment{}, fmt.Errorf("media store is not configured")
	}
	if len(data) == 0 {
		return connector.Attachment{}, fmt.Errorf("empty media")
	}
	if len(data) > MaxBytes {
		return connector.Attachment{}, fmt.Errorf("media exceeds %d byte limit", MaxBytes)
	}
	id := uuid.NewString()
	path := filepath.Join(s.dir, id)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return connector.Attachment{}, err
	}
	filename = sanitizeFilename(filename)
	if mime == "" {
		mime = "application/octet-stream"
	}
	if kind == "" {
		kind = KindFromMIME(mime, filename)
	}
	if err := s.db.InsertMediaFile(ctx, store.MediaFile{
		ID: id, AccountID: accountID, Path: path, MIME: mime, Filename: filename, Size: int64(len(data)),
	}); err != nil {
		_ = os.Remove(path)
		return connector.Attachment{}, err
	}
	return connector.Attachment{
		Kind:     kind,
		MIME:     mime,
		URL:      "/api/media/" + id,
		Filename: filename,
		Size:     int64(len(data)),
	}, nil
}

// Open returns metadata and an opened file for serving. The caller must close the file.
func (s *Store) Open(ctx context.Context, id string) (store.MediaFile, *os.File, error) {
	if _, err := uuid.Parse(id); err != nil {
		return store.MediaFile{}, nil, fmt.Errorf("invalid media id")
	}
	meta, err := s.db.GetMediaFile(ctx, id)
	if err != nil {
		return store.MediaFile{}, nil, err
	}
	clean := filepath.Clean(meta.Path)
	rel, err := filepath.Rel(s.dir, clean)
	if err != nil || strings.HasPrefix(rel, "..") {
		return store.MediaFile{}, nil, fmt.Errorf("invalid media path")
	}
	f, err := os.Open(clean)
	if err != nil {
		return store.MediaFile{}, nil, err
	}
	return meta, f, nil
}

func KindFromMIME(mime, filename string) string {
	m := strings.ToLower(mime)
	switch {
	case strings.HasPrefix(m, "image/"):
		return "image"
	case strings.HasPrefix(m, "video/"):
		return "video"
	case strings.HasPrefix(m, "audio/"):
		return "audio"
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp":
		return "image"
	case ".mp4", ".webm", ".mov", ".mkv":
		return "video"
	case ".mp3", ".ogg", ".wav", ".m4a", ".aac", ".opus":
		return "audio"
	}
	return "file"
}

func PreviewLabel(kind string) string {
	switch kind {
	case "image":
		return "Photo"
	case "video":
		return "Video"
	case "audio":
		return "Audio"
	case "sticker":
		return "Sticker"
	default:
		return "File"
	}
}

func sanitizeFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "." || name == string(filepath.Separator) || name == "" {
		return "file"
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if out == "" {
		return "file"
	}
	return out
}

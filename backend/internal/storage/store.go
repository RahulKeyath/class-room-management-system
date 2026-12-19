// Package storage keeps the bytes of uploaded files, apart from the database
// (which holds only their metadata, in file_objects), and decides which
// uploads are accepted and how they are served back.
//
//   - Store is where bytes live: LocalStore, a directory every access is
//     confined to by os.Root, so no key can reach a file outside it; or
//     MemoryStore, for tests.
//   - Inspect checks an upload before it is kept: a sanitized file name, an
//     extension on the allow-list, and content whose leading bytes match it
//     (never the client's Content-Type). HTML, SVG, scripts and executables
//     are refused whatever they are called.
//   - ServeDownload sends a file back as an attachment the browser will
//     neither sniff nor render.
//
// Keys are made by NewKey from the institution and random bytes; a client's
// file name never becomes part of one.
package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	// ErrNotFound is returned for a key nothing is stored under.
	ErrNotFound = errors.New("storage: object not found")
	// ErrInvalidKey is returned for a key that is not a relative path of
	// plain segments (see ValidKey).
	ErrInvalidKey = errors.New("storage: invalid key")
	// ErrUnavailable is returned by every call of a store that could not be opened.
	ErrUnavailable = errors.New("storage: unavailable")
)

// Store keeps blobs under keys.
type Store interface {
	// Put stores everything r yields under key, returning how many bytes
	// were written and their SHA-256 (lowercase hex). The caller bounds r.
	// Nothing is left behind under key when it fails.
	Put(ctx context.Context, key string, r io.Reader) (written int64, sha256Hex string, err error)
	// Open reads the blob stored under key (ErrNotFound if none).
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes the blob under key; deleting a missing one is not an error.
	Delete(ctx context.Context, key string) error
}

// maxKeyLen is file_objects.storage_key's length.
const maxKeyLen = 255

// ValidKey reports whether key is a relative path of plain segments
// ([A-Za-z0-9_-], dots inside a segment only), at most 255 bytes: never
// absolute, never "." or "..", never empty segments.
func ValidKey(key string) bool {
	if key == "" || len(key) > maxKeyLen {
		return false
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg[0] == '.' || seg[len(seg)-1] == '.' {
			return false
		}
		for _, c := range seg {
			switch {
			case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-', c == '.':
			default:
				return false
			}
		}
	}
	return true
}

// NewKey is a fresh key for a file of an institution:
// "<institution>/<shard>/<32 hex digits>", where the shard is the first two
// digits, so no directory grows past 256 entries per institution level.
func NewKey(institutionID int32) (string, error) {
	if institutionID <= 0 {
		return "", fmt.Errorf("%w: institution %d", ErrInvalidKey, institutionID)
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("storage: failed to make a key: %w", err)
	}
	id := hex.EncodeToString(b[:])
	return fmt.Sprintf("%d/%s/%s", institutionID, id[:2], id), nil
}

// ctxReader stops reading once its context is done, so an abandoned upload
// does not keep writing.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// unavailable is a store that could not be opened: every call fails.
type unavailable struct{ err error }

// Unavailable is a store whose every call fails with ErrUnavailable (and
// err): what the API serves files with when its directory cannot be opened,
// so uploads fail closed instead of landing somewhere else.
func Unavailable(err error) Store { return unavailable{err: err} }

func (u unavailable) fail() error { return fmt.Errorf("%w: %v", ErrUnavailable, u.err) }

func (u unavailable) Put(context.Context, string, io.Reader) (int64, string, error) {
	return 0, "", u.fail()
}

func (u unavailable) Open(context.Context, string) (io.ReadCloser, error) { return nil, u.fail() }

func (u unavailable) Delete(context.Context, string) error { return u.fail() }

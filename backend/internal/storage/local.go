package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
)

// tmpDir is where LocalStore writes a blob before it is complete; a blob only
// ever appears under its key whole (a rename within one file system).
const tmpDir = ".incoming"

// LocalStore keeps blobs as files under one directory. Every access goes
// through an os.Root opened on it, so the kernel refuses any path that would
// leave it: "..", absolute paths and symbolic links pointing outside alike.
type LocalStore struct {
	root *os.Root
	dir  string
}

// NewLocalStore opens (creating it if need be) the directory blobs are kept in.
func NewLocalStore(dir string) (*LocalStore, error) {
	if dir == "" {
		return nil, errors.New("storage: no directory given")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("storage: failed to create %s: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("storage: failed to open %s: %w", dir, err)
	}
	if err := root.MkdirAll(tmpDir, 0o750); err != nil {
		root.Close()
		return nil, fmt.Errorf("storage: failed to prepare %s: %w", dir, err)
	}
	return &LocalStore{root: root, dir: dir}, nil
}

// Close releases the directory.
func (s *LocalStore) Close() error { return s.root.Close() }

// Put writes r to a temporary file inside the directory, syncs it, and
// renames it into place under key, creating the key's directories.
func (s *LocalStore) Put(ctx context.Context, key string, r io.Reader) (int64, string, error) {
	if !ValidKey(key) {
		return 0, "", ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return 0, "", err
	}
	if err := s.root.MkdirAll(path.Dir(key), 0o750); err != nil {
		return 0, "", fmt.Errorf("storage: failed to create the key's directory: %w", err)
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, "", fmt.Errorf("storage: failed to name a temporary file: %w", err)
	}
	tmp := path.Join(tmpDir, hex.EncodeToString(b[:]))
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return 0, "", fmt.Errorf("storage: failed to create a temporary file: %w", err)
	}
	done := false
	defer func() {
		if !done {
			f.Close()
			_ = s.root.Remove(tmp)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), ctxReader{ctx: ctx, r: r})
	if err != nil {
		return n, "", err
	}
	if err := f.Sync(); err != nil {
		return n, "", fmt.Errorf("storage: failed to sync: %w", err)
	}
	if err := f.Close(); err != nil {
		return n, "", fmt.Errorf("storage: failed to close: %w", err)
	}
	if err := s.root.Rename(tmp, key); err != nil {
		_ = s.root.Remove(tmp)
		done = true
		return n, "", fmt.Errorf("storage: failed to move the file into place: %w", err)
	}
	done = true
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// Open reads the blob under key.
func (s *LocalStore) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if !ValidKey(key) {
		return nil, ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := s.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("storage: failed to open: %w", err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, ErrNotFound
	}
	return f, nil
}

// Delete removes the blob under key.
func (s *LocalStore) Delete(ctx context.Context, key string) error {
	if !ValidKey(key) {
		return ErrInvalidKey
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("storage: failed to delete: %w", err)
	}
	return nil
}

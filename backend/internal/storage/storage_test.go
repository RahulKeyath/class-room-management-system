package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func newLocal(t *testing.T) (*LocalStore, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	s, err := NewLocalStore(dir)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, dir
}

// Both stores keep what they are given, report its size and SHA-256, and
// forget it on delete (twice is fine)
func TestStoresRoundTrip(t *testing.T) {
	local, dir := newLocal(t)
	for name, s := range map[string]Store{"local": local, "memory": NewMemoryStore()} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			key, err := NewKey(7)
			if err != nil {
				t.Fatal(err)
			}
			if !regexp.MustCompile(`^7/[0-9a-f]{2}/[0-9a-f]{32}$`).MatchString(key) || key[2:4] != key[5:7] {
				t.Fatalf("key %q", key)
			}
			body := bytes.Repeat([]byte("homework "), 10_000)
			n, sum, err := s.Put(ctx, key, bytes.NewReader(body))
			if err != nil {
				t.Fatalf("put: %v", err)
			}
			if n != int64(len(body)) || sum != digest(body) {
				t.Fatalf("put = %d, %s; want %d, %s", n, sum, len(body), digest(body))
			}
			rc, err := s.Open(ctx, key)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			got, _ := io.ReadAll(rc)
			rc.Close()
			if !bytes.Equal(got, body) {
				t.Fatal("read back different bytes")
			}
			for range 2 {
				if err := s.Delete(ctx, key); err != nil {
					t.Fatalf("delete: %v", err)
				}
			}
			if _, err := s.Open(ctx, key); !errors.Is(err, ErrNotFound) {
				t.Fatalf("open deleted: %v", err)
			}
		})
	}
	// Nothing half-written is left behind
	entries, err := os.ReadDir(filepath.Join(dir, tmpDir))
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files left: %v, %v", entries, err)
	}
	if _, err := NewKey(0); err == nil {
		t.Error("a key for no institution")
	}
}

// A key can never name anything outside the store's directory: malformed
// keys are refused before the file system is touched, and os.Root refuses a
// symbolic link out of it even for a well-formed key
func TestLocalStoreRefusesPathTraversal(t *testing.T) {
	s, dir := newLocal(t)
	ctx := context.Background()
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"../secret.txt", "../../etc/passwd", "/etc/passwd", "1/../../secret.txt", "1//x", "1/./x",
		"", ".", "..", "1/.hidden", `1\..\x`, "1/x\x00", strings.Repeat("a", 256), "1/x y", "1/%2e%2e/x",
	} {
		if _, _, err := s.Put(ctx, key, strings.NewReader("x")); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("put %q: %v", key, err)
		}
		if _, err := s.Open(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("open %q: %v", key, err)
		}
		if err := s.Delete(ctx, key); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("delete %q: %v", key, err)
		}
	}
	// A link planted inside the directory still cannot lead out of it
	if err := os.Symlink(filepath.Dir(dir), filepath.Join(dir, "escape")); err != nil {
		t.Fatal(err)
	}
	if rc, err := s.Open(ctx, "escape/secret.txt"); err == nil {
		got, _ := io.ReadAll(rc)
		rc.Close()
		t.Fatalf("read %q through a symbolic link out of the store", got)
	}
	if _, _, err := s.Put(ctx, "escape/planted.txt", strings.NewReader("x")); err == nil {
		t.Fatal("wrote through a symbolic link out of the store")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "planted.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file was planted outside the store: %v", err)
	}
	if err := s.Delete(ctx, "escape/secret.txt"); err == nil {
		t.Error("deleted through a symbolic link out of the store")
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "top secret" {
		t.Fatalf("the file outside changed: %q, %v", b, err)
	}
}

// A failed write leaves nothing under its key, and a cancelled one stops
func TestPutFailureLeavesNothing(t *testing.T) {
	s, dir := newLocal(t)
	key, _ := NewKey(3)
	boom := errors.New("connection reset")
	r := io.MultiReader(strings.NewReader("partial"), iotestErr{boom})
	if _, _, err := s.Put(context.Background(), key, r); !errors.Is(err, boom) {
		t.Fatalf("put: %v", err)
	}
	if _, err := s.Open(context.Background(), key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a failed put left a blob: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.Put(ctx, key, strings.NewReader("x")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled put: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, tmpDir)); len(entries) != 0 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

type iotestErr struct{ err error }

func (e iotestErr) Read([]byte) (int, error) { return 0, e.err }

func TestMemoryStoreIsSafeForConcurrentUse(t *testing.T) {
	m := NewMemoryStore()
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key, _ := NewKey(int32(i + 1))
			if _, _, err := m.Put(context.Background(), key, strings.NewReader("x")); err != nil {
				t.Error(err)
			}
			if _, err := m.Open(context.Background(), key); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if m.Len() != 32 {
		t.Fatalf("%d blobs", m.Len())
	}
}

func TestUnavailableStoreFailsClosed(t *testing.T) {
	s := Unavailable(errors.New("permission denied"))
	if _, _, err := s.Put(context.Background(), "1/ab/x", strings.NewReader("x")); !errors.Is(err, ErrUnavailable) {
		t.Errorf("put: %v", err)
	}
	if _, err := s.Open(context.Background(), "1/ab/x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("open: %v", err)
	}
	if err := s.Delete(context.Background(), "1/ab/x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("delete: %v", err)
	}
}

func TestSanitizeFilename(t *testing.T) {
	for in, want := range map[string]string{
		"essay.pdf":                        "essay.pdf",
		"../../etc/passwd":                 "passwd",
		`C:\Users\maya\Desktop\essay.docx`: "essay.docx",
		"  notes .txt  ":                   "notes .txt",
		"in\x00voice\r\n.pdf":              "invoice.pdf",
		`a"b'c;d.png`:                      "abcd.png",
		"report\u202Efdp.exe":              "reportfdp.exe",
		"":                                 "attachment",
		"/":                                "attachment",
		"..":                               "attachment",
		"...":                              "attachment",
		"\xff\xfe.pdf":                     ".pdf",
		"Résumé – final (v2).pdf":          "Résumé – final (v2).pdf",
		strings.Repeat("x", 300) + ".pdf":  strings.Repeat("x", 196) + ".pdf",
		strings.Repeat("é", 300):           strings.Repeat("é", 200),
	} {
		if got := SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

var (
	pdf  = append([]byte("%PDF-1.7\n%âãÏÓ\n1 0 obj\n"), bytes.Repeat([]byte("stream data "), 100)...)
	png  = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 64)...)
	jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, make([]byte, 64)...)
	webp = append([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "), make([]byte, 64)...)
	ooxm = append([]byte("PK\x03\x04\x14\x00\x06\x00"), []byte("[Content_Types].xml")...)
	ole2 = append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 64)...)
)

// What may be uploaded is decided by name and content together, never by
// the client's Content-Type
func TestInspectAllowsOnlyMatchingContent(t *testing.T) {
	ok := []struct {
		name    string
		content []byte
		mime    string
	}{
		{"essay.pdf", pdf, MIMEPDF},
		{"ESSAY.PDF", pdf, MIMEPDF},
		{"diagram.png", png, MIMEPNG},
		{"photo.jpg", jpeg, MIMEJPEG},
		{"photo.jpeg", jpeg, MIMEJPEG},
		{"photo.webp", webp, MIMEWebP},
		{"notes.txt", []byte("Chapter 3 notes\nMZ is the author's initials"), MIMEText},
		{"marks.csv", []byte("name,marks\nMaya,9\n"), MIMECSV},
		{"essay.docx", ooxm, MIMEDocx},
		{"sheet.xlsx", ooxm, MIMEXlsx},
		{"deck.pptx", ooxm, MIMEPptx},
		{"essay.doc", ole2, MIMEDoc},
		{"sheet.xls", ole2, MIMEXls},
		{"deck.ppt", ole2, MIMEPpt},
		{"project.zip", ooxm, MIMEZip},
		// A UTF-8 character cut by the sniffing window is still text
		{"long.txt", append(bytes.Repeat([]byte("a"), SniffLen-1), "é and more"...), MIMEText},
	}
	for _, c := range ok {
		up, err := Inspect(c.name, bytes.NewReader(c.content))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if up.MIME != c.mime {
			t.Errorf("%s: mime %q, want %q", c.name, up.MIME, c.mime)
		}
		// The body is the whole upload, the sniffed head included
		if got, _ := io.ReadAll(up.Body); !bytes.Equal(got, c.content) {
			t.Errorf("%s: body changed (%d bytes, want %d)", c.name, len(got), len(c.content))
		}
	}

	html := []byte("<!DOCTYPE html><html><script>alert(document.cookie)</script></html>")
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	pe := append([]byte("MZ\x90\x00\x03\x00\x00\x00"), make([]byte, 64)...)
	for _, c := range []struct {
		name    string
		content []byte
	}{
		// Markup renamed to something allowed
		{"evil.pdf", html},
		{"evil.txt", html},
		{"evil.csv", []byte("<html><body onload=alert(1)>")},
		{"image.png", svg},
		{"notes.txt", svg},
		// Forbidden by name, whatever the content
		{"evil.html", pdf},
		{"evil.htm", []byte("hello")},
		{"evil.xhtml", []byte("hello")},
		{"drawing.svg", svg},
		{"app.js", []byte("alert(1)")},
		{"app.mjs", []byte("alert(1)")},
		{"app.ts", []byte("alert(1)")},
		{"shell.php", []byte("<?php system($_GET['c']);")},
		{"run.sh", []byte("#!/bin/sh\nrm -rf /")},
		{"run.bat", []byte("del *")},
		{"run.cmd", []byte("del *")},
		{"run.ps1", []byte("Remove-Item")},
		{"setup.exe", pe},
		{"lib.dll", pe},
		{"setup.msi", ole2},
		{"Tool.app", ooxm},
		{"Tool.dmg", pdf},
		{"essay.pdf.html", pdf},
		// Not on the allow-list
		{"movie.mp4", []byte("....ftypmp42")},
		{"README", []byte("hello")},
		{"archive.tar", []byte("hello")},
		// Content that is not what the name says
		{"essay.pdf", png},
		{"photo.png", jpeg},
		{"photo.jpg", png},
		{"essay.docx", pdf},
		{"essay.doc", ooxm},
		{"notes.txt", png},
		{"notes.txt", []byte("text with a \x00 NUL")},
		{"notes.txt", []byte{0xff, 0xfe, 'h', 0, 'i', 0}},
		{"virus.pdf", pe},
		{"script.txt", []byte("#!/usr/bin/env python\nimport os")},
	} {
		if _, err := Inspect(c.name, bytes.NewReader(c.content)); !errors.Is(err, ErrRejected) {
			t.Errorf("%s (%q...) was not rejected: %v", c.name, truncate(c.content), err)
		}
	}
	if _, err := Inspect("empty.pdf", bytes.NewReader(nil)); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty upload: %v", err)
	}
	if len(AllowedExtensions()) != len(allowed) || AllowedExtensions()[0] != ".csv" {
		t.Errorf("allowed extensions: %v", AllowedExtensions())
	}
}

func truncate(b []byte) []byte {
	if len(b) > 16 {
		return b[:16]
	}
	return b
}

// An upload past the limit is caught by what the caller wraps it in: Put
// reads at most limit+1 bytes, so the excess is never stored in full
func TestOversizedUploadIsBounded(t *testing.T) {
	s, _ := newLocal(t)
	const limit = 1 << 10
	big := append(pdf, bytes.Repeat([]byte("x"), 10*limit)...)
	up, err := Inspect("big.pdf", bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	key, _ := NewKey(9)
	n, _, err := s.Put(context.Background(), key, io.LimitReader(up.Body, limit+1))
	if err != nil {
		t.Fatal(err)
	}
	if n != limit+1 {
		t.Fatalf("read %d bytes of an oversized upload, want %d", n, limit+1)
	}
}

func TestServeDownloadHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/download", nil)
	body := []byte("%PDF-1.4 content")
	if err := ServeDownload(rec, req, bytes.NewReader(body), "../../Résumé \"final\";.pdf", MIMEPDF, int64(len(body))); err != nil {
		t.Fatal(err)
	}
	h := rec.Header()
	for k, want := range map[string]string{
		"Content-Type":            MIMEPDF,
		"Content-Length":          "16",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "sandbox",
		"Cache-Control":           "private, no-store",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	disposition, params, err := mime.ParseMediaType(h.Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != "Résumé final.pdf" {
		t.Errorf("Content-Disposition %q: %s %v %v", h.Get("Content-Disposition"), disposition, params, err)
	}
	if !bytes.Equal(rec.Body.Bytes(), body) {
		t.Error("body")
	}
	// An unknown type is still an attachment, never rendered
	rec = httptest.NewRecorder()
	_ = ServeDownload(rec, req, bytes.NewReader(nil), "", "", 0)
	if rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("fallback headers: %v", rec.Header())
	}
}

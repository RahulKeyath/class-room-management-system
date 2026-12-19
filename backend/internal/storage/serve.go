package storage

import (
	"io"
	"mime"
	"net/http"
	"strconv"
)

// ServeDownload sends a stored file as an attachment: under its sanitized
// name, as its stored type, with headers that keep a browser from sniffing,
// rendering, framing or caching it (Content-Security-Policy: sandbox makes
// even an opened file an inert, origin-less document).
func ServeDownload(w http.ResponseWriter, r *http.Request, rc io.Reader, filename, mimeType string, size int64) error {
	name := SanitizeFilename(filename)
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name})
	if disposition == "" {
		disposition = `attachment; filename="` + fallbackName + `"`
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", mimeType)
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	h.Set("Content-Disposition", disposition)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return nil
	}
	_, err := io.Copy(w, rc)
	return err
}

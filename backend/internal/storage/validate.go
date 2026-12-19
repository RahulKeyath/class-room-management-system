package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SniffLen is how many leading bytes of an upload decide what it is.
const SniffLen = 512

// maxNameRunes bounds a kept file name, in characters.
const maxNameRunes = 200

// fallbackName is a file name that sanitizes to nothing.
const fallbackName = "attachment"

var (
	// ErrTooLarge is returned for an upload over the size limit (413).
	ErrTooLarge = errors.New("file is too large")
	// ErrEmpty is returned for an upload with no content (400).
	ErrEmpty = errors.New("file is empty")
	// ErrRejected is returned for an upload of a type that is not allowed,
	// or whose content is not what its name says (400).
	ErrRejected = errors.New("file rejected")
)

func rejected(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRejected, fmt.Sprintf(format, args...))
}

// Canonical MIME types of the allowed kinds.
const (
	MIMEPDF  = "application/pdf"
	MIMEPNG  = "image/png"
	MIMEJPEG = "image/jpeg"
	MIMEWebP = "image/webp"
	MIMEText = "text/plain; charset=utf-8"
	MIMECSV  = "text/csv; charset=utf-8"
	MIMEDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	MIMEXlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	MIMEPptx = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	MIMEDoc  = "application/msword"
	MIMEXls  = "application/vnd.ms-excel"
	MIMEPpt  = "application/vnd.ms-powerpoint"
	MIMEZip  = "application/zip"
)

// Leading bytes of the container formats.
var (
	sigPDF  = []byte("%PDF-")
	sigZip  = []byte("PK\x03\x04")
	sigOLE2 = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
)

// kind is an allowed file type: its canonical MIME type, and whether an
// upload's leading bytes are of it.
type kind struct {
	mime    string
	matches func(head []byte, sniffed string) bool
}

func prefixed(sig []byte) func([]byte, string) bool {
	return func(head []byte, _ string) bool { return bytes.HasPrefix(head, sig) }
}

func sniffedAs(mimeType string) func([]byte, string) bool {
	return func(_ []byte, sniffed string) bool { return sniffed == mimeType }
}

// plainText is UTF-8 text that is not markup: what the sniffer calls
// text/plain, without a NUL, and valid UTF-8 (but for a character the
// sniffing window cut in two).
func plainText(head []byte, sniffed string) bool {
	if sniffed != "text/plain; charset=utf-8" || bytes.IndexByte(head, 0) >= 0 {
		return false
	}
	if utf8.Valid(head) {
		return true
	}
	for cut := 1; cut < utf8.UTFMax && cut <= len(head); cut++ {
		if utf8.Valid(head[:len(head)-cut]) {
			return true
		}
	}
	return false
}

// allowed is the allow-list: the extension decides the kind, and the content
// must be of it.
var allowed = map[string]kind{
	".pdf":  {MIMEPDF, prefixed(sigPDF)},
	".png":  {MIMEPNG, sniffedAs("image/png")},
	".jpg":  {MIMEJPEG, sniffedAs("image/jpeg")},
	".jpeg": {MIMEJPEG, sniffedAs("image/jpeg")},
	".webp": {MIMEWebP, sniffedAs("image/webp")},
	".txt":  {MIMEText, plainText},
	".csv":  {MIMECSV, plainText},
	".docx": {MIMEDocx, prefixed(sigZip)},
	".xlsx": {MIMEXlsx, prefixed(sigZip)},
	".pptx": {MIMEPptx, prefixed(sigZip)},
	".doc":  {MIMEDoc, prefixed(sigOLE2)},
	".xls":  {MIMEXls, prefixed(sigOLE2)},
	".ppt":  {MIMEPpt, prefixed(sigOLE2)},
	".zip":  {MIMEZip, prefixed(sigZip)},
}

// AllowedExtensions is every extension an upload may have, sorted.
func AllowedExtensions() []string {
	out := make([]string, 0, len(allowed))
	for ext := range allowed {
		out = append(out, ext)
	}
	slices.Sort(out)
	return out
}

// forbiddenExtensions are refused by name, whatever their content: anything a
// browser renders or runs, or a system executes.
var forbiddenExtensions = map[string]bool{
	".html": true, ".htm": true, ".xhtml": true, ".shtml": true, ".svg": true, ".svgz": true,
	".xml": true, ".xsl": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true,
	".php": true, ".phtml": true, ".sh": true, ".bash": true, ".bat": true, ".cmd": true,
	".ps1": true, ".vbs": true, ".jar": true, ".exe": true, ".dll": true, ".msi": true,
	".app": true, ".dmg": true, ".com": true, ".scr": true, ".hta": true, ".swf": true,
}

// forbiddenSniffed are content types refused whatever the file is called.
var forbiddenSniffed = []string{"text/html", "text/xml", "image/svg+xml", "application/javascript", "application/x-executable"}

// executable reports whether head starts like a program: a Windows PE (a
// binary "MZ" header: text may start with those letters), an ELF or Mach-O
// binary, or a script with a shebang.
func executable(head []byte) bool {
	if bytes.HasPrefix(head, []byte("MZ")) && bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	for _, sig := range [][]byte{
		[]byte("\x7fELF"), []byte("#!"),
		{0xFE, 0xED, 0xFA, 0xCE}, {0xFE, 0xED, 0xFA, 0xCF}, {0xCE, 0xFA, 0xED, 0xFE}, {0xCF, 0xFA, 0xED, 0xFE},
		{0xCA, 0xFE, 0xBA, 0xBE},
	} {
		if bytes.HasPrefix(head, sig) {
			return true
		}
	}
	return false
}

// SanitizeFilename is a client's file name as it may be kept and sent back:
// its last path element (either slash), without control or formatting
// characters (bidirectional overrides included), quotes or semicolons,
// trimmed, at most 200 characters (keeping its extension), and "attachment"
// when nothing is left.
func SanitizeFilename(name string) string {
	name = strings.ToValidUTF8(name, "")
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f, unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r):
		case r == '"' || r == '\'' || r == ';' || r == '/' || r == '\\':
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "." || s == ".." || strings.Trim(s, ".") == "" {
		return fallbackName
	}
	if utf8.RuneCountInString(s) > maxNameRunes {
		ext := path.Ext(s)
		if utf8.RuneCountInString(ext) > 16 {
			ext = ""
		}
		stem := []rune(strings.TrimSuffix(s, ext))
		s = strings.TrimSpace(string(stem[:maxNameRunes-utf8.RuneCountInString(ext)])) + ext
	}
	return s
}

// Upload is an upload that passed Inspect.
type Upload struct {
	// Name is the sanitized file name
	Name string
	// MIME is the canonical type of its extension, never the client's
	MIME string
	// Body is the whole content: the inspected leading bytes, then the rest
	Body io.Reader
}

// Inspect reads the leading bytes of an upload named filename from src and
// decides whether it may be kept: an extension on the allow-list (never one
// a browser renders or a system runs), and content of that kind, by its
// signature or by http.DetectContentType. The client's Content-Type plays no
// part. An empty upload is ErrEmpty; anything refused is ErrRejected.
func Inspect(filename string, src io.Reader) (*Upload, error) {
	name := SanitizeFilename(filename)
	ext := strings.ToLower(path.Ext(name))
	if forbiddenExtensions[ext] {
		return nil, rejected("%s files are not allowed", ext)
	}
	k, ok := allowed[ext]
	if !ok {
		return nil, rejected("only %s files are allowed", strings.Join(AllowedExtensions(), ", "))
	}

	head := make([]byte, SniffLen)
	n, err := io.ReadFull(src, head)
	switch {
	case errors.Is(err, io.EOF):
		return nil, ErrEmpty
	case errors.Is(err, io.ErrUnexpectedEOF):
	case err != nil:
		return nil, err
	}
	head = head[:n]

	sniffed := http.DetectContentType(head)
	for _, bad := range forbiddenSniffed {
		if strings.HasPrefix(sniffed, bad) {
			return nil, rejected("the file's content is %s, which is not allowed", bad)
		}
	}
	if executable(head) {
		return nil, rejected("executable content is not allowed")
	}
	if !k.matches(head, sniffed) {
		return nil, rejected("the file's content is not a valid %s file", ext)
	}
	return &Upload{Name: name, MIME: k.mime, Body: io.MultiReader(bytes.NewReader(head), src)}, nil
}

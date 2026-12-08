package audit

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5/middleware"
)

func TestSanitizeMapRedactsSecretsAtAnyDepth(t *testing.T) {
	type login struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	got := SanitizeMap(map[string]any{
		"password":                "hunter2",
		"Password_Hash":           "$argon2id$v=19$...",
		"refresh_token":           "abc",
		"X-Platform-Admin-Secret": "s3cret",
		"Authorization":           "Bearer eyJ",
		"nested": map[string]any{
			"cookie":      "session=1",
			"credentials": []any{"a"},
			"note":        "kept",
			"list":        []any{map[string]any{"api_token": "t", "name": "kept too"}},
		},
		// Credentials under innocent keys
		"header": "Bearer abc.def.ghi",
		"jwt":    "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln",
		"stored": "$argon2id$v=19$m=65536",
		// Struct fields are seen by their JSON names
		"form": login{Email: "a@b.test", Password: "pw"},
	})
	raw, _ := json.Marshal(got)
	for _, secret := range []string{"hunter2", "argon2id", "abc\"", "s3cret", "session=1", "\"t\"", "eyJ", "\"pw\""} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s survived: %s", secret, raw)
		}
	}
	for _, kept := range []string{"kept", "kept too", "a@b.test"} {
		if !strings.Contains(string(raw), kept) {
			t.Errorf("%q was lost: %s", kept, raw)
		}
	}
	if got["password"] != Redacted || got["nested"].(map[string]any)["credentials"] != Redacted {
		t.Errorf("redacted values = %v", got)
	}
}

func TestBoundedJSON(t *testing.T) {
	if got := string(BoundedJSON(nil, MaxPayloadBytes)); got != "{}" {
		t.Errorf("nil = %s, want {}", got)
	}
	small := map[string]any{"saved_count": 3, "status": "ok"}
	if got := BoundedJSON(small, MaxPayloadBytes); !json.Valid(got) || !strings.Contains(string(got), `"saved_count":3`) {
		t.Errorf("small payload = %s", got)
	}

	// One huge list gives way; the small fields stay
	ids := make([]int, 5000)
	big := map[string]any{"student_ids": ids, "saved_count": 5000, "date": "2026-12-01"}
	got := BoundedJSON(big, MaxPayloadBytes)
	if len(got) > MaxPayloadBytes || !json.Valid(got) {
		t.Fatalf("bounded to %d bytes (valid %v)", len(got), json.Valid(got))
	}
	var decoded map[string]any
	_ = json.Unmarshal(got, &decoded)
	note, _ := decoded["student_ids"].(map[string]any)
	if note["_truncated"] != true || note["items"] != float64(5000) || decoded["saved_count"] != float64(5000) {
		t.Errorf("summary = %s", got)
	}

	// Too many keys for any one to give way enough: the whole is noted
	many := map[string]any{}
	for i := 0; i < 2000; i++ {
		many[strings.Repeat("k", 10)+time.Duration(i).String()] = i
	}
	got = BoundedJSON(many, 512)
	if len(got) > 512 || !json.Valid(got) || !strings.Contains(string(got), `"_truncated":true`) {
		t.Errorf("many keys = %d bytes: %.120s", len(got), got)
	}

	// Never fails on what JSON cannot encode
	if got := BoundedJSON(map[string]any{"fn": func() {}}, MaxPayloadBytes); !json.Valid(got) {
		t.Errorf("unserializable = %s", got)
	}
}

func TestChanges(t *testing.T) {
	c := Changes{}.
		Set("status", "active", "inactive").
		Set("name", "Same", "Same").
		Set("teacher_id", nil, int64(4)).
		List("permissions", []string{"a.view", "b.edit"}, []string{"b.edit", "c.manage", "system.audit"}).
		List("unchanged", []string{"x"}, []string{"x"})
	if _, ok := c["name"]; ok {
		t.Error("an unchanged field was recorded")
	}
	if _, ok := c["unchanged"]; ok {
		t.Error("an unchanged set was recorded")
	}
	if got := c["status"].(map[string]any); got["from"] != "active" || got["to"] != "inactive" {
		t.Errorf("status = %v", got)
	}
	perms := c["permissions"].(map[string]any)
	if strings.Join(perms["added"].([]string), ",") != "c.manage,system.audit" || strings.Join(perms["removed"].([]string), ",") != "a.view" {
		t.Errorf("permissions = %v", perms)
	}
	added, removed := SetDiff(nil, nil)
	if added == nil || removed == nil {
		t.Error("SetDiff returned nil")
	}
}

func TestNormalizeFitsTheTable(t *testing.T) {
	ev := normalize(Event{
		Outcome:       "maybe",
		Severity:      "huge",
		Action:        strings.Repeat("a", 200),
		ResourceLabel: strings.Repeat("é", 300),
		UserAgent:     "bad\xffbytes\x00here",
	})
	if ev.Outcome != OutcomeSuccess || ev.Severity != SeverityInfo || ev.Category != CategorySystem {
		t.Errorf("defaults = %q %q %q", ev.Outcome, ev.Severity, ev.Category)
	}
	if utf8.RuneCountInString(ev.Action) != maxAction || utf8.RuneCountInString(ev.ResourceLabel) != maxResourceLabel {
		t.Errorf("not cut: action %d, label %d", len(ev.Action), utf8.RuneCountInString(ev.ResourceLabel))
	}
	if !utf8.ValidString(ev.ResourceLabel) || ev.UserAgent != "badbyteshere" {
		t.Errorf("invalid text kept: %q", ev.UserAgent)
	}
	if ev.Summary != ev.Action {
		t.Error("summary does not default to the action")
	}
}

func TestNeutralizeCell(t *testing.T) {
	for in, want := range map[string]string{
		"=cmd|' /C calc'!A0": "'=cmd|' /C calc'!A0",
		"+1":                 "'+1",
		"-1":                 "'-1",
		"@SUM(A1:A2)":        "'@SUM(A1:A2)",
		"\tx":                "'\tx",
		"\rx":                "'\rx",
		" =1+1":              "' =1+1",
		"\t+cmd":             "'\t+cmd",
		"  @SUM(1)":          "'  @SUM(1)",
		"\r\n-2":             "'\r\n-2",
		"  hello":            "  hello",
		"Plain text":         "Plain text",
		"":                   "",
		"{\"a\":1}":          "{\"a\":1}",
	} {
		if got := NeutralizeCell(in); got != want {
			t.Errorf("NeutralizeCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 30, 15, 123456000, time.UTC)
	c, err := DecodeCursor(EncodeCursor(Cursor{CreatedAt: at, ID: 42}))
	if err != nil || !c.CreatedAt.Equal(at) || c.ID != 42 {
		t.Fatalf("round trip = %+v, %v", c, err)
	}
	for _, bad := range []string{"%%%", "e30", EncodeCursor(Cursor{CreatedAt: at, ID: 0}), "bm90IGpzb24"} {
		if _, err := DecodeCursor(bad); err == nil {
			t.Errorf("DecodeCursor(%q) accepted", bad)
		}
	}
}

func TestParseFilter(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	f, err := ParseFilter(url.Values{}, now)
	if err != nil || !f.To.Equal(now) || !f.From.Equal(now.Add(-defaultWindow)) {
		t.Fatalf("default window = %v..%v, %v", f.From, f.To, err)
	}
	f, err = ParseFilter(url.Values{
		"from": {"2026-11-01"}, "to": {"2026-11-30"}, "category": {"access"}, "outcome": {"denied"},
		"severity": {"critical"}, "action": {"role.updated"}, "actor_user_id": {"7"}, "q": {" 50%_off "},
	}, now)
	if err != nil {
		t.Fatalf("valid filter refused: %v", err)
	}
	if !f.To.Equal(time.Date(2026, 11, 30, 23, 59, 59, 999999000, time.UTC)) || f.Search != "50%_off" || f.ActorUserID != 7 {
		t.Errorf("filter = %+v", f)
	}
	for name, q := range map[string]url.Values{
		"bad category": {"category": {"grades"}},
		"bad outcome":  {"outcome": {"ok"}},
		"bad severity": {"severity": {"high"}},
		"bad action":   {"action": {"DROP TABLE"}},
		"bad actor":    {"actor_user_id": {"-1"}},
		"bad from":     {"from": {"yesterday"}},
		"reversed":     {"from": {"2026-11-02"}, "to": {"2026-11-01"}},
		"too wide":     {"from": {"2024-01-01"}, "to": {"2026-01-01"}},
		"long search":  {"q": {strings.Repeat("x", 201)}},
	} {
		if _, err := ParseFilter(q, now); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRequestContextAndEnrich(t *testing.T) {
	var got Event
	h := middleware.RequestID(RequestContext(func(*http.Request) string { return "203.0.113.9" })(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = enrich(r.Context(), Event{InstitutionID: 1, Action: "x.y"})
		})))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("User-Agent", strings.Repeat("u", 400))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.RequestID == "" || got.IPAddress != "203.0.113.9" || len(got.UserAgent) != maxUserAgent {
		t.Errorf("request info = %q %q %d", got.RequestID, got.IPAddress, len(got.UserAgent))
	}
	if got.ActorUserID != nil {
		t.Error("an unauthenticated request named an actor")
	}
	if info := RequestInfoFrom(context.Background()); info != (RequestInfo{}) {
		t.Errorf("empty context = %+v", info)
	}
}

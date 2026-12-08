package audit

import (
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// MaxPayloadBytes bounds an event's changes and its metadata, each, as JSON.
// A bulk operation's details are summarized past it, so no single event can
// bloat the table (or the WAL behind it).
const MaxPayloadBytes = 8192

// Redacted stands in for every secret value.
const Redacted = "[REDACTED]"

// maxDepth bounds how deep a payload is kept; deeper values are cut.
const maxDepth = 16

// Keys whose values are never kept, matched case-insensitively anywhere in
// the key: password, password_hash, refresh_token, X-Platform-Admin-Secret...
var sensitiveKeys = []string{"password", "secret", "token", "hash", "authorization", "cookie", "credential"}

// Values that are secrets whatever their key: bearer credentials, JWTs and
// password hashes.
var sensitiveValue = regexp.MustCompile(`(?i)^\s*bearer\s|^eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*$|^\$argon2|^\$2[aby]\$`)

func sensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	for _, s := range sensitiveKeys {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// SanitizeMap returns m as it is kept: a copy, reduced to JSON values, in
// which every value under a sensitive key, at any depth, and every value that
// is itself a credential reads Redacted. Struct fields are seen by their JSON
// names, so a struct's Password is redacted too. A value that cannot be
// encoded reads "[UNSERIALIZABLE]".
func SanitizeMap(m map[string]any) map[string]any {
	if len(m) == 0 {
		return map[string]any{}
	}
	// A round trip through JSON reduces structs, pointers and named types to
	// maps, slices and scalars that can be walked
	raw, err := json.Marshal(m)
	if err != nil {
		return map[string]any{"_error": "[UNSERIALIZABLE]"}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic map[string]any
	if err := dec.Decode(&generic); err != nil {
		return map[string]any{"_error": "[UNSERIALIZABLE]"}
	}
	return redactMap(generic, 0)
}

func redactMap(m map[string]any, depth int) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sensitiveKey(k) {
			out[k] = Redacted
			continue
		}
		out[k] = redactValue(v, depth+1)
	}
	return out
}

func redactValue(v any, depth int) any {
	if depth > maxDepth {
		return "[TRUNCATED]"
	}
	switch t := v.(type) {
	case map[string]any:
		return redactMap(t, depth)
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = redactValue(item, depth+1)
		}
		return out
	case string:
		if sensitiveValue.MatchString(t) {
			return Redacted
		}
		return t
	default:
		return v
	}
}

// BoundedJSON encodes m, sanitized (SanitizeMap), in at most max bytes. When
// it would be longer, its largest values give way, one at a time, to a note
// of what they were ({"_truncated": true, "bytes": n, "items": n}); if that is
// not enough, the whole is noted instead. It never fails: nil or empty is {}.
func BoundedJSON(m map[string]any, max int) []byte {
	clean := SanitizeMap(m)
	if len(clean) == 0 {
		return []byte("{}")
	}
	out, err := json.Marshal(clean)
	if err != nil {
		return []byte(`{"_error":"[UNSERIALIZABLE]"}`)
	}
	if len(out) <= max {
		return out
	}
	total := len(out)

	type sized struct {
		key  string
		size int
	}
	keys := make([]sized, 0, len(clean))
	for k, v := range clean {
		b, _ := json.Marshal(v)
		keys = append(keys, sized{k, len(b)})
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].size != keys[j].size {
			return keys[i].size > keys[j].size
		}
		return keys[i].key < keys[j].key
	})
	// Swapping a value for its note changes the encoding by exactly the
	// difference in their lengths, so the size is tracked rather than the
	// whole re-encoded after every swap (quadratic for many keys)
	size := len(out)
	for _, k := range keys {
		note := map[string]any{"_truncated": true, "bytes": k.size}
		if rv := reflect.ValueOf(clean[k.key]); rv.Kind() == reflect.Slice || rv.Kind() == reflect.Map {
			note["items"] = rv.Len()
		}
		encoded, _ := json.Marshal(note)
		size += len(encoded) - k.size
		clean[k.key] = note
		if size <= max {
			if out, err = json.Marshal(clean); err == nil && len(out) <= max {
				return out
			}
		}
	}

	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.key)
	}
	slices.Sort(names)
	for len(names) > 0 {
		out, err = json.Marshal(map[string]any{"_truncated": true, "bytes": total, "keys": names})
		if err == nil && len(out) <= max {
			return out
		}
		names = names[:len(names)/2]
	}
	return []byte(`{"_truncated":true,"bytes":` + strconv.Itoa(total) + `}`)
}

// Changes records what a change moved, field by field: a scalar as
// {"from": a, "to": b}, a set as {"added": [...], "removed": [...]}. Fields
// that did not move are left out, so an empty Changes means nothing did.
type Changes map[string]any

// Set records the field moving from one value to another, if it moved.
func (c Changes) Set(field string, from, to any) Changes {
	if !reflect.DeepEqual(from, to) {
		c[field] = map[string]any{"from": from, "to": to}
	}
	return c
}

// List records what the set gained and lost, if anything.
func (c Changes) List(field string, before, after []string) Changes {
	added, removed := SetDiff(before, after)
	if len(added) > 0 || len(removed) > 0 {
		c[field] = map[string]any{"added": added, "removed": removed}
	}
	return c
}

// SetDiff returns, sorted, what after holds that before does not (added) and
// what before holds that after does not (removed). Neither is ever nil.
func SetDiff(before, after []string) (added, removed []string) {
	had := make(map[string]bool, len(before))
	for _, v := range before {
		had[v] = true
	}
	has := make(map[string]bool, len(after))
	for _, v := range after {
		has[v] = true
	}
	added, removed = []string{}, []string{}
	for v := range has {
		if !had[v] {
			added = append(added, v)
		}
	}
	for v := range had {
		if !has[v] {
			removed = append(removed, v)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	return added, removed
}

// ID spells an id for Event.ResourceID.
func ID[T ~int | ~int16 | ~int32 | ~int64](v T) string {
	return strconv.FormatInt(int64(v), 10)
}

// Ptr returns a pointer to v, for Event's optional actor fields.
func Ptr[T any](v T) *T { return &v }

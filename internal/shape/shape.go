// Package shape trims Artex API responses so they fit an LLM's context.
package shape

import (
	"bytes"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// Text cuts s to at most max runes and appends a marker that says how much was
// dropped. max <= 0 means no limit.
func Text(s string, max int) string {
	if max <= 0 {
		return s
	}
	n := utf8.RuneCountInString(s)
	if n <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + fmt.Sprintf("\n...[truncated: showing %d of %d chars]", max, n)
}

// Strings returns a copy of v (decoded JSON) with every string longer than max
// runes shortened by Text. max <= 0 returns v unchanged.
func Strings(v any, max int) any {
	if max <= 0 {
		return v
	}
	switch t := v.(type) {
	case string:
		return Text(t, max)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = Strings(x, max)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Strings(x, max)
		}
		return out
	default:
		return v
	}
}

// Field shortens one string field of m in place (if present and a string).
func Field(m map[string]any, key string, max int) {
	if s, ok := m[key].(string); ok {
		m[key] = Text(s, max)
	}
}

// Pick returns a new map holding only keys of m that are present.
func Pick(m map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

// Omit returns a copy of m without the given keys.
func Omit(m map[string]any, keys ...string) map[string]any {
	drop := make(map[string]bool, len(keys))
	for _, k := range keys {
		drop[k] = true
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if !drop[k] {
			out[k] = v
		}
	}
	return out
}

// Maps applies f to every object element of list (non-objects are dropped).
func Maps(list any, f func(map[string]any) map[string]any) []any {
	arr, _ := list.([]any)
	out := make([]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, f(m))
		}
	}
	return out
}

// JSON renders v as indented JSON (HTML characters unescaped, since this is
// read by a model, not embedded in a page) and caps it at max runes.
func JSON(v any, max int) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("<unencodable result: %v>", err)
	}
	return Text(string(bytes.TrimRight(buf.Bytes(), "\n")), max)
}

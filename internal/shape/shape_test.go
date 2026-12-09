package shape

import (
	"strings"
	"testing"
)

func TestTextCountsRunes(t *testing.T) {
	if got := Text("あいう", 3); got != "あいう" {
		t.Fatalf("short text changed: %q", got)
	}
	got := Text("あいうえお", 2)
	if !strings.HasPrefix(got, "あい\n") || !strings.Contains(got, "showing 2 of 5 chars") {
		t.Fatalf("got %q", got)
	}
}

func TestStringsIsRecursiveAndCopies(t *testing.T) {
	in := map[string]any{"a": strings.Repeat("x", 10), "l": []any{map[string]any{"b": strings.Repeat("y", 10)}}, "n": 1}
	out := Strings(in, 4).(map[string]any)
	if !strings.HasPrefix(out["a"].(string), "xxxx\n") {
		t.Fatalf("a = %q", out["a"])
	}
	inner := out["l"].([]any)[0].(map[string]any)["b"].(string)
	if !strings.HasPrefix(inner, "yyyy\n") {
		t.Fatalf("b = %q", inner)
	}
	if len(in["a"].(string)) != 10 {
		t.Fatal("input was mutated")
	}
}

func TestPickOmit(t *testing.T) {
	m := map[string]any{"a": 1, "b": 2, "c": 3}
	if p := Pick(m, "a", "z"); len(p) != 1 || p["a"] != 1 {
		t.Fatalf("pick = %v", p)
	}
	if o := Omit(m, "b"); len(o) != 2 || o["b"] != nil {
		t.Fatalf("omit = %v", o)
	}
}

func TestJSONDoesNotEscapeHTML(t *testing.T) {
	if got := JSON(map[string]any{"s": "<a>&"}, 0); !strings.Contains(got, `"<a>&"`) {
		t.Fatalf("got %s", got)
	}
}

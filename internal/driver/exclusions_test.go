package driver

import (
	"errors"
	"fmt"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestWarnUnusedOf reads linters.exclusions.warn-unused as viper hands it
// over: a key left empty is false. An empty map never reaches it, since viper
// leaves out a key no flag binds that holds one (TestFlattened).
func TestWarnUnusedOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    bool
		refused bool
	}{
		{name: "left empty", value: nil, want: false},
		{name: "true", value: true, want: true},
		{name: "false", value: false, want: false},
		{name: "zero", value: 0, want: false},
		{name: "number", value: 2, want: true},
		{name: "int64", value: int64(3), want: true},
		{name: "uint64", value: uint64(math.MaxUint64), want: true},
		{name: "float zero", value: 0.0, want: false},
		{name: "float", value: 2.5, want: true},
		{name: "empty text", value: "", want: false},
		{name: "letter", value: "t", want: true},
		{name: "text in capitals", value: "FALSE", want: false},
		{name: "other text", value: "sometimes", refused: true},
		{name: "text with a comma", value: "a,b", refused: true},
		{name: "list", value: []any{"a", nil, 1, true, 2.5}, refused: true},
		{name: "empty list", value: []any{}, refused: true},
		{name: "empty map", value: map[string]any{}, refused: true},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := warnUnusedOf(test.value)
			switch {
			case test.refused && !errors.Is(err, errWarnUnused):
				t.Errorf("warnUnusedOf(%#v) error = %v, want %v", test.value, err, errWarnUnused)
			case !test.refused && (err != nil || got != test.want):
				t.Errorf("warnUnusedOf(%#v) = %v, %v, want %v", test.value, got, err, test.want)
			}
		})
	}
}

// TestRelativeOf reads run.relative-path-mode as viper hands it over: a key
// left empty is the configuration's directory. An empty map never reaches it
// (TestFlattened).
func TestRelativeOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    relativeTo
		refused bool
	}{
		{name: "left empty", value: nil, want: relativeToConfig},
		{name: "empty text", value: "", want: relativeToConfig},
		{name: "mode", value: "gomod", want: relativeToModule},
		{name: "empty map", value: map[string]any{}, refused: true},
		{name: "list", value: []any{"a"}, refused: true},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := relativeOf(test.value)
			switch {
			case test.refused && !errors.Is(err, errRelativeTo):
				t.Errorf("relativeOf(%#v) error = %v, want %v", test.value, err, errRelativeTo)
			case !test.refused && (err != nil || got != test.want):
				t.Errorf("relativeOf(%#v) = %q, %v, want %q", test.value, got, err, test.want)
			}
		})
	}
}

// TestExclusionsOf reads linters.exclusions as golangci-lint decodes it: a
// single rule as a list of one, the linters of a rule as a list of texts, and
// what does not decode refused.
func TestExclusionsOf(t *testing.T) {
	tests := []struct {
		name    string
		section map[string]any
		want    []string
		refusal string
	}{
		{
			name:    "single rule",
			section: map[string]any{"rules": map[string]any{"path": "a", "text": "b"}},
			want:    []string{`Text: "b", Path: "a"`},
		},
		{
			name: "linters as a text",
			section: map[string]any{
				"rules": []any{map[string]any{"path": "a", "linters": "x,y"}},
			},
			want: []string{`Path: "a", Linters: "x, y"`},
		},
		{
			name:    "rule as a number",
			section: map[string]any{"rules": 5},
			refusal: "linters.exclusions.rules[0] is not a map",
		},
		{
			name:    "rule as a text",
			section: map[string]any{"rules": "x"},
			refusal: "linters.exclusions.rules[0] is not a map",
		},
		{
			name: "linters as a map",
			section: map[string]any{
				"rules": []any{map[string]any{"path": "a", "linters": map[string]any{"a": "b"}}},
			},
			refusal: "linters.exclusions.rules[0].linters is not a list of texts",
		},
		{
			name:    "presets as a map",
			section: map[string]any{"presets": map[string]any{"a": "b"}},
			refusal: "linters.exclusions.presets is not a list of texts",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			golangci := map[string]any{"linters": map[string]any{"exclusions": test.section}}
			found, err := exclusionsOf(golangci)
			if test.refusal != "" {
				if err == nil || err.Error() != test.refusal {
					t.Errorf("exclusionsOf(%v) error = %v, want %q", test.section, err, test.refusal)
				}
				return
			}
			if err != nil {
				t.Fatalf("exclusionsOf(%v): %v", test.section, err)
			}
			var got []string
			for _, rule := range found.rules {
				got = append(got, rule.String())
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("exclusionsOf(%v) rules = %q, want %q", test.section, got, test.want)
			}
		})
	}
}

// TestUnmatchedSource keeps a finding whose line a source rule cannot read,
// and warns of that line, as golangci-lint's baseRule.matchSource does. The
// line after a final newline is read as empty, as golangci-lint's LineCache
// reads it.
func TestUnmatchedSource(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "a.go")
	if err := os.WriteFile(path, []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := exclusionsOf(map[string]any{"linters": map[string]any{
		"exclusions": map[string]any{
			"rules": []any{map[string]any{"linters": []any{"defcheck"}, "source": "package"}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		path   string
		line   int
		kept   bool
		warned bool
	}{
		{name: "line read", path: path, line: 1, kept: false, warned: false},
		{name: "line after the final newline", path: path, line: 2, kept: true, warned: false},
		{name: "line past the end", path: path, line: 3, kept: true, warned: true},
		{
			name:   "missing file",
			path:   filepath.Join(directory, "b.go"),
			line:   1,
			kept:   true,
			warned: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := finding{
				position: token.Position{Filename: test.path, Line: test.line},
				message:  "declaration name is forbidden",
				relative: filepath.Base(test.path),
			}
			var warnings []string
			kept := found.unmatched([]finding{current}, "defcheck", func(err error) {
				warnings = append(warnings, err.Error())
			})
			if (len(kept) == 1) != test.kept {
				t.Errorf("kept = %v, want the finding kept: %v", kept, test.kept)
			}
			place := fmt.Sprintf("%s:%d", test.path, test.line)
			warned := len(warnings) == 1 && strings.Contains(warnings[0], place)
			if warned != test.warned || !test.warned && len(warnings) > 0 {
				t.Errorf("warnings = %q, want a warning of %s: %v", warnings, place, test.warned)
			}
		})
	}
}

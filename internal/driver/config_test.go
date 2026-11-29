package driver

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"go.yaml.in/yaml/v3"

	"github.com/pragmabits/precept/defcheck"
)

// The values of these tables are what golangci-lint v2.15.0 decodes each
// input to, measured with viper v1.12.0, the flags golangci-lint binds bound
// to it: what its AllSettings hands the decoder, for a document, and what its
// Unmarshal with golangci-lint's DecodeHookFunc gives, for a value as viper
// hands it over. Each input is a value as the YAML reader hands it over.

// TestTestsOf reads run.tests, which the --tests flag binds: a key left empty
// takes the flag's default, and an empty map is refused.
func TestTestsOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    bool
		refused bool
	}{
		{name: "left empty", value: nil, want: true},
		{name: "true", value: true, want: true},
		{name: "false", value: false, want: false},
		{name: "zero", value: 0, want: false},
		{name: "number", value: 2, want: true},
		{name: "int64", value: int64(3), want: true},
		{name: "int64 zero", value: int64(0), want: false},
		{name: "uint64", value: uint64(math.MaxUint64), want: true},
		{name: "uint64 zero", value: uint64(0), want: false},
		{name: "float zero", value: 0.0, want: false},
		{name: "float", value: 2.5, want: true},
		{name: "empty text", value: "", want: false},
		{name: "text true", value: "true", want: true},
		{name: "text in capitals", value: "FALSE", want: false},
		{name: "letter", value: "t", want: true},
		{name: "other text", value: "sometimes", refused: true},
		{name: "text with a comma", value: "a,b", refused: true},
		{name: "list", value: []any{"a", nil, 1, true, 2.5}, refused: true},
		{name: "empty list", value: []any{}, refused: true},
		{name: "empty map", value: map[string]any{}, refused: true},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := testsOf(test.value)
			switch {
			case test.refused && !errors.Is(err, errRunTests):
				t.Errorf("testsOf(%#v) error = %v, want %v", test.value, err, errRunTests)
			case !test.refused && (err != nil || got != test.want):
				t.Errorf("testsOf(%#v) = %v, %v, want %v", test.value, got, err, test.want)
			}
		})
	}
}

// TestTagsOf reads run.build-tags, which no flag binds: --build-tags adds to
// it after the decoding. A text is split at its commas, and an empty one is no
// tag.
func TestTagsOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    []string
		refused bool
	}{
		{name: "left empty", value: nil, want: nil},
		{name: "true", value: true, want: []string{"1"}},
		{name: "false", value: false, want: []string{"0"}},
		{name: "zero", value: 0, want: []string{"0"}},
		{name: "number", value: 2, want: []string{"2"}},
		{name: "int64", value: int64(3), want: []string{"3"}},
		{name: "int64 digits", value: int64(1234567890123), want: []string{"1234567890123"}},
		{name: "uint64", value: uint64(math.MaxUint64), want: []string{"18446744073709551615"}},
		{name: "float zero", value: 0.0, want: []string{"0"}},
		{name: "float", value: 2.5, want: []string{"2.5"}},
		{name: "empty text", value: "", want: nil},
		{name: "text", value: "precept", want: []string{"precept"}},
		{name: "text with a comma", value: "a,b", want: []string{"a", "b"}},
		{name: "comma alone", value: ",", want: []string{"", ""}},
		{name: "list", value: []any{"a", nil, 1, true, 2.5}, want: []string{"a", "", "1", "1", "2.5"}},
		{name: "empty list", value: []any{}, want: nil},
		{name: "list with a comma", value: []any{"a,b"}, want: []string{"a,b"}},
		{name: "list of a list", value: []any{[]any{"x"}}, refused: true},
		{name: "list of a map", value: []any{map[string]any{"a": "b"}}, refused: true},
		{name: "empty map", value: map[string]any{}, want: nil},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := tagsOf(test.value)
			switch {
			case test.refused && !errors.Is(err, errBuildTags):
				t.Errorf("tagsOf(%#v) error = %v, want %v", test.value, err, errBuildTags)
			case !test.refused && (err != nil || !slices.Equal(got, test.want)):
				t.Errorf("tagsOf(%#v) = %q, %v, want %q", test.value, got, err, test.want)
			}
		})
	}
}

// TestModeOf reads run.modules-download-mode, which the
// --modules-download-mode flag binds: a key left empty is no mode, and an
// empty map is refused. Which modes are valid is LoadingOf's to say.
func TestModeOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    string
		refused bool
	}{
		{name: "left empty", value: nil, want: ""},
		{name: "true", value: true, want: "1"},
		{name: "false", value: false, want: "0"},
		{name: "number", value: 2, want: "2"},
		{name: "int64", value: int64(3), want: "3"},
		{name: "int64 digits", value: int64(1234567890123), want: "1234567890123"},
		{name: "uint64", value: uint64(math.MaxUint64), want: "18446744073709551615"},
		{name: "float", value: 2.5, want: "2.5"},
		{name: "empty text", value: "", want: ""},
		{name: "text", value: "precept", want: "precept"},
		{name: "text with a comma", value: "a,b", want: "a,b"},
		{name: "list", value: []any{"a", nil, 1, true, 2.5}, refused: true},
		{name: "empty list", value: []any{}, refused: true},
		{name: "empty map", value: map[string]any{}, refused: true},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := modeOf(test.value)
			switch {
			case test.refused && !errors.Is(err, errMode):
				t.Errorf("modeOf(%#v) error = %v, want %v", test.value, err, errMode)
			case !test.refused && (err != nil || got != test.want):
				t.Errorf("modeOf(%#v) = %q, %v, want %q", test.value, got, err, test.want)
			}
		})
	}
}

// TestListOf reads a list of texts of linters.exclusions, as presets, paths
// and paths-except are read, none of which a flag binds.
func TestListOf(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    []string
		refused bool
	}{
		{name: "left empty", value: nil, want: nil},
		{name: "true", value: true, want: []string{"1"}},
		{name: "number", value: 2, want: []string{"2"}},
		{name: "int64", value: int64(3), want: []string{"3"}},
		{name: "int64 digits", value: int64(1234567890123), want: []string{"1234567890123"}},
		{name: "uint64", value: uint64(math.MaxUint64), want: []string{"18446744073709551615"}},
		{name: "float", value: 2.5, want: []string{"2.5"}},
		{name: "empty text", value: "", want: nil},
		{name: "text", value: "precept", want: []string{"precept"}},
		{name: "text with a comma", value: "a,b", want: []string{"a", "b"}},
		{name: "comma alone", value: ",", want: []string{"", ""}},
		{name: "list", value: []any{"a", nil, 1, true, 2.5}, want: []string{"a", "", "1", "1", "2.5"}},
		{name: "empty list", value: []any{}, want: nil},
		{name: "list with a comma", value: []any{"a,b"}, want: []string{"a,b"}},
		{name: "list of a list", value: []any{[]any{"x"}}, refused: true},
		{name: "list of a map", value: []any{map[string]any{"a": "b"}}, refused: true},
		{name: "empty map", value: map[string]any{}, want: nil},
		{name: "map", value: map[string]any{"a": "b"}, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, isList := listOf(test.value)
			switch {
			case test.refused && isList:
				t.Errorf("listOf(%#v) = %q, want a refusal", test.value, got)
			case !test.refused && (!isList || !slices.Equal(got, test.want)):
				t.Errorf("listOf(%#v) = %q, %v, want %q", test.value, got, isList, test.want)
			}
		})
	}
}

// TestFlattened hands a golangci-lint configuration over as viper's
// AllSettings does: a key holding nothing but empty maps and nulls is left
// out, but for a key a flag binds, nothing in a list is flattened, and a key
// written with a dot under run or linters is refused.
func TestFlattened(t *testing.T) {
	tests := []struct {
		name     string
		document map[string]any
		want     map[string]any
		refusal  string
	}{
		{
			name:     "empty map",
			document: map[string]any{"run": map[string]any{"build-tags": map[string]any{}}},
			want:     map[string]any{},
		},
		{
			name: "nested empty map",
			document: map[string]any{
				"run": map[string]any{"build-tags": map[string]any{"a": map[string]any{}}},
			},
			want: map[string]any{},
		},
		{
			name:     "nested null",
			document: map[string]any{"run": map[string]any{"build-tags": map[string]any{"a": nil}}},
			want:     map[string]any{},
		},
		{
			name:     "bound key with an empty map",
			document: map[string]any{"run": map[string]any{"tests": map[string]any{}}},
			want:     map[string]any{"run": map[string]any{"tests": map[string]any{}}},
		},
		{
			name:     "bound key with a null",
			document: map[string]any{"run": map[string]any{"tests": nil}},
			want:     map[string]any{},
		},
		{
			name: "bound key with a nested empty map",
			document: map[string]any{
				"run": map[string]any{
					"modules-download-mode": map[string]any{"a": map[string]any{}},
				},
			},
			want: map[string]any{
				"run": map[string]any{
					"modules-download-mode": map[string]any{"a": map[string]any{}},
				},
			},
		},
		{
			name: "single rule with an empty source",
			document: exclusionsWith(map[string]any{
				"rules": map[string]any{"path": "a", "text": "b", "source": map[string]any{}},
			}),
			want: exclusionsWith(map[string]any{
				"rules": map[string]any{"path": "a", "text": "b"},
			}),
		},
		{
			name: "rule in a list with an empty source",
			document: exclusionsWith(map[string]any{
				"rules": []any{map[string]any{"path": "a", "text": "b", "source": map[string]any{}}},
			}),
			want: exclusionsWith(map[string]any{
				"rules": []any{map[string]any{"path": "a", "text": "b", "source": map[string]any{}}},
			}),
		},
		{
			name: "plugin settings with an empty key",
			document: pluginWith(map[string]any{
				"type":     "module",
				"settings": map[string]any{"rules": []any{"cfg"}, "extra": map[string]any{}},
			}),
			want: pluginWith(map[string]any{
				"type":     "module",
				"settings": map[string]any{"rules": []any{"cfg"}},
			}),
		},
		{
			name:     "empty list and empty text",
			document: exclusionsWith(map[string]any{"paths": []any{}, "presets": ""}),
			want:     exclusionsWith(map[string]any{"paths": []any{}, "presets": ""}),
		},
		{
			name:     "key outside the sections read, with a dot",
			document: map[string]any{"output.formats": "a"},
			want:     map[string]any{"output.formats": "a"},
		},
		{
			name:     "run key with a dot",
			document: map[string]any{"run.build-tags": []any{"precept"}},
			refusal:  "run.build-tags is written with a dot: write it nested",
		},
		{
			name:     "linters key with a dot",
			document: map[string]any{"linters.exclusions.paths": []any{"a"}},
			refusal:  "linters.exclusions.paths is written with a dot: write it nested",
		},
		{
			name:     "nested key with a dot",
			document: map[string]any{"run": map[string]any{"build-tags.x": "a"}},
			refusal:  "run.build-tags.x is written with a dot: write it nested",
		},
		{
			name:     "key with a dot naming the linter's settings",
			document: map[string]any{"linters": map[string]any{"settings.defcheck": "a"}},
			refusal:  "linters.settings.defcheck is written with a dot: write it nested",
		},
		{
			name: "key with a dot holding the linter's settings",
			document: map[string]any{
				"linters.settings": map[string]any{"defcheck": map[string]any{"rules": "a"}},
			},
			refusal: "linters.settings is written with a dot: write it nested",
		},
		{
			name:     "key with a dot in the linter's plugin settings",
			document: pluginWith(map[string]any{"settings": map[string]any{"a.b": "c"}}),
			refusal:  "linters.settings.custom.defcheck.settings.a.b is written with a dot: write it nested",
		},
		{
			name:     "key with a dot in another linter's settings",
			document: settingsWith("gosec", map[string]any{"github.com/example/lib": "a"}),
			want:     settingsWith("gosec", map[string]any{"github.com/example/lib": "a"}),
		},
		{
			name: "key with a dot in another plugin's settings",
			document: map[string]any{"linters": map[string]any{"settings": map[string]any{
				"custom": map[string]any{"other": map[string]any{"example.com/pkg": "a"}},
			}}},
			want: map[string]any{"linters": map[string]any{"settings": map[string]any{
				"custom": map[string]any{"other": map[string]any{"example.com/pkg": "a"}},
			}}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := flattened(test.document, "", pathsRead("defcheck"))
			if test.refusal != "" {
				if err == nil || err.Error() != test.refusal {
					t.Errorf("flattened(%v) error = %v, want %q", test.document, err, test.refusal)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Errorf("flattened(%v) = %v, %v, want %v", test.document, got, err, test.want)
			}
		})
	}
}

// TestReadAsViper reads a golangci-lint configuration as viper hands it over:
// what it leaves out is no refusal, and a module plugin with no settings has
// the zero configuration.
func TestReadAsViper(t *testing.T) {
	rules := map[string]any{"rules": []any{map[string]any{"pattern": "cfg"}}}
	tests := []struct {
		name     string
		document map[string]any
		rules    int
		excluded []string
	}{
		{
			name: "build tags holding an empty map",
			document: map[string]any{
				"run":     map[string]any{"build-tags": map[string]any{"a": map[string]any{}}},
				"linters": map[string]any{"settings": map[string]any{"defcheck": rules}},
			},
			rules: 1,
		},
		{
			name: "single rule with an empty source",
			document: map[string]any{"linters": map[string]any{
				"settings": map[string]any{"defcheck": rules},
				"exclusions": map[string]any{
					"rules": map[string]any{"path": "a", "text": "b", "source": map[string]any{}},
				},
			}},
			rules:    1,
			excluded: []string{`Text: "b", Path: "a"`},
		},
		{
			name: "plugin settings with an empty key",
			document: pluginWith(map[string]any{
				"type":     "module",
				"settings": map[string]any{"rules": rules["rules"], "extra": map[string]any{}},
			}),
			rules: 1,
		},
		{
			name:     "native settings left empty",
			document: settingsWith("defcheck", map[string]any{}),
			rules:    0,
		},
		{
			name:     "native settings null",
			document: settingsWith("defcheck", nil),
			rules:    0,
		},
		{
			name: "key with a dot in another linter's settings",
			document: map[string]any{"linters": map[string]any{"settings": map[string]any{
				"defcheck": rules,
				"gosec": map[string]any{"config": map[string]any{
					"G104": map[string]any{"github.com/example/lib": []any{"Close"}},
				}},
			}}},
			rules: 1,
		},
		{
			name:     "plugin with empty settings",
			document: pluginWith(map[string]any{"type": "module", "settings": map[string]any{}}),
			rules:    0,
		},
		{
			name:     "plugin with no settings",
			document: pluginWith(map[string]any{"type": "module"}),
			rules:    0,
		},
		{
			name: "plugins in a list",
			document: map[string]any{"linters": map[string]any{"settings": map[string]any{
				"custom": []any{
					map[string]any{"defcheck": map[string]any{"type": "module"}},
					nil,
					map[string]any{"defcheck": map[string]any{"type": "module", "settings": rules}},
				},
			}}},
			rules: 1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := fileOf(t, test.document)
			config, setup, err := Read[defcheck.Config](path, "defcheck")
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if _, err := LoadingOf(setup, flagsOf(t)); err != nil {
				t.Errorf("LoadingOf: %v", err)
			}
			if len(config.Rules) != test.rules {
				t.Errorf("rules = %v, want %d", config.Rules, test.rules)
			}
			var excluded []string
			for _, rule := range setup.exclusions.rules {
				excluded = append(excluded, rule.String())
			}
			if !slices.Equal(excluded, test.excluded) {
				t.Errorf("exclusion rules = %q, want %q", excluded, test.excluded)
			}
		})
	}
}

// TestReadRefuses refuses what golangci-lint's decoder refuses: a section
// that is not a map, but linters.settings.custom written as a list of maps; a
// plugin that is no module plugin; and the command's own file with a key its
// configuration does not have, which viper never reads.
func TestReadRefuses(t *testing.T) {
	settings := map[string]any{"defcheck": map[string]any{"rules": []any{}}}
	tests := []struct {
		name     string
		document map[string]any
		want     string
	}{
		{
			name:     "run as a text",
			document: map[string]any{"run": "x", "linters": map[string]any{"settings": settings}},
			want:     "run is not a map",
		},
		{
			name:     "run as an empty text",
			document: map[string]any{"run": "", "linters": map[string]any{"settings": settings}},
			want:     "run is not a map",
		},
		{
			name: "run as a list",
			document: map[string]any{
				"run":     []any{"x"},
				"linters": map[string]any{"settings": settings},
			},
			want: "run is not a map",
		},
		{
			name: "exclusions as a text",
			document: map[string]any{
				"linters": map[string]any{"settings": settings, "exclusions": "x"},
			},
			want: "linters.exclusions is not a map",
		},
		{
			name: "exclusions as a list",
			document: map[string]any{
				"linters": map[string]any{"settings": settings, "exclusions": []any{}},
			},
			want: "linters.exclusions is not a map",
		},
		{
			name:     "settings as a text",
			document: map[string]any{"linters": map[string]any{"settings": "x"}},
			want:     "linters.settings is not a map",
		},
		{
			name: "custom as a text",
			document: map[string]any{
				"linters": map[string]any{"settings": map[string]any{"custom": ""}},
			},
			want: "linters.settings.custom is not a map",
		},
		{
			name: "custom as a list of a text",
			document: map[string]any{
				"linters": map[string]any{"settings": map[string]any{"custom": []any{"x"}}},
			},
			want: "linters.settings.custom[0] is not a map",
		},
		{
			name:     "plugin as a text",
			document: pluginWith("x"),
			want:     "linters.settings.custom.defcheck is not a map",
		},
		{
			name:     "plugin as a list",
			document: pluginWith([]any{}),
			want:     "linters.settings.custom.defcheck is not a map",
		},
		{
			name:     "linters holding only empty maps",
			document: exclusionsWith(map[string]any{"paths": map[string]any{}}),
			want:     "the golangci-lint configuration has no defcheck settings",
		},
		{
			name:     "plugin built from a path",
			document: pluginWith(map[string]any{"path": "defcheck.so"}),
			want:     "the golangci-lint configuration has no defcheck settings",
		},
		{
			name:     "plugin of no type and no path",
			document: pluginWith(map[string]any{"settings": map[string]any{"rules": []any{}}}),
			want:     `custom linter "defcheck": path is required`,
		},
		{
			name:     "module plugin with a path",
			document: pluginWith(map[string]any{"type": "module", "path": "defcheck.so"}),
			want:     `custom linter "defcheck": path not supported with module type`,
		},
		{
			name:     "key written with a dot",
			document: map[string]any{"run.tests": false, "linters": map[string]any{"settings": settings}},
			want:     "run.tests is written with a dot: write it nested",
		},
		{
			name:     "own file with an empty key",
			document: map[string]any{"rules": []any{}, "extra": map[string]any{}},
			want:     `json: unknown field "extra"`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := fileOf(t, test.document)
			_, _, err := Read[defcheck.Config](path, "defcheck")
			if want := path + ": " + test.want; err == nil || err.Error() != want {
				t.Errorf("Read error = %v, want %q", err, want)
			}
		})
	}
}

// TestLoadingOfNamesTheFile names the file in a refusal of what its run
// section writes, and not in that of a flag, which replaces its key unread.
func TestLoadingOfNamesTheFile(t *testing.T) {
	tests := []struct {
		name  string
		run   map[string]any
		flags []string
		want  error
		named bool
	}{
		{name: "tests", run: map[string]any{"tests": "sometimes"}, want: errRunTests, named: true},
		{
			name:  "build tags",
			run:   map[string]any{"build-tags": map[string]any{"a": "b"}},
			want:  errBuildTags,
			named: true,
		},
		{
			name:  "mode in the file",
			run:   map[string]any{"modules-download-mode": "x"},
			want:  errMode,
			named: true,
		},
		{
			name:  "mode on the command line",
			run:   nil,
			flags: []string{"--modules-download-mode=x"},
			want:  errMode,
			named: false,
		},
		{
			name:  "tests the flag replaces",
			run:   map[string]any{"tests": "sometimes"},
			flags: []string{"--tests=false"},
			want:  nil,
			named: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			document := map[string]any{"linters": map[string]any{
				"settings": map[string]any{"defcheck": map[string]any{"rules": []any{}}},
			}}
			if test.run != nil {
				document["run"] = test.run
			}
			path := fileOf(t, document)
			_, setup, err := Read[defcheck.Config](path, "defcheck")
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			_, err = LoadingOf(setup, flagsOf(t, test.flags...))
			switch {
			case test.want == nil && err != nil:
				t.Errorf("LoadingOf: %v", err)
			case test.want == nil:
			case !errors.Is(err, test.want):
				t.Errorf("LoadingOf error = %v, want %v", err, test.want)
			case strings.HasPrefix(err.Error(), path+": ") != test.named:
				t.Errorf("LoadingOf error = %v, naming %s: %v", err, path, test.named)
			}
		})
	}
}

// TestFilterNamesTheFile names the file in a refusal of the base its
// run.relative-path-mode names: gitroot outside a git repository, read in
// the working directory.
func TestFilterNamesTheFile(t *testing.T) {
	path := fileOf(t, map[string]any{
		"run": map[string]any{"relative-path-mode": "gitroot"},
		"linters": map[string]any{
			"settings": map[string]any{"defcheck": map[string]any{"rules": []any{}}},
		},
	})
	t.Chdir(filepath.Dir(path))
	_, setup, err := Read[defcheck.Config](path, "defcheck")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if _, err := setup.filter("defcheck"); err == nil || !strings.HasPrefix(err.Error(), path+": ") {
		t.Errorf("filter error = %v, want one naming %s", err, path)
	}
}

// exclusionsWith is a golangci-lint configuration whose linters.exclusions is
// exclusions.
func exclusionsWith(exclusions map[string]any) map[string]any {
	return map[string]any{"linters": map[string]any{"exclusions": exclusions}}
}

// settingsWith is a golangci-lint configuration whose
// linters.settings.<linter> is settings.
func settingsWith(linter string, settings any) map[string]any {
	return map[string]any{"linters": map[string]any{"settings": map[string]any{
		linter: settings,
	}}}
}

// pluginWith is a golangci-lint configuration whose
// linters.settings.custom.defcheck is plugin.
func pluginWith(plugin any) map[string]any {
	return map[string]any{"linters": map[string]any{"settings": map[string]any{
		"custom": map[string]any{"defcheck": plugin},
	}}}
}

// fileOf is the path of a .golangci.yml in a directory of its own that holds
// document.
func fileOf(t *testing.T, document map[string]any) string {
	t.Helper()
	content, err := yaml.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), ".golangci.yml")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// flagsOf is the flags of a command, parsed from written.
func flagsOf(t *testing.T, written ...string) *pflag.FlagSet {
	t.Helper()
	flags := pflag.NewFlagSet("defcheck", pflag.ContinueOnError)
	addFlags(flags)
	if err := flags.Parse(written); err != nil {
		t.Fatal(err)
	}
	return flags
}

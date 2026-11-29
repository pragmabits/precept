package driver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	errRunTests  = errors.New("run.tests is neither true nor false")
	errCaseKeys  = errors.New("keys differ only in case")
	errBuildTags = errors.New("run.build-tags is not a list of build tags")
	// errNoPath and errModuleWithPath are golangci-lint's refusals of a custom
	// linter (CustomLinterSettings.Validate), with its text.
	errNoPath         = errors.New("path is required")
	errModuleWithPath = errors.New("path not supported with module type")
)

// bound is the keys the commands read that golangci-lint binds to a flag
// (AddFlagAndBind, pkg/commands/flagsets.go): viper hands them over as the
// file writes them, a map included, where it leaves out any other key that
// holds no value. A null one takes the flag's default, which the decoders give
// a key left empty.
var bound = []string{"run.tests", "run.modules-download-mode"}

// Setup is what a golangci-lint configuration says of how a command runs,
// besides the rules: which findings it drops, decoded where the file is read,
// with the base their paths are read from, and the run section, kept as the
// file wrote it, since a flag written on the command line replaces its key,
// which is then not read (LoadingOf). A refusal of what the file writes names
// its path. The command's own file says nothing: its setup drops the findings
// in generated files as strict does, and no other.
type Setup struct {
	Generated  Generated
	exclusions exclusions
	relative   relativeTo
	path       string
	directory  string
	section    map[string]any
}

// Read decodes the file into T the way a module plugin decodes its settings:
// through JSON, refusing a key T does not have. The file is the command's own,
// T at its top, or a golangci-lint configuration carrying T in the settings of
// linter, native or as a module plugin. Read also returns what the
// golangci-lint configuration says of how the command runs.
func Read[T any](path, linter string) (T, Setup, error) {
	var config T
	content, err := os.ReadFile(path)
	if err != nil {
		return config, Setup{}, err
	}
	var document map[string]any
	if err := yaml.Unmarshal(content, &document); err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	document, err = folded(document)
	if err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	settings, golangci, err := settingsOf(document, linter)
	if err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	setup, err := setupOf(path, golangci)
	if err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, Setup{}, fmt.Errorf("%s: %w", path, err)
	}
	return config, setup, nil
}

// setupOf is what golangci, the golangci-lint configuration at path, says of
// how a command runs, and what the command's own file at path says when
// golangci is nil.
func setupOf(path string, golangci map[string]any) (Setup, error) {
	generated, err := generatedOf(golangci)
	if err != nil {
		return Setup{}, err
	}
	excluded, err := exclusionsOf(golangci)
	if err != nil {
		return Setup{}, err
	}
	section, err := sectionOf(golangci, "run")
	if err != nil {
		return Setup{}, err
	}
	relative, err := relativeOf(section["relative-path-mode"])
	if err != nil {
		return Setup{}, err
	}
	directory, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return Setup{}, err
	}
	return Setup{
		Generated:  generated,
		exclusions: excluded,
		relative:   relative,
		path:       path,
		directory:  directory,
		section:    section,
	}, nil
}

// filter is what drops a finding of linter as s says, with the paths read
// from the base s names.
func (s Setup) filter(linter string) (filter, error) {
	base, err := s.relative.base(s.directory)
	if err != nil {
		return filter{}, s.refusal(err)
	}
	return filter{
		linter:     linter,
		base:       base,
		generated:  s.Generated,
		exclusions: s.exclusions,
	}, nil
}

// refusal is err, a refusal of what the file of s writes, named by its path as
// Read names it; nil when err is.
func (s Setup) refusal(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", s.path, err)
}

// folded is section with the keys of its maps in lower case, at any depth but
// inside a list, as viper folds the configuration golangci-lint reads. Two
// keys that fold alike are refused: viper keeps either, as its map happens to
// iterate.
func folded(section map[string]any) (map[string]any, error) {
	result := make(map[string]any, len(section))
	written := make(map[string]string, len(section))
	for _, key := range slices.Sorted(maps.Keys(section)) {
		lower := strings.ToLower(key)
		if other, taken := written[lower]; taken {
			return nil, fmt.Errorf("%w: %s and %s", errCaseKeys, other, key)
		}
		value := section[key]
		if nested, isMap := value.(map[string]any); isMap {
			inner, err := folded(nested)
			if err != nil {
				return nil, err
			}
			value = inner
		}
		written[lower] = key
		result[lower] = value
	}
	return result, nil
}

// settingsOf finds what the command reads in a document: the rules, in the
// document itself or in the settings of linter in a golangci-lint
// configuration, native or as a module plugin, and the golangci-lint
// configuration itself, when the document is one, as viper hands it over. A
// document is a golangci-lint configuration when its linters is a map, and its
// native settings are written when linters.settings has linter as a key, even
// empty or null, both told before viper's flattening can leave them out:
// golangci-lint hands a native linter whose settings viper left out its
// defaults, here the zero configuration. A configuration carrying both
// settings is refused: golangci-lint applies the plugin's, and the command
// would have to pick one the file does not name.
func settingsOf(document map[string]any, linter string) (any, map[string]any, error) {
	linters, isGolangci := document["linters"].(map[string]any)
	if !isGolangci {
		return document, nil, nil
	}
	written, _ := linters["settings"].(map[string]any)
	_, isNative := written[linter]
	golangci, err := flattened(document, "", pathsRead(linter))
	if err != nil {
		return nil, nil, err
	}
	settings, err := sectionOf(golangci, "linters", "settings")
	if err != nil {
		return nil, nil, err
	}
	plugin, isPlugin, err := pluginOf(settings, linter)
	if err != nil {
		return nil, nil, err
	}
	native := settings[linter]
	switch {
	case isNative && isPlugin:
		return nil, nil, fmt.Errorf(
			"the golangci-lint configuration has both native and module plugin %s settings",
			linter,
		)
	case isNative:
		return native, golangci, nil
	case isPlugin:
		return plugin, golangci, nil
	}
	return nil, nil, fmt.Errorf("the golangci-lint configuration has no %s settings", linter)
}

// pluginOf is the settings of linter as a module plugin, in settings, the
// linters.settings of a golangci-lint configuration, and whether the
// configuration has linter as one: it writes its settings, or names it of type
// module, the one custom linter golangci-lint builds from a module, and hands
// nil settings when none are left (builder_plugin_module.go). A custom linter
// of no type module and no path, or of type module with a path, is refused, as
// golangci-lint refuses it (CustomLinterSettings.Validate).
func pluginOf(settings map[string]any, linter string) (any, bool, error) {
	custom, err := customOf(settings["custom"])
	if err != nil {
		return nil, false, err
	}
	plugin, err := mapOf(custom[linter], "linters.settings.custom."+linter)
	if err != nil || plugin == nil {
		return nil, false, err
	}
	written, isWritten := plugin["settings"]
	kind, _ := text(plugin["type"])
	path, _ := text(plugin["path"])
	switch {
	case kind == "module" && path != "":
		return nil, false, fmt.Errorf("custom linter %q: %w", linter, errModuleWithPath)
	case kind != "module" && path == "":
		return nil, false, fmt.Errorf("custom linter %q: %w", linter, errNoPath)
	}
	return written, isWritten || kind == "module", nil
}

// customOf reads linters.settings.custom as golangci-lint decodes a map,
// weakly typed: a list of maps as one map, merged in order, a later linter
// replacing an earlier one of its name, and a null element skipped
// (decodeMapFromSlice).
func customOf(value any) (map[string]any, error) {
	list, isList := value.([]any)
	if !isList {
		return mapOf(value, "linters.settings.custom")
	}
	merged := make(map[string]any)
	for index, element := range list {
		single, err := mapOf(element, fmt.Sprintf("linters.settings.custom[%d]", index))
		if err != nil {
			return nil, err
		}
		maps.Copy(merged, single)
	}
	return merged, nil
}

// sectionOf is the map at path in document, nil when a key of path is left
// out, and refused when a key holds anything else, as golangci-lint's decoder
// refuses a struct it is not handed a map for.
func sectionOf(document map[string]any, path ...string) (map[string]any, error) {
	section := document
	for index, key := range path {
		var err error
		section, err = mapOf(section[key], strings.Join(path[:index+1], "."))
		if err != nil || section == nil {
			return nil, err
		}
	}
	return section, nil
}

// mapOf is value as a map, nil when value is, and refused by name when value
// is anything else.
func mapOf(value any, name string) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	section, isMap := value.(map[string]any)
	if !isMap {
		return nil, fmt.Errorf("%s is not a map", name)
	}
	return section, nil
}

// testsOf reads run.tests as golangci-lint decodes it, a boolean, with a key
// left empty true, the default of the --tests flag that binds the key.
func testsOf(value any) (bool, error) {
	tests, isBoolean := booleanOf(value, true)
	if !isBoolean {
		return false, errRunTests
	}
	return tests, nil
}

// tagsOf reads run.build-tags as golangci-lint decodes it, a list of texts:
// a text split at its commas, and the empty text no tag.
func tagsOf(value any) ([]string, error) {
	tags, isList := listOf(value)
	if !isList {
		return nil, errBuildTags
	}
	return tags, nil
}

// modeOf reads run.modules-download-mode as golangci-lint decodes it: a text,
// weakly typed, or no mode when the key is left empty.
func modeOf(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	mode, isText := text(value)
	if !isText {
		return "", errMode
	}
	return mode, nil
}

// booleanOf reads value as golangci-lint's decoder reads a boolean, weakly
// typed: a text as strconv.ParseBool reads it, with the empty text false, a
// number as whether it is not zero, and a key left empty as unwritten. It
// returns false when value is no boolean.
func booleanOf(value any, unwritten bool) (bool, bool) {
	switch typed := value.(type) {
	case nil:
		return unwritten, true
	case bool:
		return typed, true
	case int:
		return typed != 0, true
	case int64:
		return typed != 0, true
	case uint64:
		return typed != 0, true
	case float64:
		return typed != 0, true
	case string:
		if typed == "" {
			return false, true
		}
		parsed, err := strconv.ParseBool(typed)
		return parsed, err == nil
	}
	return false, false
}

// listOf reads a list of texts as golangci-lint decodes it, weakly typed: a
// text split at its commas, with the empty text no element; a list of values
// read as text, an empty element as the empty text; an empty map, or a key
// left empty, as no element; and another single value as a list of one.
func listOf(value any) ([]string, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, true
	case string:
		if typed == "" {
			return nil, true
		}
		return strings.Split(typed, ","), true
	case map[string]any:
		return nil, len(typed) == 0
	case []any:
		texts := make([]string, 0, len(typed))
		for _, element := range typed {
			single, isText := text(element)
			if element != nil && !isText {
				return nil, false
			}
			texts = append(texts, single)
		}
		return texts, true
	}
	single, isText := text(value)
	return []string{single}, isText
}

// text reads value as golangci-lint's decoder reads a text, weakly typed: a
// boolean as 1 or 0, and a number by its decimal digits.
func text(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case bool:
		if typed {
			return "1", true
		}
		return "0", true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case uint64:
		return strconv.FormatUint(typed, 10), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	}
	return "", false
}

// flattened is document, a golangci-lint configuration at prefix, as viper
// hands it to the decoder (AllSettings, viper.go): a null is left out, and so
// is a key holding nothing but empty maps and nulls, at any depth, but for a
// key of bound, handed over as the file writes it; a list is a value, nothing
// in it flattened. A key written with a dot that lies inside one of the paths
// read, or holds one, is refused: viper reads it as the keys it names, which
// the command would miss. One elsewhere is kept as it is written.
func flattened(document map[string]any, prefix string, read []string) (map[string]any, error) {
	result := make(map[string]any, len(document))
	for _, key := range slices.Sorted(maps.Keys(document)) {
		path := prefix + key
		if strings.Contains(key, ".") && slices.ContainsFunc(read, func(root string) bool {
			return overlaps(path, root)
		}) {
			return nil, fmt.Errorf("%s is written with a dot: write it nested", path)
		}
		value := document[key]
		nested, isMap := value.(map[string]any)
		switch {
		case value == nil:
		case slices.Contains(bound, path) || !isMap:
			result[key] = value
		default:
			inner, err := flattened(nested, path+".", read)
			if err != nil {
				return nil, err
			}
			if len(inner) > 0 {
				result[key] = inner
			}
		}
	}
	return result, nil
}

// pathsRead is the paths of a golangci-lint configuration the command of
// linter reads: the run section, linters.exclusions, and the settings of
// linter, native or as a custom linter.
func pathsRead(linter string) []string {
	return []string{
		"run",
		"linters.exclusions",
		"linters.settings." + linter,
		"linters.settings.custom." + linter,
	}
}

// overlaps is whether path, a key as viper splits it at its dots, lies inside
// root or holds it.
func overlaps(path, root string) bool {
	return strings.HasPrefix(path+".", root+".") || strings.HasPrefix(root+".", path+".")
}

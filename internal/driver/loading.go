package driver

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/pflag"
	"golang.org/x/tools/go/packages"
)

var errMode = errors.New("the modules download mode is neither mod, readonly nor vendor")

// The flags that write over the run section of a golangci-lint configuration.
const (
	flagTests        = "tests"
	flagBuildTags    = "build-tags"
	flagDownloadMode = "modules-download-mode"
)

// testVariant matches the ID go/packages gives the test variant of a package,
// "p [q.test]": the package, p, and the package whose test binary it is built
// for, q, whose test main is q.test.
var testVariant = regexp.MustCompile(`^(.*) \[(.*)\.test\]`)

// Loading is how the packages are loaded, as the run section of a
// golangci-lint configuration says: with their tests or without them, under
// the build tags, and in the modules download mode.
type Loading struct {
	Tests        bool
	BuildTags    []string
	DownloadMode string
}

// LoadingOf is the load that the run section of a golangci-lint
// configuration and the command line ask for, as golangci-lint reads them. A
// flag written on the command line replaces its key, which is then not read
// from the file, as viper takes a changed flag first; --build-tags adds to
// run.build-tags, which is read either way; and a key neither writes keeps its
// default. The mode is checked once it is settled. A refusal of what the file
// writes names the file, and that of a flag does not. The command's own file
// has no run section.
func LoadingOf(setup Setup, flags *pflag.FlagSet) (Loading, error) {
	tests, err := testsFrom(setup, flags)
	if err != nil {
		return Loading{}, err
	}
	tags, err := tagsFrom(setup, flags)
	if err != nil {
		return Loading{}, err
	}
	mode, err := modeFrom(setup, flags)
	if err != nil {
		return Loading{}, err
	}
	return Loading{Tests: tests, BuildTags: tags, DownloadMode: mode}, nil
}

// Config is what go/packages loads with in mode: the tests, and the build
// flags golangci-lint passes go (makeBuildFlags, pkg/lint/package.go), but
// -buildvcs=false, which go/packages passes itself.
func (l Loading) Config(mode packages.LoadMode) *packages.Config {
	var flags []string
	if len(l.BuildTags) > 0 {
		flags = append(flags, "-tags", strings.Join(l.BuildTags, " "))
	}
	if l.DownloadMode != "" {
		flags = append(flags, "-mod="+l.DownloadMode)
	}
	return &packages.Config{Mode: mode, Tests: l.Tests, BuildFlags: flags}
}

// testsFrom is whether the tests load: as --tests says when it is written,
// and as run.tests does otherwise.
func testsFrom(setup Setup, flags *pflag.FlagSet) (bool, error) {
	if flags.Changed(flagTests) {
		return flags.GetBool(flagTests)
	}
	tests, err := testsOf(setup.section[flagTests])
	return tests, setup.refusal(err)
}

// tagsFrom is the build tags: those of run.build-tags, read either way, and
// those --build-tags adds.
func tagsFrom(setup Setup, flags *pflag.FlagSet) ([]string, error) {
	tags, err := tagsOf(setup.section[flagBuildTags])
	if err != nil || !flags.Changed(flagBuildTags) {
		return tags, setup.refusal(err)
	}
	added, err := flags.GetStringSlice(flagBuildTags)
	return append(tags, added...), err
}

// modeFrom is the modules download mode, as --modules-download-mode says when
// it is written, and as run.modules-download-mode does otherwise, checked once
// it is settled.
func modeFrom(setup Setup, flags *pflag.FlagSet) (string, error) {
	if flags.Changed(flagDownloadMode) {
		mode, err := flags.GetString(flagDownloadMode)
		if err != nil {
			return "", err
		}
		return mode, validMode(mode)
	}
	mode, err := modeOf(setup.section[flagDownloadMode])
	if err == nil {
		err = validMode(mode)
	}
	return mode, setup.refusal(err)
}

// validMode refuses a modules download mode that is none of go's.
func validMode(mode string) error {
	if !slices.Contains([]string{"", "mod", "readonly", "vendor"}, mode) {
		return fmt.Errorf("%w: %s", errMode, mode)
	}
	return nil
}

// addFlags adds to flags the flags that write over the run section of a
// golangci-lint configuration, which LoadingOf reads.
func addFlags(flags *pflag.FlagSet) {
	flags.Bool(flagTests, true, "analyze the test files too")
	flags.StringSlice(flagBuildTags, nil, "build tags")
	flags.String(flagDownloadMode, "", "the modules download mode")
}

// split separates packages loaded with their tests into plain, the packages
// as they build without their tests, and analyzed, what golangci-lint
// analyzes: the test variant of a package in place of the package, whose
// files it holds, and no test main that go test generates. A pass over the
// test main would see what testing imports, and bind rules no package of the
// project can. A test main is one a loaded test variant is built for: a main
// package of the project whose import path ends in .test is analyzed, where
// golangci-lint drops it.
func split(loaded []*packages.Package) (plain, analyzed []*packages.Package) {
	variants := make(map[string]bool)
	tested := make(map[string]bool)
	mains := make(map[string]bool)
	for _, current := range loaded {
		match := testVariant.FindStringSubmatch(current.ID)
		if match == nil {
			continue
		}
		variants[current.ID] = true
		tested[match[1]] = true
		mains[match[2]+".test"] = true
	}
	for _, current := range loaded {
		switch {
		case variants[current.ID]:
			analyzed = append(analyzed, current)
		case current.Name == "main" && mains[current.PkgPath]:
		case tested[current.PkgPath]:
			plain = append(plain, current)
		default:
			plain = append(plain, current)
			analyzed = append(analyzed, current)
		}
	}
	return plain, analyzed
}

// loadErrors joins the distinct errors of the packages and of what they
// import. An error with no position, such as an import cycle, is named by its
// package.
func loadErrors(loaded []*packages.Package) error {
	var problems []error
	seen := make(map[string]bool)
	packages.Visit(loaded, nil, func(current *packages.Package) {
		for _, problem := range current.Errors {
			found := error(problem)
			if problem.Pos == "" {
				found = fmt.Errorf("%s: %s", current.ID, problem.Msg)
			}
			if seen[found.Error()] {
				continue
			}
			seen[found.Error()] = true
			problems = append(problems, found)
		}
	})
	return errors.Join(problems...)
}

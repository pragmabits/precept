package driver

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/analysis"

	"github.com/pragmabits/precept/defcheck"
)

// TestVetTests reads the run section under go vet: run.tests as the command
// reads it, and run.build-tags refused when it names a tag. A blank tag, which
// go reads as no tag, names none.
func TestVetTests(t *testing.T) {
	tests := []struct {
		name    string
		section map[string]any
		want    bool
		refusal string
	}{
		{name: "no run section", section: nil, want: true},
		{name: "tests", section: map[string]any{"tests": false}, want: false},
		{
			name:    "invalid tests",
			section: map[string]any{"tests": "sometimes"},
			refusal: errRunTests.Error(),
		},
		{name: "empty build tags", section: map[string]any{"build-tags": ""}, want: true},
		{name: "empty tags", section: map[string]any{"build-tags": ","}, want: true},
		{name: "empty tag", section: map[string]any{"build-tags": []any{""}}, want: true},
		{name: "blank tag", section: map[string]any{"build-tags": []any{" "}}, want: true},
		{
			name:    "a tag among empty ones",
			section: map[string]any{"build-tags": []any{"", "precept"}},
			refusal: "run.build-tags cannot be applied under go vet: " +
				"pass -tags to go vet, with a configuration that writes no tag",
		},
		{
			name:    "invalid build tags",
			section: map[string]any{"build-tags": map[string]any{"a": "b"}},
			refusal: errBuildTags.Error(),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := vetTests(Setup{section: test.section})
			switch {
			case test.refusal != "" && (err == nil || err.Error() != test.refusal):
				t.Errorf("vetTests(%v) error = %v, want %q", test.section, err, test.refusal)
			case test.refusal == "" && (err != nil || got != test.want):
				t.Errorf("vetTests(%v) = %v, %v, want %v", test.section, got, err, test.want)
			}
		})
	}
}

// TestVetTool tells what go vet hands a vet tool, -V=full, -flags, or flags
// and then the .cfg file of a package, from a command line.
func TestVetTool(t *testing.T) {
	tests := []struct {
		name      string
		arguments []string
		want      bool
	}{
		{name: "version", arguments: []string{"-V=full"}, want: true},
		{name: "flags", arguments: []string{"-flags"}, want: true},
		{name: "package", arguments: []string{"-config=/rules.yml", "/vet/a.cfg"}, want: true},
		{name: "no argument", arguments: nil, want: false},
		{name: "packages", arguments: []string{"-c", "rules.yml", "./..."}, want: false},
		{name: "package named .cfg", arguments: []string{"-c", "rules.yml", "a.cfg"}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := VetTool(test.arguments); got != test.want {
				t.Errorf("VetTool(%q) = %v, want %v", test.arguments, got, test.want)
			}
		})
	}
}

// TestVetAnalyzerRequiresConfig refuses a run of the tool without -config.
func TestVetAnalyzerRequiresConfig(t *testing.T) {
	_, err := vetAnalyzer[struct{}]("", "defcheck", nil)
	if want := "-config is required"; err == nil || err.Error() != want {
		t.Errorf("vetAnalyzer error = %v, want %q", err, want)
	}
}

// TestVetRunWarns warns, under go vet, of a file a finding is placed in that
// cannot be read to tell whether it is generated, and drops no finding, as
// golangci-lint's processIssues does when a processor fails.
func TestVetRunWarns(t *testing.T) {
	directory := t.TempDir()
	files := token.NewFileSet()
	source := "package a\n\n//line missing.go:1\nvar name = 1\n"
	file, err := parser.ParseFile(files, filepath.Join(directory, "a.go"), source, 0)
	if err != nil {
		t.Fatal(err)
	}
	position := file.Decls[0].Pos()
	analyzer := &analysis.Analyzer{
		Name: "defcheck",
		Doc:  "reports the declaration of the file",
		Run: func(pass *analysis.Pass) (any, error) {
			pass.Report(analysis.Diagnostic{Pos: position, Message: "name is forbidden"})
			return nil, nil
		},
	}
	var reported []analysis.Diagnostic
	pass := &analysis.Pass{
		Analyzer: analyzer,
		Fset:     files,
		Files:    []*ast.File{file},
		Report: func(diagnostic analysis.Diagnostic) {
			reported = append(reported, diagnostic)
		},
	}
	tool := vetting{
		analyzer: analyzer,
		filter:   filter{linter: "defcheck", base: directory, generated: GeneratedStrict},
		tests:    true,
	}
	warnings := stderrOf(t, func() {
		if _, err := tool.run(pass); err != nil {
			t.Error(err)
		}
	})
	if len(reported) != 1 {
		t.Errorf("reported %v, want the finding", reported)
	}
	missing := filepath.Join(directory, "missing.go")
	if !strings.HasPrefix(warnings, "defcheck: ") || !strings.Contains(warnings, missing) {
		t.Errorf("stderr = %q, want a warning of %s", warnings, missing)
	}
}

// TestStderrOf reads all write prints, however much it is: the pipe is read
// while write writes, past what the pipe holds.
func TestStderrOf(t *testing.T) {
	want := strings.Repeat("a", 128<<10)
	returned := make(chan string, 1)
	go func() {
		returned <- stderrOf(t, func() {
			fmt.Fprint(os.Stderr, want)
		})
	}()
	select {
	case got := <-returned:
		if got != want {
			t.Errorf("stderrOf = %d bytes, want %d", len(got), len(want))
		}
	case <-time.After(5 * time.Second):
		t.Error("stderrOf did not return")
	}
}

// TestVetAnalyzerNamesTheFile names the file in a refusal of its run section
// under go vet.
func TestVetAnalyzerNamesTheFile(t *testing.T) {
	path := fileOf(t, map[string]any{
		"run": map[string]any{"build-tags": []any{"precept"}},
		"linters": map[string]any{
			"settings": map[string]any{"defcheck": map[string]any{"rules": []any{}}},
		},
	})
	_, err := vetAnalyzer(path, "defcheck", defcheck.New)
	if want := path + ": " + errVetBuildTags.Error(); err == nil || err.Error() != want {
		t.Errorf("vetAnalyzer error = %v, want %q", err, want)
	}
}

// stderrOf is what write prints to os.Stderr, read while write writes, so
// that write never waits on a full pipe.
func stderrOf(t *testing.T, write func()) string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan string, 1)
	go func() {
		printed, err := io.ReadAll(reader)
		if err != nil {
			t.Error(err)
		}
		read <- string(printed)
	}()
	saved := os.Stderr
	os.Stderr = writer
	defer func() { os.Stderr = saved }()
	// Closes the pipe, ending the read, when write ends the test; closing it a
	// second time changes nothing.
	defer writer.Close()
	write()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return <-read
}

package driver

import (
	"go/parser"
	"go/token"
	"testing"
)

// TestSilenceOf reads a //nolint directive as golangci-lint's NolintFilter
// reads it: all among the linters it names silences every linter, and a name
// is read in lower case.
func TestSilenceOf(t *testing.T) {
	tests := []struct {
		name     string
		comment  string
		silenced bool
	}{
		{name: "all among the linters", comment: "//nolint:other,all", silenced: true},
		{name: "another linter", comment: "//nolint:other", silenced: false},
		{name: "this linter in capitals", comment: "//nolint:other,DEFCHECK", silenced: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			files := token.NewFileSet()
			source := "package a\n\nvar name = 1 " + test.comment + "\n"
			file, err := parser.ParseFile(files, "a.go", source, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			group := file.Comments[0]
			found, isDirective := silenceOf(files, group, group.List[0].Text)
			if !isDirective {
				t.Fatalf("silenceOf(%q) is no directive", test.comment)
			}
			if found.covers(3, "defcheck") != test.silenced {
				t.Errorf("%q silences defcheck: %v, want %v", test.comment, !test.silenced, test.silenced)
			}
		})
	}
}

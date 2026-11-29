package driver

import (
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestLoadErrors returns each distinct error of the packages once, in the
// order they are visited: an error at a position as it is, and one without a
// position after the ID of its package.
func TestLoadErrors(t *testing.T) {
	located := packages.Error{Pos: "a.go:1:1", Msg: "undefined: name", Kind: packages.TypeError}
	unlocated := packages.Error{Msg: "no Go files", Kind: packages.ListError}
	loaded := []*packages.Package{
		{ID: "a", Errors: []packages.Error{located, unlocated}},
		{ID: "b", Errors: []packages.Error{located, unlocated}},
	}
	want := "a.go:1:1: undefined: name\na: no Go files\nb: no Go files"
	if err := loadErrors(loaded); err == nil || err.Error() != want {
		t.Errorf("loadErrors = %v, want %q", err, want)
	}
}

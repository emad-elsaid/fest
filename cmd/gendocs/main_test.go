package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// The generator must accept the real package and produce a page that mentions
// the core declarations, the manager interface and its own regeneration note.
func TestRenderPageFromSource(t *testing.T) {
	data, err := buildPage("../..")
	if err != nil {
		t.Fatal(err)
	}

	html, err := renderPage(data)
	if err != nil {
		t.Fatal(err)
	}

	for _, needle := range []string{
		"fest.Package(pkgs ...string)",
		"fest.Hostname(name string)",
		"fest.Sysctl(pairs ...string)",
		"fest.IgnorePackage(pkgs ...string)",
		"fest.Register(m Manager)",
		"<code>Manager</code>",
		`<a href="https://pkg.go.dev/github.com/emad-elsaid/fest">pkg.go.dev</a>`,
	} {
		if !strings.Contains(html, needle) {
			t.Errorf("generated page is missing %q", needle)
		}
	}
}

// Typed const blocks belong to their type in go/doc: the resource names must
// ride along with ResourceName, the phases with CommandPhase.
func TestTypedConstsRideWithTheirType(t *testing.T) {
	data, err := buildPage("../..")
	if err != nil {
		t.Fatal(err)
	}

	foundResourceName, foundCommandPhase := false, false
	for _, typ := range data.Types {
		switch typ.Name {
		case "ResourceName":
			foundResourceName = true
			if !slices.ContainsFunc(typ.Consts, func(b constBlock) bool { return slices.Contains(b.Names, "ResourcePackages") }) {
				t.Errorf("ResourceName entry must list the resource constants, got %v", typ.Consts)
			}
		case "CommandPhase":
			foundCommandPhase = true
			if !slices.ContainsFunc(typ.Consts, func(b constBlock) bool { return slices.Contains(b.Names, "PhaseBeforeApply") }) {
				t.Errorf("CommandPhase entry must list the phase constants, got %v", typ.Consts)
			}
		}
	}
	if !foundResourceName || !foundCommandPhase {
		t.Fatalf("expected ResourceName and CommandPhase types, found %v/%v", foundResourceName, foundCommandPhase)
	}
}

// The Manager interface must show its method set; go/doc keeps interface
// methods in the declaration, not in Type.Methods.
func TestInterfacesRenderTheirMethodSet(t *testing.T) {
	data, err := buildPage("../..")
	if err != nil {
		t.Fatal(err)
	}

	for _, typ := range data.Types {
		if typ.Name == "Manager" && !strings.Contains(typ.Interface, "ListInstalled") {
			t.Errorf("Manager interface must render its methods, got %q", typ.Interface)
		}
	}
}

// The committed page must be exactly what the generator produces today, so
// staleness fails locally and not only in CI.
func TestCommittedPageIsCurrent(t *testing.T) {
	data, err := buildPage("../..")
	if err != nil {
		t.Fatal(err)
	}
	html, err := renderPage(data)
	if err != nil {
		t.Fatal(err)
	}

	committed, err := os.ReadFile("../../docs/api.html")
	if err != nil {
		t.Fatal(err)
	}
	if html != string(committed) {
		t.Error("docs/api.html is stale; regenerate with go run ./cmd/gendocs")
	}
}

// A stray exported function must fail the build instead of shipping undocumented.
// Mutating the groups table precludes t.Parallel for this suite.
func TestBuildPageRejectsUncategorizedFuncs(t *testing.T) {
	original := groups
	groups = []group{{title: "Packages", funcs: []string{"Package"}}}
	t.Cleanup(func() { groups = original })

	_, err := buildPage("../..")
	if err == nil {
		t.Fatal("uncategorized exported functions must fail the build")
	}
	if !strings.Contains(err.Error(), "Hostname") {
		t.Errorf("the error must name the uncategorized functions, got: %v", err)
	}
}

// A typo in the group table must fail loudly rather than render an empty row.
func TestBuildPageRejectsUnknownFunc(t *testing.T) {
	original := groups
	groups = []group{{title: "Packages", funcs: []string{"NoSuchFunction"}}}
	t.Cleanup(func() { groups = original })

	if _, err := buildPage("../.."); err == nil {
		t.Fatal("unknown function names must fail the build")
	}
}

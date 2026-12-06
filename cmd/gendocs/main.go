// Command gendocs renders docs/api.html from the fest package source so the
// website's API page can never drift from the code.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/doc"
	"go/parser"
	"go/printer"
	"go/token"
	"html/template"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// group is a named section of the API cheatsheet.
type group struct {
	title string
	funcs []string
}

// groups lists every exported function, in display order. A function that is
// missing from this table fails the build, so new API cannot ship undocumented.
var groups = []group{
	{"Packages", []string{"Package", "PackageGroup", "IgnorePackage"}},
	{"Development tools", []string{"Flatpak", "NpmPackage", "GoPackage", "RubyGem"}},
	{"System configuration", []string{"Timedate", "Locale", "Keyboard", "Hostname", "Sysctl"}},
	{"Services", []string{"SystemService", "SystemTimer", "SystemSocket", "Service", "Timer", "Socket"}},
	{"Users and files", []string{"Group", "SystemFilesDir"}},
	{"Lifecycle hooks", []string{"Before", "After", "OnCommand"}},
	{"Entry point", []string{"Main", "Version"}},
	{"Extending", []string{"Register"}},
}

// funcEntry is one exported declaration function in the cheatsheet.
type funcEntry struct {
	Name      string
	Signature string
	Doc       string
}

// constBlock is one exported const block with its group doc.
type constBlock struct {
	Names []string
	Doc   string
}

// typeEntry is one exported type with its methods, constants and interface shape.
type typeEntry struct {
	Name      string
	Doc       string
	Interface string
	Methods   []string
	Consts    []constBlock
}

// section is a titled group of declaration functions.
type section struct {
	Title   string
	Entries []funcEntry
}

// pageData is everything the generated page shows.
type pageData struct {
	Sections []section
	Types    []typeEntry
	Consts   []constBlock
}

func main() {
	out := flag.String("out", "docs/api.html", "output file")
	src := flag.String("src", ".", "fest package directory")
	flag.Parse()

	if err := run(*src, *out); err != nil {
		fmt.Fprintln(os.Stderr, "gendocs:", err)
		os.Exit(1)
	}
}

// run parses the package, renders the page and writes it to out.
func run(src, out string) error {
	data, err := buildPage(src)
	if err != nil {
		return err
	}
	html, err := renderPage(data)
	if err != nil {
		return err
	}
	return os.WriteFile(out, []byte(html), 0644)
}

// buildPage extracts the exported API from the fest package in dir.
func buildPage(dir string) (pageData, error) {
	files, fset, err := loadPackage(dir)
	if err != nil {
		return pageData{}, err
	}
	docPkg, err := doc.NewFromFiles(fset, files, "github.com/emad-elsaid/fest")
	if err != nil {
		return pageData{}, err
	}

	funcs := make(map[string]doc.Func, len(docPkg.Funcs))
	for _, f := range docPkg.Funcs {
		funcs[f.Name] = *f
	}

	var data pageData
	for _, g := range groups {
		var entries []funcEntry
		for _, name := range g.funcs {
			f, ok := funcs[name]
			if !ok {
				return pageData{}, fmt.Errorf("group %q references unknown exported function %s", g.title, name)
			}
			delete(funcs, name)
			sig, err := signature(fset, f)
			if err != nil {
				return pageData{}, fmt.Errorf("render %s: %w", name, err)
			}
			entries = append(entries, funcEntry{
				Name:      name,
				Signature: sig,
				Doc:       collapse(f.Doc),
			})
		}
		data.Sections = append(data.Sections, section{Title: g.title, Entries: entries})
	}

	if len(funcs) > 0 {
		var names []string
		for name := range funcs {
			names = append(names, name)
		}
		slices.Sort(names)
		return pageData{}, fmt.Errorf("uncategorized exported functions %s: add them to a group in cmd/gendocs", strings.Join(names, ", "))
	}

	// Exported vars are not rendered by this generator; a new one must be a
	// conscious decision (render it, or keep it unexported), never a silent gap.
	for _, v := range docPkg.Vars {
		return pageData{}, fmt.Errorf("exported var %s is not rendered: render it in cmd/gendocs or unexport it", strings.Join(v.Names, ", "))
	}

	for _, typ := range docPkg.Types {
		if len(typ.Vars) > 0 {
			return pageData{}, fmt.Errorf("exported var %s on type %s is not rendered: render it in cmd/gendocs or unexport it", strings.Join(typ.Vars[0].Names, ", "), typ.Name)
		}

		var methods []string
		for _, m := range typ.Methods {
			methods = append(methods, m.Name)
		}
		// Typed const blocks (ResourceName, CommandPhase) belong to their type.
		var consts []constBlock
		for _, c := range typ.Consts {
			consts = append(consts, constBlock{Names: c.Names, Doc: collapse(c.Doc)})
		}
		entry := typeEntry{Name: typ.Name, Doc: collapse(typ.Doc), Methods: methods, Consts: consts}

		// Interface methods live in the type declaration, not in Type.Methods,
		// so the interface itself is rendered for Register-able types.
		if len(typ.Decl.Specs) > 0 {
			if ts, ok := typ.Decl.Specs[0].(*ast.TypeSpec); ok {
				if _, ok := ts.Type.(*ast.InterfaceType); ok {
					var b strings.Builder
					if err := printer.Fprint(&b, fset, ts); err != nil {
						return pageData{}, fmt.Errorf("render %s: %w", typ.Name, err)
					}
					entry.Interface = strings.Join(strings.Fields(b.String()), " ")
				}
			}
		}
		data.Types = append(data.Types, entry)
	}

	for _, c := range docPkg.Consts {
		if c.Doc == "" {
			return pageData{}, fmt.Errorf("exported const block %s has no doc comment; nothing may ship undocumented", strings.Join(c.Names, ", "))
		}
		data.Consts = append(data.Consts, constBlock{Names: c.Names, Doc: collapse(c.Doc)})
	}

	return data, nil
}

// loadPackage parses the non-test Go files of the fest package in dir.
func loadPackage(dir string) ([]*ast.File, *token.FileSet, error) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}

	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
		if err != nil {
			return nil, nil, err
		}
		if file.Name.Name == "fest" {
			files = append(files, file)
		}
	}
	if len(files) == 0 {
		return nil, nil, fmt.Errorf("no package fest in %s", dir)
	}
	return files, fset, nil
}

// signature renders a doc.Func as "Name(params)".
func signature(fset *token.FileSet, f doc.Func) (string, error) {
	var b strings.Builder
	if err := printer.Fprint(&b, fset, f.Decl); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(strings.TrimPrefix(b.String(), "func ")), " "), nil
}

// collapse trims a godoc comment's lines, preserving their line structure.
func collapse(doc string) string {
	var lines []string
	for line := range strings.SplitSeq(doc, "\n") {
		lines = append(lines, strings.TrimRight(line, " \t"))
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// renderPage fills the HTML template.
func renderPage(data pageData) (string, error) {
	tmpl, err := template.New("api").Parse(pageTemplate)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

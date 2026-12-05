package fest

import "github.com/emad-elsaid/types"

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/emad-elsaid/fest/alpm"
	"github.com/emad-elsaid/fest/yay"
	"github.com/samber/lo"
)

// ResourcePackages is the resource name for pacman packages.
const ResourcePackages ResourceName = "Packages"

var packages []string

// Package declares one or more pacman packages to be installed.
// Packages can be from official repositories or AUR.
//
// Example:
//
//	fest.Package("vim", "git", "docker")
func Package(pkgs ...string) { addUnique(&packages, pkgs...) }

// PackageGroup expands pacman package groups into individual packages.
// This queries pacman for all packages in the given groups and adds them.
//
// Example:
//
//	fest.PackageGroup("base-devel")
func PackageGroup(groupNames ...string) {
	for _, groupName := range groupNames {
		names, err := alpm.GroupPackages(groupName)
		if err != nil {
			slog.Warn("failed to query pacman groups", "error", err, "group", groupName)
			continue // Continue with next group instead of returning early
		}

		Package(names...)
	}
}

type pacman struct {
	yayClient *yay.Client

	local     *alpm.DB
	localRead bool
}

// pacmanDBPath resolves the local database path.
var pacmanDBPath = alpm.ConfiguredDBPath

// neverIgnore lists every installed package, including configured IgnorePkg ones.
func neverIgnore(string, []string) bool { return false }

func (p pacman) Wanted() []string { return packages }

func (p pacman) ResourceName() string         { return string(ResourcePackages) }
func (p pacman) Match(want, have string) bool { return want == have }

// localDatabase reads the local pacman database once per command.
func (p *pacman) localDatabase() (*alpm.DB, error) {
	if p.localRead {
		return p.local, nil
	}

	local, err := alpm.LoadLocalDB(pacmanDBPath(), neverIgnore, nil)
	if err != nil {
		return nil, err
	}

	p.local = local
	p.localRead = true
	return p.local, nil
}

// localPackages returns every installed package.
func (p *pacman) localPackages() ([]alpm.IPackage, error) {
	local, err := p.localDatabase()
	if err != nil {
		return nil, err
	}

	return local.PkgCache().Slice(), nil
}

// invalidateLocal drops the cached database read after a mutation.
func (p *pacman) invalidateLocal() {
	p.local = nil
	p.localRead = false
}

func (p *pacman) ListInstalled() ([]string, error) {
	local, err := p.localPackages()
	if err != nil {
		return nil, err
	}

	installed := make([]string, len(local))
	for i, pkg := range local {
		installed[i] = pkg.Name()
	}
	return installed, nil
}

func (p *pacman) ListExplicit() ([]string, error) {
	local, err := p.localPackages()
	if err != nil {
		return nil, err
	}

	var explicit []string
	for _, pkg := range local {
		if pkg.Reason() == alpm.PkgReasonExplicit {
			explicit = append(explicit, pkg.Name())
		}
	}
	return explicit, nil
}

// client lazily initializes the embedded yay client once and reuses it for the
// lifetime of the manager, so repeated operations don't rebuild the alpm
// executor each time.
// ponytail: client is never closed; the interface has no teardown hook, so it
// is released on process exit. Add a Close hook if that lifetime must shrink.
func (p *pacman) client() (*yay.Client, error) {
	if p.yayClient == nil {
		client, err := yay.NewClient("needed", "noconfirm")
		if err != nil {
			return nil, fmt.Errorf("failed to initialize yay: %w", err)
		}
		p.yayClient = client
	}
	return p.yayClient, nil
}

func (p *pacman) Install(pkgs []string) error {
	defer p.invalidateLocal()

	client, err := p.client()
	if err != nil {
		return err
	}

	ctx := context.Background()
	return client.Install(ctx, pkgs)
}

func (p *pacman) Uninstall(pkgs []string) error {
	defer p.invalidateLocal()
	return types.Sudo("pacman", append([]string{"-Rns"}, pkgs...)...).Interactive().Error()
}

func (p *pacman) MarkExplicit(pkgs []string) error {
	defer p.invalidateLocal()
	return types.Sudo("pacman", append([]string{"-D", "--asexplicit"}, pkgs...)...).Interactive().Error()
}

func (p *pacman) Update() error {
	// The embedded yay sysupgrade refreshes the databases and upgrades both
	// official repo and AUR packages. Pacman packages are never version-locked
	// in the declaration, so a full system upgrade is the right behavior.
	client, err := p.client()
	if err != nil {
		return err
	}
	slog.Info("Updating system packages")
	err = client.Sysupgrade(context.Background())
	p.invalidateLocal()
	return err
}

func (p *pacman) GetDependencies() (map[string][]string, error) {
	local, err := p.localDatabase()
	if errors.Is(err, alpm.ErrNoDatabase) {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read pacman local database: %w", err)
	}

	// Resolve dependencies the way libalpm does: literal name first, then
	// provides, honoring version constraints. Installed providers win.
	list := alpm.NewDBList(local)
	list.SetLocalDB(local)
	list.SetProviderChooser(func(_ alpm.Depend, providers []alpm.IPackage) alpm.IPackage {
		return providers[0]
	})

	resolved := make(map[string][]string)
	for _, pkg := range local.PkgCache().Slice() {
		seen := make(map[string]struct{})

		for _, dep := range pkg.Depends().Slice() {
			satisfier, err := list.FindSatisfier(dep.String())
			if err != nil || satisfier == nil {
				continue
			}

			if _, ok := seen[satisfier.Name()]; ok {
				continue
			}

			seen[satisfier.Name()] = struct{}{}
			resolved[pkg.Name()] = append(resolved[pkg.Name()], satisfier.Name())
		}
	}

	return resolved, nil
}

func (p *pacman) SaveAsGo(wanted []string) error {
	installed, err := p.ListExplicit()
	if err != nil {
		return err
	}

	diff := lo.Without(installed, wanted...)
	if len(diff) == 0 {
		logSuccess(string(ResourcePackages))
		return nil
	}

	deps, err := p.GetDependencies()
	if err != nil {
		return err
	}
	keep := keepPackages(wanted, deps)

	var toSave []string
	for _, pkg := range diff {
		if !keep[pkg] {
			toSave = append(toSave, pkg)
		}
	}

	if len(toSave) == 0 {
		logSuccess(string(ResourcePackages))
		return nil
	}

	if err := writeGoFile("packages.go", "Package", toSave); err != nil {
		return err
	}
	logSuccess(string(ResourcePackages), "file", "packages.go", "count", len(toSave))
	return nil
}

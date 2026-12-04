package db

import (
	"time"

	alpm "github.com/emad-elsaid/fest/alpm"

	"github.com/emad-elsaid/fest/yay/pkg/text"
)

type (
	IPackage = alpm.IPackage
	Depend   = alpm.Depend
)

// Upgrade describes an available upgrade for display.
type Upgrade struct {
	Name          string
	Base          string
	Repository    string
	LocalVersion  string
	RemoteVersion string
	Reason        alpm.PkgReason
	Extra         string // Extra information to be displayed
}

type SyncUpgrade struct {
	Package      alpm.IPackage
	LocalVersion string
	Reason       alpm.PkgReason
}

type Executor interface {
	AlpmArchitectures() ([]string, error)
	BiggestPackages() []IPackage
	Cleanup()
	InstalledRemotePackageNames() []string
	InstalledRemotePackages() map[string]IPackage
	InstalledSyncPackageNames() []string
	IsCorrectVersionInstalled(string, string) bool
	LastBuildTime() time.Time
	LocalPackage(string) IPackage
	LocalPackages() []IPackage
	LocalSatisfierExists(string) bool
	PackageDepends(IPackage) []Depend
	PackageGroups(IPackage) []string
	PackageOptionalDepends(IPackage) []Depend
	PackageProvides(IPackage) []Depend
	PackagesFromGroup(string) []IPackage
	PackagesFromGroupAndDB(string, string) ([]IPackage, error)
	RefreshHandle() error
	SyncUpgrades(enableDowngrade bool) (
		map[string]SyncUpgrade, error)
	Repos() []string
	SatisfierFromDB(string, string) (IPackage, error)
	SyncPackage(string) IPackage
	SyncPackageFromDB(string, string) IPackage
	SyncPackages(...string) []IPackage
	SyncSatisfier(string) IPackage
	SyncSatisfierExists(string) bool

	SetLogger(logger *text.Logger)
}

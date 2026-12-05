package alpm

import (
	"fmt"
	"sync"
)

// GroupPackages returns the package names in group across every sync database.
func GroupPackages(group string) ([]string, error) {
	list, err := syncDBList()
	if err != nil {
		return nil, err
	}

	packages := list.FindGroupPkgs(group).Slice()
	if len(packages) == 0 {
		return nil, fmt.Errorf("group %q not found", group)
	}

	names := make([]string, len(packages))
	for i, pkg := range packages {
		names[i] = pkg.Name()
	}

	return names, nil
}

// RepoPackageExists reports whether name exists in a sync database.
func RepoPackageExists(name string) bool {
	list, err := syncDBList()
	if err != nil {
		return false
	}

	return list.Pkg(name) != nil
}

var (
	dbListOnce sync.Once
	dbList     *DBList
	dbListErr  error
)

// syncDBList lazily opens the system's sync databases for read-only lookups.
func syncDBList() (*DBList, error) {
	dbListOnce.Do(func() {
		conf, err := LoadConfig(DefaultConfigPath, "/")
		if err != nil {
			dbListErr = err

			return
		}

		list, _ := LoadSyncDBs(conf, conf.DBPath, IgnoreMatcher(conf), nil)
		dbList = list
	})

	return dbList, dbListErr
}

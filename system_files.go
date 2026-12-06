package fest

import "github.com/emad-elsaid/types"

import (
	"bytes"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/manifoldco/promptui"
)

var (
	systemFilesDirs = []string{"system"}
)

// SystemFilesDir adds a directory to scan for system files to deploy.
// Files in this directory are copied to the system, mirroring the directory structure.
// For example, a file at "system/etc/hosts" will be copied to "/etc/hosts".
//
// The framework tracks changes and can restore original files when uninstalling.
//
// Example:
//
//	fest.SystemFilesDir("system")  // Default
//	fest.SystemFilesDir("custom-system-files")  // Additional directory
func SystemFilesDir(dir string) {
	// Deduplicate: only add if not already present
	for _, existing := range systemFilesDirs {
		if existing == dir {
			return
		}
	}
	systemFilesDirs = append(systemFilesDirs, dir)
}

// sudoRead attempts to read a file, falling back to sudo if permission is denied
func sudoRead(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil && os.IsPermission(err) {
		output, err := types.Sudo("cat", path).StdoutErr()
		return []byte(output), err
	}
	return content, err
}

// scanSystemFiles returns every source file and the system path it maps to.
func scanSystemFiles() (map[string]string, error) {
	targetToSources := make(map[string][]string)

	for _, systemFilesDir := range systemFilesDirs {
		if systemFilesDir == "" {
			continue
		}

		err := filepath.WalkDir(systemFilesDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}

			relPath, err := filepath.Rel(systemFilesDir, path)
			if err != nil {
				return err
			}

			targetToSources["/"+relPath] = append(targetToSources["/"+relPath], path)
			return nil
		})

		if err != nil {
			return map[string]string{}, err
		}
	}

	files := make(map[string]string, len(targetToSources))
	for target, sources := range targetToSources {
		if len(sources) > 1 {
			slog.Warn("Multiple source files target same destination (last one wins)",
				"target", target, "sources", sources)
		}
		files[sources[len(sources)-1]] = target
	}

	return files, nil
}

const ResourceSystemFiles ResourceName = "System files"

type systemFiles struct{}

func (s systemFiles) ResourceName() ResourceName { return ResourceSystemFiles }
func (s systemFiles) Wanted() []string {
	sourceToTarget, err := scanSystemFiles()
	if err != nil {
		slog.Warn("Failed to list system files directory", "error", err)
	}
	wanted := make([]string, 0, len(sourceToTarget))
	for _, targetPath := range sourceToTarget {
		wanted = append(wanted, targetPath)
	}

	return wanted
}
func (s systemFiles) Match(want, have string) bool { return want == have }
func (s systemFiles) ListInstalled() ([]string, error) {
	sourceToTarget, err := scanSystemFiles()
	if err != nil {
		return nil, err
	}

	installed := make([]string, 0, len(sourceToTarget))

	// Files we deployed whose source was since deleted from the system dirs
	// can't be seen by the walk above. Read them back from state so they're
	// reported as installed and offered for uninstall, instead of being
	// orphaned on the system forever.
	if state, stateErr := loadState(); stateErr == nil {
		current := make(map[string]struct{}, len(sourceToTarget))
		for _, targetPath := range sourceToTarget {
			current[targetPath] = struct{}{}
		}
		for targetPath, entry := range state.Files {
			if _, ok := current[targetPath]; ok {
				continue
			}
			// Only still ours while our exact content is deployed. If a
			// package reinstall or manual edit replaced it, the file belongs
			// to something else now and must not be offered for uninstall.
			content, readErr := sudoRead(targetPath)
			if readErr != nil || sha256Sum(content) != entry.InstalledHash {
				continue
			}
			installed = append(installed, targetPath)
		}
	}

	for srcPath, targetPath := range sourceToTarget {
		srcContent, err := os.ReadFile(srcPath)
		if err != nil {
			continue
		}

		targetContent, err := sudoRead(targetPath)
		if err != nil {
			continue
		}

		if bytes.Equal(srcContent, targetContent) {
			installed = append(installed, targetPath)
		}
	}

	return installed, nil
}
func (s systemFiles) ListExplicit() ([]string, error) { return s.ListInstalled() }
func (s systemFiles) Install(ops []string) error {
	state := loadOrInitState()
	// Persist tracked state even if a later operation fails, so files already
	// deployed in this run stay restorable/uninstallable.
	defer func() {
		if err := saveState(state); err != nil {
			slog.Warn("Failed to save state", "error", err)
		}
	}()

	sourceToTarget, err := scanSystemFiles()
	if err != nil {
		return err
	}
	targetToSource := invertMap(sourceToTarget)

	for _, targetPath := range ops {
		srcPath, ok := targetToSource[targetPath]
		if !ok {
			return fmt.Errorf("source file not found for target: %s", targetPath)
		}
		skip, err := s.installFile(state, srcPath, targetPath)
		if err != nil {
			return err
		}
		if skip {
			continue
		}
	}
	return nil
}

// loadOrInitState loads tracked state, falling back to an empty state.
func loadOrInitState() *systemFilesState {
	state, err := loadState()
	if err == nil {
		return state
	}
	slog.Warn("Failed to load state, starting fresh", "error", err)
	return &systemFilesState{Version: 1, Files: make(map[string]fileState)}
}

// invertMap swaps a source->target map into target->source.
func invertMap(m map[string]string) map[string]string {
	inverted := make(map[string]string, len(m))
	for key, value := range m {
		inverted[value] = key
	}
	return inverted
}

// installFile deploys one file, returning true when the user chose to skip it.
func (s systemFiles) installFile(state *systemFilesState, srcPath, targetPath string) (skip bool, err error) {
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return false, fmt.Errorf("failed to stat source file %s: %w", srcPath, err)
	}
	content, err := os.ReadFile(srcPath)
	if err != nil {
		return false, fmt.Errorf("failed to read source file %s: %w", srcPath, err)
	}

	targetInfo, targetErr := os.Stat(targetPath)
	perm := srcInfo.Mode().Perm()
	if targetErr == nil && targetInfo.Mode().IsRegular() {
		perm = targetInfo.Mode().Perm()
	}

	entry, tracked := state.Files[targetPath]
	if tracked && entry.OriginalMode != 0 && targetErr != nil {
		perm = os.FileMode(entry.OriginalMode)
	}

	if !tracked {
		entry = trackOriginal(targetPath, perm)
	} else if s.resolveExternalChange(targetPath, entry) {
		return true, nil
	}

	if err := deployFile(srcPath, targetPath, perm); err != nil {
		return false, err
	}

	entry.InstalledHash = installedHash(targetPath, content)
	entry.InstalledAt = nowRFC3339()
	state.Files[targetPath] = entry
	return false, nil
}

// trackOriginal records and backs up a file before fest first overwrites it.
func trackOriginal(targetPath string, perm os.FileMode) fileState {
	entry := fileState{}
	currentContent, err := sudoRead(targetPath)
	if err != nil {
		return entry
	}

	entry.OriginalExists = true
	entry.OriginalHash = sha256Sum(currentContent)
	entry.OriginalMode = uint32(perm)

	backupPath, err := backup(targetPath, currentContent, perm)
	if err != nil {
		slog.Warn("Failed to backup", "path", targetPath, "error", err)
		return entry
	}

	entry.BackupPath = backupPath
	backupAbs := filepath.Join(stateDir(), backupPath)
	if info, err := os.Stat(backupAbs); err == nil {
		entry.OriginalMode = uint32(info.Mode().Perm())
	}
	if stored, err := os.ReadFile(backupAbs); err == nil {
		entry.OriginalHash = sha256Sum(stored)
	}
	return entry
}

// resolveExternalChange prompts when a tracked file was edited outside fest.
// It returns true when the file should be skipped.
func (s systemFiles) resolveExternalChange(targetPath string, entry fileState) bool {
	currentContent, err := sudoRead(targetPath)
	if err != nil {
		return false
	}
	currentHash := sha256Sum(currentContent)
	if currentHash == entry.InstalledHash || currentHash == entry.OriginalHash {
		return false
	}

	action, err := askOverwrite(targetPath)
	if err != nil {
		slog.Warn("Failed to prompt for external change, skipping", "path", targetPath, "error", err)
		return true
	}
	if action != "backup" {
		return action == "skip"
	}

	extPath := filepath.Join(backupsDir(), strings.TrimPrefix(targetPath, "/")+".external.backup")
	if err := os.MkdirAll(filepath.Dir(extPath), 0755); err != nil {
		slog.Warn("Failed to create backup dir", "path", extPath, "error", err)
		return true
	}
	if err := writeExact(extPath, currentContent, 0600); err != nil {
		slog.Warn("Failed to back up external changes", "path", extPath, "error", err)
		return true
	}
	slog.Info("Backed up external changes", "path", extPath)
	return false
}

// deployFile installs srcPath to targetPath with the given permissions.
func deployFile(srcPath, targetPath string, perm os.FileMode) error {
	slog.Debug("Copying " + srcPath + " → " + targetPath)
	dir := filepath.Dir(targetPath)

	if err := os.MkdirAll(dir, 0755); err != nil {
		if !os.IsPermission(err) {
			return fmt.Errorf("failed to create parent dir %s: %w", dir, err)
		}
		if err := types.Sudo("mkdir", "-p", dir).Interactive().Error(); err != nil {
			return fmt.Errorf("failed to create parent dir %s: %w", dir, err)
		}
	}

	if err := types.Sudo("install", "-m", fmt.Sprintf("%04o", perm), srcPath, targetPath).Error(); err != nil {
		return fmt.Errorf("failed to install %s: %w", targetPath, err)
	}
	return nil
}

// installedHash hashes the deployed file, falling back to the source content.
func installedHash(targetPath string, fallback []byte) string {
	installed, err := sudoRead(targetPath)
	if err != nil {
		slog.Warn("Could not verify installed content; recording pre-install hash",
			"path", targetPath, "error", err)
		return sha256Sum(fallback)
	}
	return sha256Sum(installed)
}

func askOverwrite(path string) (string, error) {
	prompt := promptui.Select{
		Label: fmt.Sprintf("File %s was modified externally", path),
		Items: []string{"Overwrite", "Skip", "Backup external then overwrite"},
	}
	idx, _, err := prompt.Run()
	if err != nil {
		return "", err
	}
	switch idx {
	case 1:
		return "skip", nil
	case 2:
		return "backup", nil
	default:
		return "overwrite", nil
	}
}
func (s systemFiles) Uninstall(ops []string) error {
	state, err := loadState()
	if err != nil {
		slog.Warn("Cannot load state - skipping uninstall", "error", err)
		return nil
	}

	toDelete := make([]string, 0, len(ops))

	for _, targetPath := range ops {
		entry, tracked := state.Files[targetPath]
		if !tracked {
			slog.Warn("File not tracked, skipping", "path", targetPath)
			continue
		}

		if entry.OriginalExists && entry.BackupPath != "" {
			// Restore original
			if err := restore(targetPath, entry.BackupPath, os.FileMode(entry.OriginalMode)); err != nil {
				slog.Warn("Failed to restore", "path", targetPath, "error", err)
				continue
			}
			slog.Info("Restored original", "path", targetPath)
			deleteBackup(entry.BackupPath)
			delete(state.Files, targetPath)
		} else {
			toDelete = append(toDelete, targetPath)
		}
	}

	for _, path := range deleteBatches(toDelete) {
		slog.Info("Deleted", "path", path)
		delete(state.Files, path)
	}

	if err := saveState(state); err != nil {
		slog.Warn("Failed to save state", "error", err)
	}
	return nil
}

// deleteBatches removes the given paths with rm -f, splitting them into
// batches to stay under the OS argument-length limit (ARG_MAX). Batches that
// fail are logged and skipped; the successfully deleted paths are returned so
// the caller can update its state.
func deleteBatches(paths []string) []string {
	const rmBatch = 100
	deleted := make([]string, 0, len(paths))
	for i := 0; i < len(paths); i += rmBatch {
		end := i + rmBatch
		if end > len(paths) {
			end = len(paths)
		}
		batch := paths[i:end]
		if err := types.Sudo("rm", append([]string{"-f"}, batch...)...).Error(); err != nil {
			slog.Warn("Failed to delete files", "error", err, "count", len(batch))
			continue
		}
		deleted = append(deleted, batch...)
	}
	return deleted
}

func (s systemFiles) MarkExplicit(ops []string) error { return nil }
func (s systemFiles) Update() error                   { return nil }

// UninstallPreview returns what would happen for each file to uninstall
func (s systemFiles) UninstallPreview(ops []string) map[string]string {
	result := make(map[string]string)
	state, err := loadState()
	if err != nil {
		return result
	}

	for _, targetPath := range ops {
		entry, tracked := state.Files[targetPath]
		if !tracked {
			result[targetPath] = "not tracked"
		} else if entry.OriginalExists && entry.BackupPath != "" {
			result[targetPath] = "would restore original"
		} else {
			result[targetPath] = "would delete"
		}
	}
	return result
}
func (s systemFiles) GetDependencies() (map[string][]string, error) {
	return make(map[string][]string), nil
}
func (s systemFiles) SaveAsGo(wanted []string) error { return nil }

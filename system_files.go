package fest

import "github.com/emad-elsaid/types"

import (
	"bytes"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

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

// readFileWithSudo attempts to read a file, falling back to sudo if permission is denied
func readFileWithSudo(path string) ([]byte, error) {
	content, err := os.ReadFile(path)
	if err != nil && os.IsPermission(err) {
		output, err := types.Sudo("cat", path).StdoutErr()
		return []byte(output), err
	}
	return content, err
}

// listSystemDirFiles returns all files in the system files directories and their target paths
func listSystemDirFiles() (map[string]string, error) {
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

func (s systemFiles) ResourceName() string { return string(ResourceSystemFiles) }
func (s systemFiles) Wanted() []string {
	dirFiles, err := listSystemDirFiles()
	if err != nil {
		slog.Warn("Failed to list system files directory", "error", err)
	}
	wanted := make([]string, 0, len(dirFiles))
	for _, targetPath := range dirFiles {
		wanted = append(wanted, targetPath)
	}

	return wanted
}
func (s systemFiles) Match(want, have string) bool { return want == have }
func (s systemFiles) ListInstalled() ([]string, error) {
	// Check directory-based files

	dirFiles, err := listSystemDirFiles()
	if err != nil {
		return nil, err
	}

	installed := make([]string, 0, len(dirFiles))

	// Files we deployed whose source was since deleted from the system dirs
	// can't be seen by the walk above. Read them back from state so they're
	// reported as installed and offered for uninstall, instead of being
	// orphaned on the system forever.
	if state, stateErr := loadState(); stateErr == nil {
		current := make(map[string]struct{}, len(dirFiles))
		for _, targetPath := range dirFiles {
			current[targetPath] = struct{}{}
		}
		for targetPath, entry := range state.Files {
			if _, ok := current[targetPath]; ok {
				continue
			}
			// Only still ours while our exact content is deployed. If a
			// package reinstall or manual edit replaced it, the file belongs
			// to something else now and must not be offered for uninstall.
			content, readErr := readFileWithSudo(targetPath)
			if readErr != nil || hashBytes(content) != entry.InstalledHash {
				continue
			}
			installed = append(installed, targetPath)
		}
	}

	for srcPath, targetPath := range dirFiles {
		// Read source file content
		srcContent, err := os.ReadFile(srcPath)
		if err != nil {
			continue
		}

		// Read target file content
		targetContent, err := readFileWithSudo(targetPath)
		if err != nil {
			continue
		}

		// Compare contents exactly
		if bytes.Equal(srcContent, targetContent) {
			installed = append(installed, targetPath)
		}
	}

	return installed, nil
}
func (s systemFiles) ListExplicit() ([]string, error) { return s.ListInstalled() }
func (s systemFiles) Install(ops []string) error {
	state, err := loadState()
	if err != nil {
		slog.Warn("Failed to load state, starting fresh", "error", err)
		state = &systemFilesState{Version: 1, Files: make(map[string]fileState)}
	}
	// Persist tracked state even if a later operation fails, so files already
	// deployed in this run stay restorable/uninstallable.
	defer func() {
		if err := saveState(state); err != nil {
			slog.Warn("Failed to save state", "error", err)
		}
	}()

	dirFiles, err := listSystemDirFiles()
	if err != nil {
		return err
	}

	targetToSrc := make(map[string]string, len(dirFiles))
	for src, dst := range dirFiles {
		targetToSrc[dst] = src
	}

	for _, targetPath := range ops {
		srcPath, ok := targetToSrc[targetPath]
		if !ok {
			return fmt.Errorf("source file not found for target: %s", targetPath)
		}

		srcInfo, err := os.Stat(srcPath)
		if err != nil {
			return fmt.Errorf("failed to stat source file %s: %w", srcPath, err)
		}

		content, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("failed to read source file %s: %w", srcPath, err)
		}

		targetInfo, targetErr := os.Stat(targetPath)
		perm := srcInfo.Mode().Perm()
		if targetErr == nil && targetInfo.Mode().IsRegular() {
			perm = targetInfo.Mode().Perm()
		}

		// Track state before modification

		entry, tracked := state.Files[targetPath]
		if tracked && entry.OriginalMode != 0 && targetErr != nil {
			perm = os.FileMode(entry.OriginalMode)
		}
		if !tracked {
			// First time managing this file
			entry = fileState{}
			if currentContent, readErr := readFileWithSudo(targetPath); readErr == nil {
				// File exists - backup it
				entry.OriginalExists = true
				entry.OriginalHash = hashBytes(currentContent)
				entry.OriginalMode = uint32(perm)
				if backupPath, backupErr := backupFile(targetPath, currentContent, perm); backupErr == nil {
					entry.BackupPath = backupPath
					backupAbs := filepath.Join(stateDir(), backupPath)
					if info, err := os.Stat(backupAbs); err == nil {
						entry.OriginalMode = uint32(info.Mode().Perm())
					}
					if stored, err := os.ReadFile(backupAbs); err == nil {
						entry.OriginalHash = hashBytes(stored)
					}
				} else {
					slog.Warn("Failed to backup", "path", targetPath, "error", backupErr)
				}
			}
		} else {
			// Check for external modifications
			if currentContent, readErr := readFileWithSudo(targetPath); readErr == nil {
				currentHash := hashBytes(currentContent)
				if currentHash != entry.InstalledHash && currentHash != entry.OriginalHash {
					action := askExternalModification(targetPath)
					switch action {
					case "skip":
						continue
					case "backup":
						extBackup := targetPath[1:] + ".external.backup"
						extPath := filepath.Join(backupsDir(), extBackup)
						if err := os.MkdirAll(filepath.Dir(extPath), 0755); err != nil {
							slog.Warn("Failed to create backup dir", "path", extPath, "error", err)
							continue
						}
						if err := writeFileMode(extPath, currentContent, 0o600); err != nil {
							slog.Warn("Failed to back up external changes", "path", extPath, "error", err)
							continue
						}
						slog.Info("Backed up external changes", "path", extPath)
					}
				}
			}
		}

		// Create parent directories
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

		if installed, readErr := readFileWithSudo(targetPath); readErr == nil {
			entry.InstalledHash = hashBytes(installed)
		} else {
			slog.Warn("Could not verify installed content; recording pre-install hash",
				"path", targetPath, "error", readErr)
			entry.InstalledHash = hashBytes(content)
		}
		// Update state
		entry.InstalledAt = nowRFC3339()
		state.Files[targetPath] = entry
	}

	return nil
}

func askExternalModification(path string) string {
	prompt := promptui.Select{
		Label: fmt.Sprintf("File %s was modified externally", path),
		Items: []string{"Overwrite", "Skip", "Backup external then overwrite"},
	}
	idx, _, _ := prompt.Run()
	switch idx {
	case 1:
		return "skip"
	case 2:
		return "backup"
	default:
		return "overwrite"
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
			if err := restoreFile(targetPath, entry.BackupPath, os.FileMode(entry.OriginalMode)); err != nil {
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

	for _, path := range deleteInBatches(toDelete) {
		slog.Info("Deleted", "path", path)
		delete(state.Files, path)
	}

	if err := saveState(state); err != nil {
		slog.Warn("Failed to save state", "error", err)
	}
	return nil
}

// deleteInBatches removes the given paths with rm -f, splitting them into
// batches to stay under the OS argument-length limit (ARG_MAX). Batches that
// fail are logged and skipped; the successfully deleted paths are returned so
// the caller can update its state.
func deleteInBatches(paths []string) []string {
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

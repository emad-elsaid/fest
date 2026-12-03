package fest

import "github.com/emad-elsaid/types"

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"time"
)

// fileState tracks a single managed system file
type fileState struct {
	OriginalExists bool   `json:"originalExists"`
	OriginalHash   string `json:"originalHash,omitempty"`
	OriginalMode   uint32 `json:"originalMode,omitempty"`
	BackupPath     string `json:"backupPath,omitempty"`
	InstalledHash  string `json:"installedHash"`
	InstalledAt    string `json:"installedAt"`
}

// systemFilesState tracks all managed system files
type systemFilesState struct {
	Version int                  `json:"version"`
	Files   map[string]fileState `json:"files"`
}

func stateDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		// Fall back to the account's home directory so the state path stays
		// absolute even when $HOME is unavailable.
		if u, uerr := user.Current(); uerr == nil {
			home = u.HomeDir
		}
	}
	return filepath.Join(home, ".local", "share", "dotfiles")
}

func statePath() string {
	return filepath.Join(stateDir(), "system-files-state.json")
}

func backupsDir() string {
	return filepath.Join(stateDir(), "backups")
}

func loadState() (*systemFilesState, error) {
	data, err := os.ReadFile(statePath())
	if err != nil {
		if os.IsNotExist(err) {
			return &systemFilesState{Version: 1, Files: make(map[string]fileState)}, nil
		}
		return nil, err
	}

	var state systemFilesState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("failed to parse state file %s: %w", statePath(), err)
	}
	if state.Files == nil {
		state.Files = make(map[string]fileState)
	}
	return &state, nil
}

func saveState(state *systemFilesState) error {
	if err := os.MkdirAll(stateDir(), 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}

	// Write-then-rename so an interrupted save can't truncate existing state.
	tmp, err := os.CreateTemp(stateDir(), ".system-files-state-")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()

	defer tmp.Close()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(0644); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, statePath()); err != nil {
		return err
	}
	success = true

	// fsync parent dir so the rename itself is durable on crash.
	if d, derr := os.Open(stateDir()); derr == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func hashBytes(data []byte) string {
	h := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(h[:])
}

// writeFileMode writes data with an exact mode.
func writeFileMode(path string, data []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, data, mode.Perm()); err != nil {
		return err
	}
	return os.Chmod(path, mode.Perm())
}

// backupFile saves original content to the backup dir, keeping any existing backup.
func backupFile(targetPath string, content []byte, mode os.FileMode) (string, error) {
	relPath := targetPath[1:] + ".backup"
	backupPath := filepath.Join(backupsDir(), relPath)

	if err := os.MkdirAll(filepath.Dir(backupPath), 0755); err != nil {
		return "", err
	}

	backupMode := mode.Perm()
	file, err := os.OpenFile(backupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, backupMode)
	if err != nil {
		if os.IsExist(err) {
			return filepath.Join("backups", relPath), nil
		}
		return "", err
	}

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(backupPath)
		}
	}()

	if _, err := file.Write(content); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Chmod(backupMode); err != nil {
		file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}

	cleanup = false
	return filepath.Join("backups", relPath), nil
}

// restoreFile restores content and permissions from a backup using sudo.
func restoreFile(targetPath, relBackupPath string, mode os.FileMode) error {
	backupPath := filepath.Join(stateDir(), relBackupPath)
	content, err := readFileWithSudo(backupPath)
	if err != nil {
		return err
	}

	dir := filepath.Dir(targetPath)
	if err := types.Sudo("mkdir", "-p", dir).Error(); err != nil {
		return err
	}
	if err := types.Sudo("tee", targetPath).Input(string(content)).Error(); err != nil {
		return err
	}
	if mode == 0 {
		return nil
	}
	return types.Sudo("chmod", fmt.Sprintf("%04o", mode.Perm()), targetPath).Error()
}

// deleteBackup removes the backup file for a target path
func deleteBackup(relBackupPath string) error {
	if relBackupPath == "" {
		return nil
	}
	backupPath := filepath.Join(stateDir(), relBackupPath)
	return os.Remove(backupPath)
}

func nowRFC3339() string {
	return time.Now().Format(time.RFC3339)
}

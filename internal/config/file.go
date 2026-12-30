package config

import (
	"os"
	"path/filepath"
)

// ReplaceFile writes a complete configuration before replacing the destination.
// Callers editing through a symlink must resolve it first.
func ReplaceFile(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".spdhelper-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(content)
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	return os.Rename(file.Name(), path)
}

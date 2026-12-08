//go:build !darwin

package proxy

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type snapshotDirectory struct{ root *os.Root }

func (directory *snapshotDirectory) Close() error { return directory.root.Close() }
func (directory *snapshotDirectory) ReadDir() ([]os.DirEntry, error) {
	file, err := directory.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return file.ReadDir(-1)
}
func (directory *snapshotDirectory) open(name string) (*os.File, error) {
	before, err := directory.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	file, err := directory.root.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, os.ErrInvalid
	}
	return file, nil
}
func (directory *snapshotDirectory) write(name string, data []byte) error {
	temp := ".proxy-" + randomID() + ".tmp"
	file, err := directory.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = directory.root.Remove(temp)
		return err
	}
	if err := directory.root.Rename(temp, name); err != nil {
		_ = directory.root.Remove(temp)
		return err
	}
	directoryFile, err := directory.root.Open(".")
	if err != nil {
		return err
	}
	defer directoryFile.Close()
	return directoryFile.Sync()
}

func openSnapshotPath(path string) (*os.File, error) {
	return os.Open(path)
}

func openSnapshotDirectory(root string, create bool) (*snapshotDirectory, error) {
	path := filepath.Join(root, "backups")
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() {
		return nil, os.ErrInvalid
	}
	directory, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := directory.Stat(".")
	if err != nil || !opened.IsDir() || !os.SameFile(before, opened) {
		directory.Close()
		if err != nil {
			return nil, err
		}
		return nil, os.ErrInvalid
	}
	return &snapshotDirectory{root: directory}, nil
}

func writeSnapshotJSON(directory *snapshotDirectory, id string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return directory.write(id, data)
}

func readSnapshotJSON(directory *snapshotDirectory, id string, target any) (os.FileInfo, error) {
	file, err := directory.open(id)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	b, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	if err := json.Unmarshal(b, target); err != nil {
		return nil, err
	}
	return info, nil
}

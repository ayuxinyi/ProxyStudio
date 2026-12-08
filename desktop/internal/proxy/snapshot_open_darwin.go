package proxy

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

type snapshotDirectory struct {
	file *os.File
	path string
}

func (directory *snapshotDirectory) Close() error { return directory.file.Close() }
func (directory *snapshotDirectory) ReadDir() ([]os.DirEntry, error) {
	return directory.file.ReadDir(-1)
}
func (directory *snapshotDirectory) open(name string) (*os.File, error) {
	var before unix.Stat_t
	if err := unix.Fstatat(int(directory.file.Fd()), name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, err
	}
	if before.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil, errors.New("快照必须是普通文件")
	}
	fd, err := unix.Openat(int(directory.file.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), filepath.Join(directory.path, name))
	var opened unix.Stat_t
	if err := unix.Fstat(fd, &opened); err != nil {
		file.Close()
		return nil, err
	}
	if before.Dev != opened.Dev || before.Ino != opened.Ino || opened.Mode&unix.S_IFMT != unix.S_IFREG {
		file.Close()
		return nil, errors.New("快照文件已改变，请刷新后重试")
	}
	return file, nil
}

func (directory *snapshotDirectory) write(name string, data []byte) error {
	temp := ".proxy-" + randomID() + ".tmp"
	fd, err := unix.Openat(int(directory.file.Fd()), temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), filepath.Join(directory.path, temp))
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = unix.Unlinkat(int(directory.file.Fd()), temp, 0)
		return err
	}
	if err := unix.Linkat(int(directory.file.Fd()), temp, int(directory.file.Fd()), name, 0); err != nil {
		_ = unix.Unlinkat(int(directory.file.Fd()), temp, 0)
		return err
	}
	if err := unix.Unlinkat(int(directory.file.Fd()), temp, 0); err != nil {
		return err
	}
	return unix.Fsync(int(directory.file.Fd()))
}

func openSnapshotPath(path string) (*os.File, error) {
	// The path can change after Lstat. Do not follow a replacement symlink or
	// wait for a FIFO writer before the descriptor type/identity check can run.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func openSnapshotDirectory(root string, create bool) (*snapshotDirectory, error) {
	path := filepath.Join(root, "backups")
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return nil, err
		}
	}
	rootFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer unix.Close(rootFD)
	if create {
		if err := unix.Mkdirat(rootFD, "backups", 0700); err != nil && !errors.Is(err, syscall.EEXIST) {
			return nil, err
		}
	}
	fd, err := unix.Openat(rootFD, "backups", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil || !info.IsDir() {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, syscall.ENOTDIR
	}
	return &snapshotDirectory{file: file, path: path}, nil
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
		return nil, syscall.EINVAL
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

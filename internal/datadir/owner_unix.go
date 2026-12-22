// SPDX-License-Identifier: BUSL-1.1

//go:build unix

package datadir

import (
	"os"
	"syscall"
)

// handToOwner gives the file name in dir to dir's owner when root owns it and
// this process is root. It works on the open file and leaves anything else
// alone: another account's file, a file with a second name (the service
// account could have linked root's file here) and what is not a plain file.
// The root keeps a link from leading out of dir.
func handToOwner(dir, name string) error {
	if os.Geteuid() != 0 {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	dirInfo, err := root.Stat(".")
	if err != nil {
		return err
	}
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return err
	}

	owner, dirOK := dirInfo.Sys().(*syscall.Stat_t)
	current, fileOK := info.Sys().(*syscall.Stat_t)
	if !dirOK || !fileOK || owner.Uid == 0 ||
		current.Uid != 0 || current.Nlink != 1 || !info.Mode().IsRegular() {
		return nil
	}
	return file.Chown(int(owner.Uid), int(owner.Gid))
}

// SPDX-License-Identifier: BUSL-1.1

//go:build windows

package main

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ownFilesAsAdministrators makes what this process creates belong to the
// Administrators group when it runs with an administrator's rights. Windows
// gives a new file the token's default owner, and that is the administrator's
// own account when the shell or the "default owner for objects created by
// members of the Administrators group" policy says so. The service trusts
// SYSTEM and Administrators only, so a file a command left in its data
// directory would stop it from starting (#2377).
func ownFilesAsAdministrators() error {
	administrators, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return fmt.Errorf("resolve the Administrators group: %w", err)
	}
	// Token 0 is the calling thread's: the group counts only while enabled,
	// so an administrator's unelevated shell is not a member.
	member, err := windows.Token(0).IsMember(administrators)
	if err != nil {
		return fmt.Errorf("read the process's groups: %w", err)
	}
	if !member {
		return nil
	}
	return setDefaultOwner(administrators)
}

// setDefaultOwner sets the owner Windows gives the files this process creates.
func setDefaultOwner(owner *windows.SID) error {
	var token windows.Token
	if err := windows.OpenProcessToken(
		windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT, &token,
	); err != nil {
		return fmt.Errorf("open the process token: %w", err)
	}
	defer func() { _ = token.Close() }()

	info := struct{ Owner *windows.SID }{owner} // TOKEN_OWNER
	if err := windows.SetTokenInformation(
		token, windows.TokenOwner, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)),
	); err != nil {
		return fmt.Errorf("set the owner of new files: %w", err)
	}
	return nil
}

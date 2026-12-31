//go:build windows

package osutil

import (
	"os"

	"golang.org/x/sys/windows"
)

// SupportsFileACL reports whether the volume backing file supports persistent
// Windows NTFS access control lists.
func SupportsFileACL(file *os.File) bool {
	var flags uint32
	err := windows.GetVolumeInformationByHandle(windows.Handle(file.Fd()), nil, 0, nil, nil, &flags, nil, 0)
	return err != nil || flags&windows.FILE_PERSISTENT_ACLS != 0
}

// PreserveFileACL copies the Windows NTFS discretionary access control list
// (DACL, including protected-DACL flags) from original onto replacement temp
// file tmp before writing content, since Chmod on Windows only toggles the
// read-only bit.
func PreserveFileACL(tmp *os.File, original string) error {
	if !SupportsFileACL(tmp) {
		return nil
	}
	sd, err := windows.GetNamedSecurityInfo(original, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil || sd == nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		info |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return windows.SetNamedSecurityInfo(tmp.Name(), windows.SE_FILE_OBJECT, info, nil, nil, dacl, nil)
}

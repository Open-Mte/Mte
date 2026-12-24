package workspace

import (
	"errors"
	"os"
	"strings"
	"structs"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FILE_RENAME_INFORMATION as used by Go's Windows Root.Rename, with
// ReplaceIfExists left false. Only the basename goes in FileName.
type fileRenameInformation struct {
	_               structs.HostLayout
	ReplaceIfExists byte
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [windows.MAX_PATH]uint16
}

func renameAt(from *os.File, src string, to *os.File, dst string) error {
	// Native NT calls bypass Win32's trimming of trailing dots and spaces.
	// Reject names that would be resolved differently when opened later.
	if strings.HasSuffix(dst, ".") || strings.HasSuffix(dst, " ") || strings.ContainsAny(dst, `<>:"/\|?*`) ||
		strings.IndexFunc(dst, func(r rune) bool { return r < 32 }) >= 0 {
		return windows.ERROR_INVALID_NAME
	}
	name, err := windows.NewNTUnicodeString(src)
	if err != nil {
		return err
	}
	target, err := windows.UTF16FromString(dst)
	if err != nil {
		return err
	}
	info := fileRenameInformation{RootDirectory: windows.Handle(to.Fd())}
	if len(target) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	copy(info.FileName[:], target)
	info.FileNameLength = uint32(len(target)-1) * 2 // UTF-16 bytes, excluding NUL

	attrs := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(from.Fd()), ObjectName: name}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	// Antivirus, indexer, or short-lived reader handles on Windows can briefly
	// block NtCreateFile(DELETE) or FileRenameInformation.
	for attempt := range 10 {
		err = renameAtOnce(&attrs, &info)
		if !isTransientWindowsRenameErr(err) || attempt == 9 {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

func renameAtOnce(attrs *windows.OBJECT_ATTRIBUTES, info *fileRenameInformation) error {
	var h windows.Handle
	var status windows.IO_STATUS_BLOCK
	err := windows.NtCreateFile(&h, windows.DELETE|windows.SYNCHRONIZE, attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		if code, ok := err.(windows.NTStatus); ok {
			return code.Errno()
		}
		return err
	}
	defer windows.CloseHandle(h)
	err = windows.NtSetInformationFile(h, &status, (*byte)(unsafe.Pointer(info)),
		uint32(unsafe.Sizeof(*info)), windows.FileRenameInformation)
	if code, ok := err.(windows.NTStatus); ok {
		return code.Errno() // Map name collisions to fs.ErrExist.
	}
	return err
}

func isTransientWindowsRenameErr(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

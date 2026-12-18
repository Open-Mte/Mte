package textfile

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSavePreservesProtectedDACL(t *testing.T) {
	path := sample(t, "old")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	supported := supportsACL(f)
	f.Close()
	if !supported {
		t.Skip("filesystem does not support persistent ACLs")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.PROTECTED_DACL_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	access := func() string {
		t.Helper()
		descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if descriptor == nil || descriptor.String() == "" {
			t.Fatal("cannot read the security descriptor")
		}
		return descriptor.String()
	}
	before := access()
	_, file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Save(strings.NewReader("new")); err != nil {
		t.Fatal(err)
	}
	checkDisk(t, path, "new")
	if after := access(); before != after {
		t.Fatalf("permissions changed from %q to %q", before, after)
	}
}

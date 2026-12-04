//go:build windows

package auth

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// restrictToOwner replaces the file's ACL with one entry: full control for the
// current user, not inherited from the folder. Unix permission bits mean nothing on
// Windows, so without this the file would get whatever the parent folder grants.
func restrictToOwner(path string) error {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("reading the current user: %w", err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + u.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

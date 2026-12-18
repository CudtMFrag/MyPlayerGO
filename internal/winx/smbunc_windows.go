//go:build windows

package winx

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	mpr                     = windows.NewLazySystemDLL("mpr.dll")
	procWNetAddConnection2W = mpr.NewProc("WNetAddConnection2W")
)

const (
	resourceTypeDisk = 1
)

type netResourceW struct {
	Scope       uint32
	Type        uint32
	DisplayType uint32
	Usage       uint32
	LocalName   *uint16
	RemoteName  *uint16
	Comment     *uint16
	Provider    *uint16
}

// ConnectSMBShare establishes a driverless Windows SMB session to
// \\host\share using the given credentials so native libraries like
// libbluray can open BDMV folders or ISOs directly over UNC paths.
func ConnectSMBShare(host, share, username, password string) error {
	remote := fmt.Sprintf(`\\%s\%s`, strings.Trim(host, `\/`), strings.Trim(share, `\/`))
	remotePtr, err := windows.UTF16PtrFromString(remote)
	if err != nil {
		return err
	}
	var userPtr, passPtr *uint16
	if username != "" {
		userPtr, err = windows.UTF16PtrFromString(username)
		if err != nil {
			return err
		}
		passPtr, err = windows.UTF16PtrFromString(password)
		if err != nil {
			return err
		}
	}
	nr := netResourceW{
		Type:       resourceTypeDisk,
		RemoteName: remotePtr,
	}
	r, _, _ := procWNetAddConnection2W.Call(
		uintptr(unsafe.Pointer(&nr)),
		uintptr(unsafe.Pointer(passPtr)),
		uintptr(unsafe.Pointer(userPtr)),
		0,
	)
	// 0 = NO_ERROR, 1219 = ERROR_SESSION_CREDENTIAL_CONFLICT (session already exists)
	if r == 0 || r == 1219 {
		return nil
	}
	return windows.Errno(r)
}

//go:build windows

package winx

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	minVfgDriver = 57065 // 570.65

	cuAttrMajor = 75
	cuAttrMinor = 76

	nvapiInitialize       = 0x0150E828
	nvapiGetDriverVersion = 0x2926AAAD
)

var (
	nvcudaDLL  = windows.NewLazySystemDLL("nvcuda.dll")
	nvapiDLL   = windows.NewLazySystemDLL("nvapi64.dll")
	wintrust   = windows.NewLazySystemDLL("wintrust.dll")
	procProv   = wintrust.NewProc("WTHelperProvDataFromStateData")
	procSigner = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	procCert   = wintrust.NewProc("WTHelperGetProvCertFromChain")
)

// NvidiaVfg says whether NVIDIA Video Frame Generation can run here: an RTX
// 40 or 50 card (CUDA compute capability 8.9 and later) with a driver of
// 570.65 or newer. It is looked up once.
var NvidiaVfg = sync.OnceValue(func() NvidiaVfgHW {
	var hw NvidiaVfgHW
	v, ok := nvidiaDriver()
	if ok {
		hw.Driver = fmt.Sprintf("%d.%02d", v/100, v%100)
	}
	hw.Supported = ok && v >= minVfgDriver && cudaAda()
	return hw
})

// cudaAda says one of the CUDA devices is of the Ada generation or later.
func cudaAda() bool {
	cuInit := nvcudaDLL.NewProc("cuInit")
	count := nvcudaDLL.NewProc("cuDeviceGetCount")
	get := nvcudaDLL.NewProc("cuDeviceGet")
	attr := nvcudaDLL.NewProc("cuDeviceGetAttribute")
	for _, p := range []*windows.LazyProc{cuInit, count, get, attr} {
		if p.Find() != nil {
			return false
		}
	}
	var n int32
	if r, _, _ := cuInit.Call(0); r != 0 {
		return false
	}
	if r, _, _ := count.Call(uintptr(unsafe.Pointer(&n))); r != 0 {
		return false
	}
	for i := range n {
		var dev, major, minor int32
		if r, _, _ := get.Call(uintptr(unsafe.Pointer(&dev)), uintptr(i)); r != 0 {
			continue
		}
		r1, _, _ := attr.Call(uintptr(unsafe.Pointer(&major)), cuAttrMajor, uintptr(dev))
		r2, _, _ := attr.Call(uintptr(unsafe.Pointer(&minor)), cuAttrMinor, uintptr(dev))
		if r1 == 0 && r2 == 0 && (major > 8 || major == 8 && minor >= 9) {
			return true
		}
	}
	return false
}

// nvidiaDriver is the driver's version times a hundred (57065 for 570.65).
func nvidiaDriver() (uint32, bool) {
	query := nvapiDLL.NewProc("nvapi_QueryInterface")
	if query.Find() != nil {
		return 0, false
	}
	initialize, _, _ := query.Call(nvapiInitialize)
	version, _, _ := query.Call(nvapiGetDriverVersion)
	if initialize == 0 || version == 0 {
		return 0, false
	}
	if r, _, _ := syscall.SyscallN(initialize); int32(r) != 0 {
		return 0, false
	}
	var v uint32
	var branch [64]byte
	r, _, _ := syscall.SyscallN(version, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&branch[0])))
	return v, int32(r) == 0 && v > 0
}

// VerifyNvidiaSignature checks that path carries a valid Authenticode
// signature and that NVIDIA Corporation made it.
func VerifyNvidiaSignature(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: name}
	data := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
	}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	}()
	if err != nil {
		return err
	}
	if who := signerName(data.StateData); who != "NVIDIA Corporation" {
		return fmt.Errorf("signed by %q", who)
	}
	return nil
}

// signerName is the common name of the certificate that signed the file of a
// verification still open.
func signerName(state windows.Handle) string {
	if procProv.Find() != nil || procSigner.Find() != nil || procCert.Find() != nil {
		return ""
	}
	prov, _, _ := procProv.Call(uintptr(state))
	if prov == 0 {
		return ""
	}
	signer, _, _ := procSigner.Call(prov, 0, 0, 0)
	if signer == 0 {
		return ""
	}
	// CRYPT_PROVIDER_CERT: its size, then the certificate.
	cert, _, _ := procCert.Call(signer, 0)
	if cert == 0 {
		return ""
	}
	ctx := (*struct {
		size uint32
		cert *windows.CertContext
	})(*(*unsafe.Pointer)(unsafe.Pointer(&cert))).cert
	if ctx == nil {
		return ""
	}
	var buf [256]uint16
	n := windows.CertGetNameString(ctx, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &buf[0], uint32(len(buf)))
	if n <= 1 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func eachProcess(f func(e *windows.ProcessEntry32) bool) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !f(&e) {
			return
		}
	}
}

// HasChild says the process pid has a child running the program name.
func HasChild(pid int, name string) bool {
	found := false
	eachProcess(func(e *windows.ProcessEntry32) bool {
		found = e.ParentProcessID == uint32(pid) && strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name)
		return !found
	})
	return found
}

// StopProgram ends every process running this very file, and waits for it.
func StopProgram(path string) error {
	want, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var errs []error
	eachProcess(func(e *windows.ProcessEntry32) bool {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), filepath.Base(path)) {
			return true
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, e.ProcessID)
		if err != nil {
			return true // gone already
		}
		defer windows.CloseHandle(h)
		var buf [windows.MAX_LONG_PATH]uint16
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
			return true
		}
		if is, err := os.Stat(windows.UTF16ToString(buf[:n])); err != nil || !os.SameFile(is, want) {
			return true
		}
		if err := windows.TerminateProcess(h, 0); err != nil {
			errs = append(errs, err)
			return true
		}
		_, _ = windows.WaitForSingleObject(h, uint32((2 * time.Second).Milliseconds()))
		return true
	})
	return errors.Join(errs...)
}

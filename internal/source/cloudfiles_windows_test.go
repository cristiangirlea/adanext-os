//go:build windows && (amd64 || arm64)

package source

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A throwaway Cloud Files sync root: the test is its provider, so a
// placeholder's content arrives through the cloud filter as an online-only
// file's does, with no sync client and no network. The structs are laid out
// by hand for 64-bit Windows. If the test process dies before its cleanups
// run, the sync root stays registered for a temp path that no longer exists;
// a later run registers its own path and is not affected.

var (
	cldapi              = windows.NewLazySystemDLL("cldapi.dll")
	cfRegisterSyncRoot  = cldapi.NewProc("CfRegisterSyncRoot")
	cfUnregisterSync    = cldapi.NewProc("CfUnregisterSyncRoot")
	cfConnectSyncRoot   = cldapi.NewProc("CfConnectSyncRoot")
	cfDisconnectSync    = cldapi.NewProc("CfDisconnectSyncRoot")
	cfCreatePlaceholder = cldapi.NewProc("CfCreatePlaceholders")
	cfExecute           = cldapi.NewProc("CfExecute")
)

type cfSyncRegistration struct {
	StructSize             uint32
	ProviderName           *uint16
	ProviderVersion        *uint16
	SyncRootIdentity       *byte
	SyncRootIdentityLength uint32
	FileIdentity           *byte
	FileIdentityLength     uint32
	ProviderID             windows.GUID
}

type cfSyncPolicies struct {
	StructSize                              uint32
	HydrationPrimary, HydrationModifier     uint16
	PopulationPrimary, PopulationModifier   uint16
	InSync, HardLink, PlaceholderManagement uint32
}

type cfCallbackRegistration struct {
	Type     uint32
	Callback uintptr
}

type cfCallbackInfo struct {
	StructSize             uint32
	ConnectionKey          int64
	CallbackContext        uintptr
	VolumeGUIDName         *uint16
	VolumeDOSName          *uint16
	VolumeSerialNumber     uint32
	SyncRootFileID         int64
	SyncRootIdentity       uintptr
	SyncRootIdentityLength uint32
	FileID                 int64
	FileSize               int64
	FileIdentity           *byte
	FileIdentityLength     uint32
	NormalizedPath         *uint16
	TransferKey            int64
	PriorityHint           uint8
	CorrelationVector      uintptr
	ProcessInfo            uintptr
	RequestKey             int64
}

type cfOperationInfo struct {
	StructSize        uint32
	Type              uint32
	ConnectionKey     int64
	TransferKey       int64
	CorrelationVector uintptr
	SyncStatus        uintptr
	RequestKey        int64
}

type cfTransferData struct {
	ParamSize        uint32
	_                uint32
	Flags            uint32
	CompletionStatus int32
	Buffer           uintptr
	Offset           int64
	Length           int64
}

type cfPlaceholderCreateInfo struct {
	RelativeFileName                                        *uint16
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	FileAttributes                                          uint32
	FileSize                                                int64
	FileIdentity                                            *byte
	FileIdentityLength                                      uint32
	Flags                                                   uint32
	Result                                                  int32
	CreateUsn                                               int64
}

var (
	cloudMu      sync.Mutex
	cloudContent = map[string][]byte{} // file identity -> content
	cloudFetches = map[string]int{}
	// The callback table outlives every connection: one callback, made once.
	cloudCallbacks = sync.OnceValue(func() []cfCallbackRegistration {
		return []cfCallbackRegistration{{Type: 0, Callback: syscall.NewCallback(onFetchData)}, {Type: 0xffffffff}} // FETCH_DATA, then the end
	})
)

// cloudUnavailable are the HRESULTs of a Windows without the cloud filter
// or a volume that cannot hold a sync root; any other failure is the test's.
var cloudUnavailable = map[uint32]bool{
	win32HRESULT(windows.ERROR_INVALID_FUNCTION):                true,
	win32HRESULT(windows.ERROR_NOT_SUPPORTED):                   true,
	win32HRESULT(windows.ERROR_CLOUD_FILE_PROVIDER_NOT_RUNNING): true,
	win32HRESULT(windows.ERROR_CLOUD_FILE_NOT_SUPPORTED):        true,
}

// win32HRESULT is HRESULT_FROM_WIN32.
func win32HRESULT(e syscall.Errno) uint32 { return 0x80070000 | uint32(e)&0xFFFF }

// onFetchData answers the filter's request for a placeholder's data with
// the whole file, as a sync client hydrating it would.
func onFetchData(info *cfCallbackInfo, _ uintptr) uintptr {
	id := string(unsafe.Slice(info.FileIdentity, info.FileIdentityLength))
	cloudMu.Lock()
	data := cloudContent[id]
	cloudFetches[id]++
	cloudMu.Unlock()
	op := cfOperationInfo{StructSize: uint32(unsafe.Sizeof(cfOperationInfo{})), ConnectionKey: info.ConnectionKey, TransferKey: info.TransferKey, RequestKey: info.RequestKey}
	p := cfTransferData{ParamSize: uint32(unsafe.Sizeof(cfTransferData{})), Length: int64(len(data))}
	if len(data) > 0 {
		p.Buffer = uintptr(unsafe.Pointer(&data[0]))
	}
	cfExecute.Call(uintptr(unsafe.Pointer(&op)), uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(data)
	return 0
}

// cloudRoot registers dir as a sync root served by this test, removed when
// the test ends; it skips where the cloud filter is not available.
func cloudRoot(t *testing.T) string {
	t.Helper()
	if err := cldapi.Load(); err != nil {
		t.Skipf("no Cloud Files API: %v", err)
	}
	dir := tempDir(t)
	root, _ := windows.UTF16PtrFromString(dir)
	name, _ := windows.UTF16PtrFromString("AdaNext source test")
	version, _ := windows.UTF16PtrFromString("1")
	identity := []byte(dir)
	reg := cfSyncRegistration{StructSize: uint32(unsafe.Sizeof(cfSyncRegistration{})), ProviderName: name, ProviderVersion: version,
		SyncRootIdentity: &identity[0], SyncRootIdentityLength: uint32(len(identity)),
		ProviderID: windows.GUID{Data1: 0x5a7c3e11, Data2: 0xad0e, Data3: 0x4f6b, Data4: [8]byte{0x9a, 0x10, 0x3c, 0x5e, 0x21, 0x83, 0x6d, 0x4b}}}
	// Full hydration, and always-full population so the filter never asks to list a directory.
	pol := cfSyncPolicies{StructSize: uint32(unsafe.Sizeof(cfSyncPolicies{})), HydrationPrimary: 2, PopulationPrimary: 3}
	hr, _, _ := cfRegisterSyncRoot.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&reg)), uintptr(unsafe.Pointer(&pol)), 0)
	runtime.KeepAlive(identity)
	if cloudUnavailable[uint32(hr)] {
		t.Skipf("no cloud filter here: registering a sync root: HRESULT %#x", uint32(hr))
	}
	if hr != 0 {
		t.Fatalf("registering a sync root: HRESULT %#x", uint32(hr))
	}
	t.Cleanup(func() { cfUnregisterSync.Call(uintptr(unsafe.Pointer(root))) })
	table := cloudCallbacks()
	var key int64
	if hr, _, _ := cfConnectSyncRoot.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&table[0])), 0, 0, uintptr(unsafe.Pointer(&key))); hr != 0 {
		t.Fatalf("connecting the sync root: HRESULT %#x", uint32(hr))
	}
	t.Cleanup(func() { cfDisconnectSync.Call(uintptr(key)) })
	return dir
}

// onlineOnly replaces path, under a cloudRoot, with an online-only file
// whose content the provider serves on the first read.
func onlineOnly(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	id := path
	cloudMu.Lock()
	cloudContent[id] = content
	cloudMu.Unlock()
	base, _ := windows.UTF16PtrFromString(filepath.Dir(path))
	rel, _ := windows.UTF16PtrFromString(filepath.Base(path))
	now := time.Now().UnixNano()/100 + 116444736000000000 // a FILETIME
	idBytes := []byte(id)
	info := cfPlaceholderCreateInfo{RelativeFileName: rel, CreationTime: now, LastAccessTime: now, LastWriteTime: now, ChangeTime: now,
		FileAttributes: windows.FILE_ATTRIBUTE_NORMAL, FileSize: int64(len(content)),
		FileIdentity: &idBytes[0], FileIdentityLength: uint32(len(idBytes)), Flags: 2} // MARK_IN_SYNC
	var done uint32
	hr, _, _ := cfCreatePlaceholder.Call(uintptr(unsafe.Pointer(base)), uintptr(unsafe.Pointer(&info)), 1, 0, uintptr(unsafe.Pointer(&done)))
	runtime.KeepAlive(idBytes)
	if hr != 0 || info.Result != 0 {
		t.Fatalf("creating a placeholder for %s: HRESULT %#x, result %#x", path, uint32(hr), uint32(info.Result))
	}
	if !isOnlineOnly(path) {
		t.Fatalf("%s is not an online-only placeholder", path)
	}
}

// isOnlineOnly is a placeholder whose content has not been fetched.
func isOnlineOnly(path string) bool {
	attrs, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(path))
	const recallOnDataAccess = 0x400000
	return err == nil && attrs&recallOnDataAccess != 0 && attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func cloudFetchCount(path string) int {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	return cloudFetches[path]
}

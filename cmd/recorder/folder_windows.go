package main

/*
#cgo LDFLAGS: -lole32 -luuid
#define COBJMACROS
#include <windows.h>
#include <shobjidl.h>

// pick_folder: 1 - chosen, 0 - given up, -1 - failed.
static int pick_folder(ULONG_PTR owner, const wchar_t *title, const wchar_t *start, wchar_t *out, int n) {
	if (FAILED(CoInitializeEx(NULL, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE))) return -1;
	int res = -1;
	IFileOpenDialog *d = NULL;
	if (SUCCEEDED(CoCreateInstance(&CLSID_FileOpenDialog, NULL, CLSCTX_INPROC_SERVER, &IID_IFileOpenDialog, (void **)&d))) {
		FILEOPENDIALOGOPTIONS o = 0;
		IFileOpenDialog_GetOptions(d, &o);
		IFileOpenDialog_SetOptions(d, o | FOS_PICKFOLDERS | FOS_FORCEFILESYSTEM | FOS_PATHMUSTEXIST);
		IFileOpenDialog_SetTitle(d, title);
		IShellItem *it = NULL;
		if (SUCCEEDED(SHCreateItemFromParsingName(start, NULL, &IID_IShellItem, (void **)&it))) {
			IFileOpenDialog_SetFolder(d, it);
			IShellItem_Release(it);
		}
		HRESULT r = IFileOpenDialog_Show(d, (HWND)owner);
		if (r == HRESULT_FROM_WIN32(ERROR_CANCELLED)) res = 0;
		else if (SUCCEEDED(r) && SUCCEEDED(IFileOpenDialog_GetResult(d, &it))) {
			LPWSTR p = NULL;
			if (SUCCEEDED(IShellItem_GetDisplayName(it, SIGDN_FILESYSPATH, &p))) {
				if (lstrlenW(p) < n) {
					lstrcpynW(out, p, n);
					res = 1;
				}
				CoTaskMemFree(p);
			}
			IShellItem_Release(it);
		}
		IFileOpenDialog_Release(d);
	}
	CoUninitialize();
	return res;
}
*/
import "C"

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"aidevance-recorder/lang"
)

// pickFolder - Windows's own window for it; "" - the person gave it up.
func pickFolder(owner uintptr, now string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	title, _ := windows.UTF16PtrFromString(lang.T("Recordings folder", "Папка для записей"))
	start, err := windows.UTF16PtrFromString(now)
	if err != nil {
		return "", err
	}
	var out [1024]uint16
	switch C.pick_folder(C.ULONG_PTR(owner), (*C.wchar_t)(unsafe.Pointer(title)), (*C.wchar_t)(unsafe.Pointer(start)),
		(*C.wchar_t)(unsafe.Pointer(&out[0])), C.int(len(out))) {
	case 1:
		return windows.UTF16ToString(out[:]), nil
	case 0:
		return "", nil
	}
	return "", lang.E("the folder window did not open", "окно выбора папки не открылось")
}

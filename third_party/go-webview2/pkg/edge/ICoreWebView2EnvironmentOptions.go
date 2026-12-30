//go:build windows
// +build windows

package edge

import (
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32EnvOptsDLL   = windows.NewLazySystemDLL("ole32.dll")
	procCoTaskMemAlloc = ole32EnvOptsDLL.NewProc("CoTaskMemAlloc")

	iidIUnknown                         = *NewGUID("{00000000-0000-0000-C000-000000000046}")
	iidICoreWebView2EnvironmentOptions  = *NewGUID("{2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}")
)

const (
	hrOK          uintptr = 0x00000000
	hrNoInterface uintptr = 0x80004002
)

type iCoreWebView2EnvironmentOptionsVtbl struct {
	_IUnknownVtbl
	GetAdditionalBrowserArguments             ComProc
	PutAdditionalBrowserArguments             ComProc
	GetLanguage                               ComProc
	PutLanguage                               ComProc
	GetTargetCompatibleBrowserVersion         ComProc
	PutTargetCompatibleBrowserVersion         ComProc
	GetAllowSingleSignOnUsingOSPrimaryAccount ComProc
	PutAllowSingleSignOnUsingOSPrimaryAccount ComProc
}

type iCoreWebView2EnvironmentOptions struct {
	vtbl            *iCoreWebView2EnvironmentOptionsVtbl
	additionalArgs  string
}

func allocCoTaskUTF16(s string) uintptr {
	if s == "" {
		return 0
	}
	u16 := utf16.Encode([]rune(s))
	u16 = append(u16, 0)
	byteLen := uintptr(len(u16) * 2)
	ptr, _, _ := procCoTaskMemAlloc.Call(byteLen)
	if ptr == 0 {
		return 0
	}
	dst := (*[1 << 20]uint16)(unsafe.Pointer(ptr))[:len(u16):len(u16)]
	copy(dst, u16)
	return ptr
}

func _ICoreWebView2EnvOptsQueryInterface(this *iCoreWebView2EnvironmentOptions, riid *GUID, ppvObject *uintptr) uintptr {
	if ppvObject == nil {
		return hrNoInterface
	}
	if riid != nil && (*riid == iidIUnknown || *riid == iidICoreWebView2EnvironmentOptions) {
		*ppvObject = uintptr(unsafe.Pointer(this))
		return hrOK
	}
	*ppvObject = 0
	return hrNoInterface
}

func _ICoreWebView2EnvOptsAddRef(this *iCoreWebView2EnvironmentOptions) uintptr {
	return 1
}

func _ICoreWebView2EnvOptsRelease(this *iCoreWebView2EnvironmentOptions) uintptr {
	return 1
}

func _ICoreWebView2EnvOptsGetAdditionalBrowserArguments(this *iCoreWebView2EnvironmentOptions, value *uintptr) uintptr {
	if value != nil {
		*value = allocCoTaskUTF16(this.additionalArgs)
	}
	return hrOK
}

func _ICoreWebView2EnvOptsPutAdditionalBrowserArguments(this *iCoreWebView2EnvironmentOptions, value uintptr) uintptr {
	return hrOK
}

func _ICoreWebView2EnvOptsGetLanguage(this *iCoreWebView2EnvironmentOptions, value *uintptr) uintptr {
	if value != nil {
		*value = 0
	}
	return hrOK
}

func _ICoreWebView2EnvOptsPutLanguage(this *iCoreWebView2EnvironmentOptions, value uintptr) uintptr {
	return hrOK
}

func _ICoreWebView2EnvOptsGetTargetVersion(this *iCoreWebView2EnvironmentOptions, value *uintptr) uintptr {
	if value != nil {
		// WebView2Loader requires a valid 4-part minimum compatible browser version string;
		// returning NULL/empty causes CreateCoreWebView2EnvironmentWithOptions to fail with E_INVALIDARG (0x80070057).
		*value = allocCoTaskUTF16("89.0.774.44")
	}
	return hrOK
}

func _ICoreWebView2EnvOptsPutTargetVersion(this *iCoreWebView2EnvironmentOptions, value uintptr) uintptr {
	return hrOK
}

func _ICoreWebView2EnvOptsGetAllowSSO(this *iCoreWebView2EnvironmentOptions, value *int32) uintptr {
	if value != nil {
		*value = 0
	}
	return hrOK
}

func _ICoreWebView2EnvOptsPutAllowSSO(this *iCoreWebView2EnvironmentOptions, value int32) uintptr {
	return hrOK
}

var iCoreWebView2EnvironmentOptionsFn = iCoreWebView2EnvironmentOptionsVtbl{
	_IUnknownVtbl: _IUnknownVtbl{
		QueryInterface: NewComProc(_ICoreWebView2EnvOptsQueryInterface),
		AddRef:         NewComProc(_ICoreWebView2EnvOptsAddRef),
		Release:        NewComProc(_ICoreWebView2EnvOptsRelease),
	},
	GetAdditionalBrowserArguments:             NewComProc(_ICoreWebView2EnvOptsGetAdditionalBrowserArguments),
	PutAdditionalBrowserArguments:             NewComProc(_ICoreWebView2EnvOptsPutAdditionalBrowserArguments),
	GetLanguage:                               NewComProc(_ICoreWebView2EnvOptsGetLanguage),
	PutLanguage:                               NewComProc(_ICoreWebView2EnvOptsPutLanguage),
	GetTargetCompatibleBrowserVersion:         NewComProc(_ICoreWebView2EnvOptsGetTargetVersion),
	PutTargetCompatibleBrowserVersion:         NewComProc(_ICoreWebView2EnvOptsPutTargetVersion),
	GetAllowSingleSignOnUsingOSPrimaryAccount: NewComProc(_ICoreWebView2EnvOptsGetAllowSSO),
	PutAllowSingleSignOnUsingOSPrimaryAccount: NewComProc(_ICoreWebView2EnvOptsPutAllowSSO),
}

func newICoreWebView2EnvironmentOptions(additionalArgs string) *iCoreWebView2EnvironmentOptions {
	return &iCoreWebView2EnvironmentOptions{
		vtbl:           &iCoreWebView2EnvironmentOptionsFn,
		additionalArgs: additionalArgs,
	}
}

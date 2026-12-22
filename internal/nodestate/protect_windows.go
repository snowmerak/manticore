package nodestate

import (
	"bytes"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Protect both existing state and new files (including atomic replacements)
// from permissive access rules inherited from higher up in LocalAppData.
func restrict(path string, dir bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	flags := ""
	if dir {
		flags = "OICI"
	}
	ace := "(A;" + flags + ";FA;;;"
	sd, err := windows.SecurityDescriptorFromString("D:P" + ace + user.User.Sid.String() + ")" + ace + "SY)")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil)
}

type dpapi []byte

func newProtector(id string, _ []byte) (protector, error) {
	return dpapi(header + id), nil
}

func (d dpapi) seal(plain []byte) ([]byte, error)  { return d.transform(plain, true) }
func (d dpapi) open(sealed []byte) ([]byte, error) { return d.transform(sealed, false) }
func (d dpapi) discard(string)                     {}

func (d dpapi) transform(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > 1<<32-1 {
		return nil, errInvalid
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	entropy := windows.DataBlob{Size: uint32(len(d)), Data: &d[0]}
	var out windows.DataBlob
	var err error
	// Current user scope, no UI even on automatic startup.
	if encrypt {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }()
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return bytes.Clone(buf), nil
}

func forgetKey(string) error { return nil }

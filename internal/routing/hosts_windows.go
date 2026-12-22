package routing

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"time"
)

// Keep the system file, its permissions, comments and unrelated lines intact.
// Serialize our own writers and refuse to overwrite concurrent external edits.
func openHosts(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var h windows.Handle
	for attempt := 0; attempt < 20; attempt++ {
		h, err = windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)

	var info windows.ByHandleFileInformation
	if err = windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = f.Close()
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.NumberOfLinks != 1 {
		_ = f.Close()
		return nil, errors.New("링크된 hosts 파일은 수정하지 않습니다")
	}
	return f, nil
}

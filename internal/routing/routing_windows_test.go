package routing

import (
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wintun"
	"os"
	"testing"
)

func TestInstalledDriverLibrary(t *testing.T) {
	if os.Getenv("MANTICORE_TEST_LMS") != "1" {
		t.Skip("opt-in only")
	}
	path, err := driverPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		t.Fatal(err)
	}
	version, err := wintun.RunningVersion()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Wintun version %x", version)
}

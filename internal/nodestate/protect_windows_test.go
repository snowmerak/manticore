package nodestate

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func setupKeyring(*testing.T) {}

func TestPrivateDACL(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteState("test", []byte("data")); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, filepath.Join(dir, filename)} {
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl := sd.String()
		if strings.Count(acl, "(A;") != 2 || !strings.Contains(acl, ";;;SY)") ||
			!strings.Contains(acl, ";;;"+user.User.Sid.String()+")") {
			t.Fatal("expected access only for current user and SYSTEM")
		}
	}
}

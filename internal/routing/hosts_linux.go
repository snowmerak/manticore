package routing

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func openHosts(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var info unix.Stat_t
	err = unix.Fstat(int(f.Fd()), &info)
	if err == nil && (info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1) {
		err = errors.New("일반 hosts 파일만 수정할 수 있습니다")
	}
	if err == nil {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

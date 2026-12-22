package routing

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"regexp"
	"strings"
)

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
var errNameTaken = errors.New("이름을 시스템에서 이미 사용하고 있습니다")

// Alias leaves room for the profile port and collision suffix in a DNS label.
func Alias(name string, port, suffix int) string {
	base := strings.TrimRight(name[:min(len(name), 48)], "-")
	if suffix <= 1 {
		return fmt.Sprintf("%s-%d", base, port)
	}
	return fmt.Sprintf("%s-%d-%d", base, port, suffix)
}

func ValidName(name string) bool {
	switch name {
	case "localhost", "localhost6", "wpad", "isatap", "broadcasthost", "local", "ip6-localhost":
		return false
	}
	return label.MatchString(name) && strings.Trim(name, "0123456789") != ""
}

func hostsLine(name string, ip netip.Addr) string {
	return ip.String() + "\t" + name + "\t# Manticore TCP"
}

func editHosts(data []byte, name string, ip netip.Addr, add bool) ([]byte, error) {
	if !ValidName(name) || !netip.MustParsePrefix("198.19.0.0/16").Contains(ip) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("hosts 파일 또는 기기 이름을 확인하세요")
	}
	line := hostsLine(name, ip)
	found := false
	var result bytes.Buffer
	for raw := range bytes.Lines(data) {
		entry := strings.TrimRight(string(raw), "\r\n")
		if entry == line {
			found = true
			if !add {
				continue
			}
		} else if add {
			fields, _, _ := strings.Cut(strings.TrimPrefix(entry, "\ufeff"), "#")
			words := strings.Fields(fields)
			for i, word := range words {
				if i > 0 && strings.EqualFold(strings.TrimSuffix(word, "."), name) {
					return nil, fmt.Errorf("%s %w", name, errNameTaken)
				}
			}
		}
		result.Write(raw)
	}
	if add && !found {
		if len(data) > 0 && data[len(data)-1] != '\n' {
			result.WriteString("\r\n")
		}
		result.WriteString(line + "\r\n")
	}
	return result.Bytes(), nil
}

func updateHosts(path, name string, ip netip.Addr, add bool) error {
	f, err := openHosts(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	before, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	after, err := editHosts(before, name, ip, add)
	if err != nil || bytes.Equal(before, after) {
		return err
	}
	// Only write the changed suffix. When adding, this is just an append.
	offset := 0
	for offset < len(before) && offset < len(after) && before[offset] == after[offset] {
		offset++
	}
	write := func(data []byte) error {
		if _, err := f.WriteAt(data[offset:], int64(offset)); err != nil {
			return err
		}
		if err := f.Truncate(int64(len(data))); err != nil {
			return err
		}
		return f.Sync()
	}
	if err := write(after); err != nil {
		return errors.Join(err, write(before))
	}
	return nil
}

// Package nodestate protects the complete tsnet state of one local profile.
package nodestate

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"tailscale.com/atomicfile"
	"tailscale.com/ipn"
)

const (
	filename = "tailscaled.state"
	header   = "Manticore\x00state\x01"
)

var errInvalid = errors.New("invalid or unsupported node state")

type protector interface {
	seal([]byte) ([]byte, error)
	open([]byte) ([]byte, error)
	discard(id string)
}

type state map[ipn.StateKey][]byte

type store struct {
	mu    sync.Mutex
	path  string
	crypt protector
	data  state
}

// Open finishes migration before handing any credentials to tsnet.
func Open(dir, id string) (ipn.StateStore, error) {
	return load(dir, id, false)
}

// Migrate protects legacy profiles even when they are paused or cannot listen.
// Avoid unlocking an already encrypted keyring entry just to keep a node paused.
func Migrate(dir, id string) error {
	_, err := load(dir, id, true)
	return err
}

func load(dir, id string, migrateOnly bool) (*store, error) {
	path := filepath.Join(dir, filename)
	info, err := os.Lstat(path)
	missing := errors.Is(err, os.ErrNotExist)
	if missing && migrateOnly {
		return nil, nil
	}
	if err != nil && !missing {
		return nil, err
	}
	if !missing && !info.Mode().IsRegular() {
		return nil, errInvalid
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	// Do not change permissions on another directory via a profile symlink.
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errInvalid
	}
	if err := restrict(dir, true); err != nil {
		return nil, err
	}
	var raw []byte
	if !missing {
		if err := restrict(path, false); err != nil {
			return nil, err
		}
		raw, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		defer clear(raw)
	}
	s := &store{path: path, data: make(state)}
	if payload, encrypted := bytes.CutPrefix(raw, []byte(header)); encrypted {
		if len(payload) == 0 {
			return nil, errInvalid
		}
		if migrateOnly {
			return nil, nil
		}
		s.crypt, err = newProtector(id, payload)
		if err != nil {
			return nil, err
		}
		plain, err := s.crypt.open(payload)
		if err != nil {
			return nil, err
		}
		defer clear(plain)
		if json.Unmarshal(plain, &s.data) != nil || s.data == nil {
			return nil, errInvalid
		}
		return s, nil
	}
	// The legacy tsnet FileStore is a JSON object of base64 values. Never
	// interpret a truncated file or unknown format as a fresh identity.
	if !missing && (json.Unmarshal(raw, &s.data) != nil || s.data == nil) {
		return nil, errInvalid
	}
	s.crypt, err = newProtector(id, nil)
	if err != nil {
		return nil, err
	}
	if err := s.commit(s.data, true); err != nil {
		s.crypt.discard(id)
		return nil, err
	}
	return s, nil
}

func (s *store) ReadState(k ipn.StateKey) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[k]
	if !ok {
		return nil, ipn.ErrStateNotExist
	}
	return bytes.Clone(v), nil
}

func (s *store) WriteState(k ipn.StateKey, v []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.data[k]; ok == (v != nil) && bytes.Equal(old, v) {
		return nil
	}
	next := maps.Clone(s.data)
	if v == nil {
		delete(next, k)
	} else {
		next[k] = bytes.Clone(v)
	}
	return s.commit(next, false)
}

func (s *store) commit(next state, verify bool) error {
	plain, err := json.Marshal(next)
	if err != nil {
		return err
	}
	defer clear(plain)
	sealed, err := s.crypt.seal(plain)
	if err != nil {
		return err
	}
	if verify {
		check, err := s.crypt.open(sealed)
		defer clear(check)
		if err != nil || !bytes.Equal(plain, check) {
			return errInvalid
		}
	}
	if err := atomicfile.WriteFile(s.path, append([]byte(header), sealed...), 0600); err != nil {
		return err
	}
	s.data = next
	return nil
}

// Remove deletes the file before retiring any external key.
func Remove(dir, id string) error {
	_, err := os.Stat(filepath.Join(dir, filename))
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return forgetKey(id)
}

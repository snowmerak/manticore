package nodestate

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"time"
)

func restrict(path string, dir bool) error {
	if dir {
		return os.Chmod(path, 0700)
	}
	return os.Chmod(path, 0600)
}

// Use the packaged libsecret client, never a command found through PATH.
var secretTool = "/usr/bin/secret-tool"

var errKeyring = errors.New("desktop keyring unavailable")

func keyring(id, operation string, input []byte, attrs ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	args := []string{operation}
	if operation == "store" {
		args = append(args, "--label=Manticore node "+id)
	}
	args = append(args, "application", "com.snowmerak.manticore", "profile", id)
	cmd := exec.CommandContext(ctx, secretTool, append(args, attrs...)...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		clear(out)
		return nil, errKeyring
	}
	return out, nil
}

// A fresh key reference prevents a retry or a restored legacy file from
// overwriting the key for a previously encrypted copy of the same profile.
const refSize = 16

type keyringCipher struct {
	ref  [refSize]byte
	aad  []byte
	aead cipher.AEAD
}

func (p *keyringCipher) discard(id string) {
	// Best effort. Never clear another key if a migration is interrupted.
	_, _ = keyring(id, "clear", nil, "key-id", hex.EncodeToString(p.ref[:]))
}

func newProtector(id string, sealed []byte) (_ protector, err error) {
	p := &keyringCipher{aad: []byte(header + id)}
	if sealed == nil {
		rand.Read(p.ref[:])
	} else if len(sealed) <= refSize {
		return nil, errInvalid
	} else {
		copy(p.ref[:], sealed)
	}
	ref := hex.EncodeToString(p.ref[:])
	var key [32]byte
	defer clear(key[:])
	if sealed == nil {
		rand.Read(key[:])
		encoded := hex.AppendEncode(nil, key[:])
		_, err = keyring(id, "store", encoded, "key-id", ref)
		clear(encoded)
		if err != nil {
			return nil, err
		}
		defer func() {
			if err != nil {
				p.discard(id)
			}
		}()
	}
	// Read back even a newly stored key before replacing the legacy file.
	encoded, err := keyring(id, "lookup", nil, "key-id", ref)
	defer clear(encoded)
	if err != nil || len(encoded) != hex.EncodedLen(len(key)) {
		return nil, errKeyring
	}
	var retrieved [32]byte
	defer clear(retrieved[:])
	if _, err := hex.Decode(retrieved[:], encoded); err != nil ||
		(sealed == nil && subtle.ConstantTimeCompare(retrieved[:], key[:]) != 1) {
		return nil, errKeyring
	}
	block, err := aes.NewCipher(retrieved[:])
	if err != nil {
		return nil, err
	}
	p.aead, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (p *keyringCipher) seal(plain []byte) ([]byte, error) {
	return p.aead.Seal(bytes.Clone(p.ref[:]), nil, plain, p.aad), nil
}

func (p *keyringCipher) open(sealed []byte) ([]byte, error) {
	if !bytes.HasPrefix(sealed, p.ref[:]) {
		return nil, errInvalid
	}
	return p.aead.Open(nil, nil, sealed[refSize:], p.aad)
}

func forgetKey(id string) error {
	if _, err := keyring(id, "clear", nil); err != nil {
		return errors.New("로컬 파일은 삭제했습니다. 키링에서 Manticore node " + id + " 항목을 확인해 주세요")
	}
	return nil
}

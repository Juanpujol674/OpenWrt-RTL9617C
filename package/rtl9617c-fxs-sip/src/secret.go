package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const keyPath = "/etc/tyvoice/device.key"

var errSecret = errors.New("RESET_PASSWORD")

// Never put the key in UCI or the firmware image. Require a new password
// after a device change or a restore without the original local key.
func deviceKey(path string, create bool) ([]byte, error) {
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, errSecret
		}
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, errSecret
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err == nil {
			_, err = f.Write(key)
			end := f.Close()
			if err != nil || end != nil {
				return nil, errSecret
			}
			return key, nil
		}
		if !os.IsExist(err) {
			return nil, errSecret
		}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) || info.Size() != 32 {
		return nil, errSecret
	}
	key, err := os.ReadFile(path)
	if err != nil || len(key) != 32 {
		return nil, errSecret
	}
	return key, nil
}

func (p profile) binding() []byte {
	// Identity and the signaling destination are bound to this credential.
	// Changing codecs or registration timing does not require re-entry.
	p.Codec = ""
	p.Expiry = 0
	p.Reconnect = false
	b, _ := json.Marshal(p)
	return b
}
func (p profile) seal(key []byte, password string) (string, error) {
	if _, err := p.account(password); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", errSecret
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return "", errSecret
	}
	return "v2." + base64.RawURLEncoding.EncodeToString(aead.Seal(nil, nil, []byte(password), p.binding())), nil
}
func (p profile) open(key []byte, secret string) (account, error) {
	if !strings.HasPrefix(secret, "v2.") || len(secret) > 512 {
		return account{}, errSecret
	}
	b, err := base64.RawURLEncoding.DecodeString(secret[3:])
	if err != nil {
		return account{}, errSecret
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return account{}, errSecret
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return account{}, errSecret
	}
	plain, err := aead.Open(nil, nil, b, p.binding())
	if err != nil {
		return account{}, errSecret
	}
	return p.account(string(plain))
}

// rpcd sends the form through stdin. There is deliberately no read/decrypt method.
func prepareSecret(path string, in io.Reader) map[string]string {
	var req struct{ Settings, Password, Secret string }
	fail := func(code string) map[string]string { return map[string]string{"error": code} }
	var s settings
	if json.NewDecoder(io.LimitReader(in, 16384)).Decode(&req) != nil || json.Unmarshal([]byte(req.Settings), &s) != nil {
		return fail("INVALID_FIELDS")
	}
	p, err := parseProfile(s)
	if err != nil {
		return fail(err.Error())
	}
	key, err := deviceKey(path, req.Password != "")
	if err != nil {
		return fail("RESET_PASSWORD")
	}
	if req.Password == "" {
		if _, err = p.open(key, req.Secret); err != nil {
			return fail("RESET_PASSWORD")
		}
		return map[string]string{"secret": req.Secret}
	}
	secret, err := p.seal(key, req.Password)
	if err != nil {
		return fail(err.Error())
	}
	return map[string]string{"secret": secret}
}

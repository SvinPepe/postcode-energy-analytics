package assistant

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
)

type vault struct {
	path string
	key  [32]byte
}

func newVault(path, secret string) vault {
	return vault{path: path, key: sha256.Sum256([]byte(secret))}
}
func (v vault) load() ([]byte, error) {
	raw, err := os.ReadFile(v.path)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(v.key[:])
	gcm, _ := cipher.NewGCM(block)
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("invalid encrypted assistant state")
	}
	return gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("postcode-assistant-v1"))
}
func (v vault) save(raw []byte) error {
	if v.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(v.path), 0700); err != nil {
		return err
	}
	block, _ := aes.NewCipher(v.key[:])
	gcm, _ := cipher.NewGCM(block)
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	encrypted := gcm.Seal(nonce, nonce, raw, []byte("postcode-assistant-v1"))
	f, err := os.CreateTemp(filepath.Dir(v.path), ".assistant-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(encrypted)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), v.path)
}

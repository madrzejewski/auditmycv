// Package storage keeps uploaded PDFs on disk, encrypted (AES-256-GCM).
// Anonymous scans: deleted once analyzed. Accounts: kept with the report (to
// refresh it with a newer engine), deleted with it. A sweep removes files
// that no scan wants any more (crashes, purges).
package storage

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const MaxAge = time.Hour

var idPattern = regexp.MustCompile(`^[0-9a-f-]{36}$`)

type Store struct {
	dir  string
	aead cipher.AEAD
}

func New(dir string, key []byte) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Store{dir: dir, aead: aead}, nil
}

func (s *Store) path(id string) (string, error) {
	if !idPattern.MatchString(id) {
		return "", errors.New("storage: invalid id")
	}
	return filepath.Join(s.dir, id+".pdf.enc"), nil
}

// Put encrypts data (AES-256-GCM, the scan id as associated data, so a file
// cannot be swapped for another scan's).
func (s *Store) Put(id string, data []byte) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := s.aead.Seal(nonce, nonce, data, []byte(id))
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s *Store) Get(id string) ([]byte, error) {
	p, err := s.path(id)
	if err != nil {
		return nil, err
	}
	sealed, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return nil, errors.New("storage: file too short")
	}
	data, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte(id))
	if err != nil {
		return nil, fmt.Errorf("storage: decrypt: %w", err)
	}
	return data, nil
}

// Exists reports whether the encrypted PDF of a scan is stored.
func (s *Store) Exists(id string) bool {
	p, err := s.path(id)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (s *Store) Delete(id string) error {
	p, err := s.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Sweep deletes files older than MaxAge that keep(id) does not claim.
// Returns how many were removed.
func (s *Store) Sweep(keep func(id string) bool) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || e.IsDir() || time.Since(info.ModTime()) < MaxAge {
			continue
		}
		id := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".tmp"), ".pdf.enc")
		if idPattern.MatchString(id) && keep(id) {
			continue
		}
		if os.Remove(filepath.Join(s.dir, e.Name())) == nil {
			removed++
		}
	}
	return removed, nil
}

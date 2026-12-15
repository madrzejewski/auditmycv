package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const (
	idA = "11111111-1111-1111-1111-111111111111"
	idB = "22222222-2222-2222-2222-222222222222"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(t.TempDir(), bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRoundTripIsEncrypted(t *testing.T) {
	s := newStore(t)
	pdf := []byte("%PDF-1.7 Jane Doe, jane@example.com")
	if err := s.Put(idA, pdf); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(s.dir, idA+".pdf.enc"))
	if bytes.Contains(raw, []byte("Jane")) {
		t.Fatal("the file on disk is not encrypted")
	}
	got, err := s.Get(idA)
	if err != nil || !bytes.Equal(got, pdf) {
		t.Fatalf("got %q, %v", got, err)
	}
	if !s.Exists(idA) || s.Delete(idA) != nil || s.Exists(idA) {
		t.Fatal("exists/delete")
	}
}

// A file moved to another scan's name does not decrypt: the id is bound to
// the ciphertext.
func TestSwappedFileRefused(t *testing.T) {
	s := newStore(t)
	if err := s.Put(idA, []byte("%PDF-1.7 a")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(s.dir, idA+".pdf.enc"), filepath.Join(s.dir, idB+".pdf.enc")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(idB); err == nil {
		t.Fatal("a swapped file was accepted")
	}
}

func TestInvalidIDRefused(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"../etc/passwd", "", "x"} {
		if s.Put(id, []byte("x")) == nil {
			t.Errorf("id %q accepted", id)
		}
	}
}

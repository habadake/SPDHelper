package session

import (
	"crypto/rand"
	"encoding/base64"

	"nimaime/spdhelper/internal/spd"
)

// The sandbox has an opaque origin and no helper cookies. The ticket is
// accepted only by the supplier proxy, and only while the parent session exists.
func (s *Store) SupplierTicket(id string) (string, error) {
	if !validID.MatchString(id) {
		return "", ErrMissing
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := s.aead.Seal(nonce, nonce, []byte(id), []byte("supplier-frame"))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (s *Store) SupplierID(ticket string) (string, error) {
	sealed, err := base64.RawURLEncoding.DecodeString(ticket)
	n := s.aead.NonceSize()
	if err != nil || len(sealed) != n+64+s.aead.Overhead() {
		return "", ErrMissing
	}
	id, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte("supplier-frame"))
	if err != nil || !validID.Match(id) {
		return "", ErrMissing
	}
	return string(id), nil
}

func (s *Store) Supplier(id string) (*spd.SupplierSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.read(id)
	if err != nil {
		return nil, err
	}
	if current.Supplier == nil {
		return &spd.SupplierSession{}, nil
	}
	return current.Supplier, nil
}

// Merge into the latest record so concurrent API responses and intranet
// refreshes cannot undo one another, or revive a logged-out session.
func (s *Store) UpdateSupplier(id string, update func(*spd.SupplierSession)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.read(id)
	if err != nil {
		return err
	}
	if current.Supplier == nil {
		current.Supplier = &spd.SupplierSession{}
	}
	update(current.Supplier)
	return s.write(id, current)
}

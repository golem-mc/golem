package chatsecurity

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
)

type Failure string

func (f Failure) Error() string { return string(f) }

const (
	InvalidPublicKey  Failure = "multiplayer.disconnect.invalid_public_key_signature"
	OlderPublicKey    Failure = "multiplayer.disconnect.expired_public_key"
	MissingProfileKey Failure = "chat.disabled.missingProfileKey"
	ExpiredProfileKey Failure = "chat.disabled.expiredProfileKey"
	ChainBroken       Failure = "chat.disabled.chain_broken"
	InvalidSignature  Failure = "chat.disabled.invalid_signature"
	OutOfOrderChat    Failure = "chat.disabled.out_of_order_chat"
)

type SessionData struct {
	ID                     uuid.UUID
	ExpiresAt              int64
	PublicKey, Certificate []byte
}

type Session struct {
	profile uuid.UUID
	data    SessionData
	key     *rsa.PublicKey
}

func (s *Session) Data() SessionData {
	d := s.data
	d.PublicKey = slices.Clone(d.PublicKey)
	d.Certificate = slices.Clone(d.Certificate)
	return d
}

type KeySet struct{ keys []*rsa.PublicKey }

func ParseKeys(encoded ...[]byte) (*KeySet, error) {
	set := &KeySet{}
	for _, der := range encoded {
		key, err := parseRSA(der)
		if err != nil {
			return nil, err
		}
		set.keys = append(set.keys, key)
	}
	return set, nil
}

func parseRSA(der []byte) (*rsa.PublicKey, error) {
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("chat key is not RSA")
	}
	return rsaKey, nil
}

func ValidateSession(profile uuid.UUID, data SessionData, old *Session, trusted *KeySet) (*Session, error) {
	if len(data.PublicKey) > 512 || len(data.Certificate) > 4096 {
		return nil, InvalidPublicKey
	}
	key, err := parseRSA(data.PublicKey)
	if err != nil {
		return nil, InvalidPublicKey
	}
	if old != nil {
		if old.data.ExpiresAt == data.ExpiresAt && bytes.Equal(old.data.PublicKey, data.PublicKey) && bytes.Equal(old.data.Certificate, data.Certificate) {
			return old, nil
		}
		if data.ExpiresAt < old.data.ExpiresAt {
			return nil, OlderPublicKey
		}
	}
	if trusted == nil || len(trusted.keys) == 0 {
		return nil, nil
	}
	payload := append([]byte{}, profile[:]...)
	payload = binary.BigEndian.AppendUint64(payload, uint64(data.ExpiresAt))
	payload = append(payload, data.PublicKey...)
	digest := sha1.Sum(payload)
	for _, serviceKey := range trusted.keys {
		if rsa.VerifyPKCS1v15(serviceKey, crypto.SHA1, digest[:], data.Certificate) == nil {
			data.PublicKey = slices.Clone(data.PublicKey)
			data.Certificate = slices.Clone(data.Certificate)
			return &Session{profile: profile, data: data, key: key}, nil
		}
	}
	return nil, InvalidPublicKey
}

func (s *Session) expired(now time.Time) bool {
	return time.UnixMilli(s.data.ExpiresAt).Before(now)
}

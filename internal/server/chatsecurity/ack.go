package chatsecurity

import "errors"

const WindowSize = 20

var ErrInvalidAck = errors.New("invalid chat acknowledgement")

var ErrTooManyPending = errors.New("too many pending chats")

type trackedEntry struct {
	signature        Signature
	pending, present bool
}

type Validator struct {
	tracked     []trackedEntry
	lastPending *Signature
}

func (v *Validator) init() {
	if v.tracked == nil {
		v.tracked = make([]trackedEntry, WindowSize)
	}
}

func (v *Validator) AddPending(signature Signature) error {
	v.init()
	if v.lastPending == nil || *v.lastPending != signature {
		v.tracked = append(v.tracked, trackedEntry{signature, true, true})
		v.lastPending = &signature
	}
	if len(v.tracked) > 4096 {
		return ErrTooManyPending
	}
	return nil
}

func (v *Validator) TrackedCount() int { v.init(); return len(v.tracked) }

func (v *Validator) ApplyOffset(offset int) error {
	v.init()
	if offset < 0 || offset > len(v.tracked)-WindowSize {
		return ErrInvalidAck
	}
	copy(v.tracked, v.tracked[offset:])
	clear(v.tracked[len(v.tracked)-offset:])
	v.tracked = v.tracked[:len(v.tracked)-offset]
	return nil
}

func (v *Validator) ApplyUpdate(offset int, acknowledged uint32, checksum byte) ([]Signature, error) {
	if err := v.ApplyOffset(offset); err != nil {
		return nil, err
	}
	if acknowledged>>WindowSize != 0 {
		return nil, ErrInvalidAck
	}
	lastSeen := make([]Signature, 0, WindowSize)
	for i := range WindowSize {
		entry := &v.tracked[i]
		if acknowledged&(1<<i) != 0 {
			if !entry.present {
				return nil, ErrInvalidAck
			}
			entry.pending = false
			lastSeen = append(lastSeen, entry.signature)
		} else {
			if entry.present && !entry.pending {
				return nil, ErrInvalidAck
			}
			*entry = trackedEntry{}
		}
	}
	if checksum != 0 && checksum != Checksum(lastSeen) {
		return nil, ErrInvalidAck
	}
	return lastSeen, nil
}

func Checksum(signatures []Signature) byte {
	checksum := int32(1)
	for _, signature := range signatures {
		hash := int32(1)
		for _, b := range signature {
			hash = 31*hash + int32(int8(b))
		}
		checksum = 31*checksum + hash
	}
	result := byte(checksum)
	if result == 0 {
		return 1
	}
	return result
}

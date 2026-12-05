package nbt

import (
	"encoding/binary"

	"github.com/google/uuid"
)

// UUIDToIntArray encodes a UUID as the four big-endian ints the chunk and entity formats keep a
// reference in.
func UUIDToIntArray(id uuid.UUID) IntArray {
	words := make(IntArray, 4)
	for i := range words {
		words[i] = int32(binary.BigEndian.Uint32(id[i*4:]))
	}
	return words
}

// UUIDFromIntArray decodes the UUID four big-endian ints name; ok is false for any other length.
func UUIDFromIntArray(words IntArray) (uuid.UUID, bool) {
	if len(words) != 4 {
		return uuid.Nil, false
	}
	var id uuid.UUID
	for i, w := range words {
		binary.BigEndian.PutUint32(id[i*4:], uint32(w))
	}
	return id, true
}

// UUIDWords reads the ints of a UUID from any shape the codec's int stream accepts.
func UUIDWords(tag Tag) (IntArray, bool) {
	switch v := tag.(type) {
	case IntArray:
		return v, true
	case ByteArray:
		words := make(IntArray, len(v))
		for i, b := range v {
			words[i] = int32(int8(b))
		}
		return words, true
	case LongArray:
		words := make(IntArray, len(v))
		for i, n := range v {
			words[i] = int32(n)
		}
		return words, true
	case List:
		words := make(IntArray, len(v.Items))
		for i, item := range v.Items {
			n, ok := IntValue(item)
			if !ok {
				return nil, false
			}
			words[i] = n
		}
		return words, true
	}
	return nil, false
}

// UUIDField reads a UUID field in either shape UUIDWords takes.
func UUIDField(c Compound, key string) (uuid.UUID, bool) {
	return UUIDElement(c[key])
}

// UUIDElement reads one tag as UUIDField reads a field.
func UUIDElement(tag Tag) (uuid.UUID, bool) {
	words, ok := UUIDWords(tag)
	if !ok {
		return uuid.Nil, false
	}
	return UUIDFromIntArray(words)
}

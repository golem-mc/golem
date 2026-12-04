package protocol

import (
	"encoding/binary"
	"fmt"
	"unicode/utf16"
)

type LegacyPing int

const (
	LegacyPingNone LegacyPing = iota
	LegacyPingV0
	LegacyPingV1
)

const legacyPingChannel = "MC|PingHost"

func ParseLegacyPing(in []byte) (LegacyPing, int) {
	if len(in) == 0 || in[0] != 0xFE {
		return LegacyPingNone, 0
	}
	rest := in[1:]
	if len(rest) == 0 {
		return LegacyPingV0, 0
	}
	if rest[0] != 1 {
		return LegacyPingNone, 0
	}
	rest = rest[1:]
	if len(rest) == 0 {
		return LegacyPingV1, 0
	}
	if version, ok := validPingHost(rest); ok {
		return LegacyPingV1, version
	}
	return LegacyPingNone, 0
}

func validPingHost(b []byte) (int, bool) {
	if b[0] != 0xFA {
		return 0, false
	}
	channel, b, ok := readLegacyString(b[1:])
	if !ok || channel != legacyPingChannel || len(b) < 2 {
		return 0, false
	}
	size := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	if len(b) != size || size < 1 {
		return 0, false
	}
	version := int(b[0])
	if version < 73 {
		return 0, false
	}
	_, b, ok = readLegacyString(b[1:])
	return version, ok && len(b) == 4 && int32(binary.BigEndian.Uint32(b)) <= 65535
}

func readLegacyString(b []byte) (s string, rest []byte, ok bool) {
	if len(b) < 2 {
		return "", nil, false
	}
	n := int(binary.BigEndian.Uint16(b))
	b = b[2:]
	if len(b) < n*2 {
		return "", nil, false
	}
	units := make([]uint16, n)
	for i := range units {
		units[i] = binary.BigEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units)), b[2*n:], true
}

func LegacyPingReply(kind LegacyPing, motd string, online, maxPlayers int) []byte {
	var body string
	if kind == LegacyPingV0 {
		body = fmt.Sprintf("%s§%d§%d", motd, online, maxPlayers)
	} else {
		body = fmt.Sprintf("§1\x00%d\x00%s\x00%s\x00%d\x00%d", 127, GameVersion, motd, online, maxPlayers)
	}
	units := utf16.Encode([]rune(body))
	out := make([]byte, 3, 3+2*len(units))
	out[0] = 0xFF
	binary.BigEndian.PutUint16(out[1:], uint16(len(units)))
	for _, u := range units {
		out = binary.BigEndian.AppendUint16(out, u)
	}
	return out
}

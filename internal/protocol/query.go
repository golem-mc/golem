package protocol

import (
	"encoding/binary"
	"strconv"
	"unicode/utf8"
)

const (
	QueryHandshake byte = 0x09
	QueryStat      byte = 0x00
)

type QueryRequest struct {
	Type      byte
	Session   [4]byte
	Challenge int32
	Full      bool
}

func ParseQueryRequest(data []byte) (QueryRequest, bool) {
	if len(data) < 7 || data[0] != 0xFE || data[1] != 0xFD {
		return QueryRequest{}, false
	}
	var q QueryRequest
	q.Type = data[2]
	copy(q.Session[:], data[3:7])
	switch q.Type {
	case QueryHandshake:
		return q, true
	case QueryStat:
		if len(data) < 11 {
			return QueryRequest{}, false
		}
		q.Challenge = int32(binary.BigEndian.Uint32(data[7:11]))
		q.Full = len(data) == 15
		return q, true
	default:
		return QueryRequest{}, false
	}
}

type QueryStatus struct {
	MOTD    string
	Map     string
	Online  int
	Max     int
	Port    int
	HostIP  string
	Players []string
}

func QueryHandshakeReply(session [4]byte, challenge int32) []byte {
	b := make([]byte, 0, 16)
	b = append(b, QueryHandshake)
	b = appendQuerySession(b, session)
	b = strconv.AppendInt(b, int64(challenge), 10)
	return append(b, 0)
}

func QueryBasicStatReply(session [4]byte, status QueryStatus) []byte {
	b := make([]byte, 0, 80)
	b = append(b, QueryStat)
	b = appendQuerySession(b, session)
	b = appendQueryText(b, status.MOTD)
	b = appendQueryText(b, "SMP")
	b = appendQueryText(b, status.Map)
	b = appendQueryNumber(b, status.Online)
	b = appendQueryNumber(b, status.Max)
	b = binary.LittleEndian.AppendUint16(b, uint16(status.Port))
	return appendQueryText(b, status.HostIP)
}

func QueryFullStatReply(session [4]byte, status QueryStatus) []byte {
	b := make([]byte, 0, 128)
	b = append(b, QueryStat)
	b = appendQuerySession(b, session)
	b = appendQueryText(b, "splitnum")
	b = append(b, 0x80, 0x00)
	for _, rule := range [][2]string{
		{"hostname", status.MOTD},
		{"gametype", "SMP"},
		{"game_id", "MINECRAFT"},
		{"version", GameVersion},
		{"plugins", ""},
		{"map", status.Map},
		{"numplayers", strconv.Itoa(status.Online)},
		{"maxplayers", strconv.Itoa(status.Max)},
		{"hostport", strconv.Itoa(status.Port)},
		{"hostip", status.HostIP},
	} {
		b = appendQueryText(b, rule[0])
		b = appendQueryText(b, rule[1])
	}
	b = append(b, 0)
	b = append(b, 0x01)
	b = appendQueryText(b, "player_")
	b = append(b, 0)
	for _, name := range status.Players {
		b = appendQueryText(b, name)
	}
	return append(b, 0)
}

func appendQuerySession(b []byte, session [4]byte) []byte {
	for _, r := range string(session[:]) {
		b = utf8.AppendRune(b, r)
	}
	return b
}

func appendQueryText(b []byte, text string) []byte {
	return append(append(b, text...), 0)
}

func appendQueryNumber(b []byte, n int) []byte {
	return appendQueryText(b, strconv.Itoa(n))
}

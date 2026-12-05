package management

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
)

type playerIn struct {
	ID   *uuid.UUID `json:"id,omitempty"`
	Name *string    `json:"name,omitempty"`
}

type playerOut struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type messageIn struct {
	Literal            *string  `json:"literal"`
	Translatable       *string  `json:"translatable"`
	TranslatableParams []string `json:"translatableParams"`
}

func (m messageIn) text() (protocol.Text, bool) {
	switch {
	case m.Translatable != nil:
		with := make([]protocol.Text, len(m.TranslatableParams))
		for i, p := range m.TranslatableParams {
			with[i] = protocol.Text{Text: p}
		}
		return protocol.Text{Translate: *m.Translatable, With: with}, true
	case m.Literal != nil:
		return protocol.Text{Text: *m.Literal}, true
	}
	return protocol.Text{}, false
}

type systemMessage struct {
	Message          messageIn
	Overlay          bool
	ReceivingPlayers []playerIn
	HasReceiving     bool
}

func decodeSystemMessage(p json.RawMessage) (systemMessage, error) {
	var m systemMessage
	obj, err := jsonObject(p)
	if err != nil {
		return m, err
	}
	var errs []string
	missing := func(k string) {
		errs = append(errs, fmt.Sprintf("No key %s in MapLike[%s]", k, compactJSON(p)))
	}
	if raw, ok := field(obj, "overlay"); !ok {
		missing("overlay")
	} else if err := json.Unmarshal(raw, &m.Overlay); err != nil {
		errs = append(errs, "Not a boolean: "+compactJSON(raw))
	}
	if raw, ok := field(obj, "message"); !ok {
		missing("message")
	} else if msg, err := decodeMessage(raw); err != nil {
		errs = append(errs, err.Error())
	} else {
		m.Message = msg
	}
	if raw, ok := field(obj, "receivingPlayers"); ok {
		if list, err := decodeList(raw, decodePlayer); err == nil {
			m.ReceivingPlayers, m.HasReceiving = list, true
		}
	}
	if len(errs) > 0 {
		return m, errors.New(strings.Join(errs, "; "))
	}
	return m, nil
}

func decodeMessage(raw json.RawMessage) (messageIn, error) {
	var m messageIn
	obj, err := jsonObject(raw)
	if err != nil {
		return m, err
	}
	var errs []string
	optString := func(k string) *string {
		v, ok := field(obj, k)
		if !ok {
			return nil
		}
		var str string
		if json.Unmarshal(v, &str) != nil {
			errs = append(errs, "Not a string: "+compactJSON(v))
			return nil
		}
		return &str
	}
	m.Translatable = optString("translatable")
	m.Literal = optString("literal")
	if v, ok := field(obj, "translatableParams"); ok {
		if params, err := decodeList(v, decodeString); err == nil {
			m.TranslatableParams = params
		}
	}
	if len(errs) > 0 {
		return m, codecError(strings.Join(errs, "; "))
	}
	return m, nil
}

func decodeString(raw json.RawMessage) (string, error) {
	var str string
	if string(raw) == "null" || json.Unmarshal(raw, &str) != nil {
		return "", codecError("Not a string: " + compactJSON(raw))
	}
	return str, nil
}

func jsonObject(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, codecError("Not a JSON object: " + compactJSON(raw))
	}
	return obj, nil
}

func field(obj map[string]json.RawMessage, k string) (json.RawMessage, bool) {
	v, ok := obj[k]
	if !ok || string(v) == "null" {
		return nil, false
	}
	return v, true
}

type codecError string

func (e codecError) Error() string { return string(e) }

func compactJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(raw)
	}
	return b.String()
}

type versionOut struct {
	Name     string `json:"name"`
	Protocol int    `json:"protocol"`
}

type serverState struct {
	Started bool        `json:"started"`
	Players []playerOut `json:"players,omitempty"`
	Version versionOut  `json:"version"`
}

func (s *Server) state() serverState {
	return serverState{Started: true, Players: s.players(),
		Version: versionOut{protocol.GameVersion, protocol.Version}}
}

func (s *Server) players() []playerOut {
	online := s.host.OnlinePlayers()
	out := make([]playerOut, len(online))
	for i, p := range online {
		out[i] = playerOut{p.Profile.UUID, p.Profile.Name}
	}
	return out
}

func (s *Server) find(p playerIn) (OnlinePlayer, bool) {
	for _, o := range s.host.OnlinePlayers() {
		switch {
		case p.ID != nil:
			if o.Profile.UUID == *p.ID {
				return o, true
			}
		case p.Name != nil:
			if strings.EqualFold(o.Profile.Name, *p.Name) {
				return o, true
			}
		}
	}
	return OnlinePlayer{}, false
}

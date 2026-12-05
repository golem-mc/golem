package management

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/server/player"
)

func decodeList[T any](raw json.RawMessage, one func(json.RawMessage) (T, error)) ([]T, error) {
	var elems []json.RawMessage
	if json.Unmarshal(raw, &elems) != nil || elems == nil {
		return nil, codecError("Not a json array: " + compactJSON(raw))
	}
	out := make([]T, 0, len(elems))
	for _, e := range elems {
		v, err := one(e)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func decodePlayer(raw json.RawMessage) (playerIn, error) {
	var p playerIn
	obj, err := jsonObject(raw)
	if err != nil {
		return p, err
	}
	if v, ok := field(obj, "name"); ok {
		var name string
		if json.Unmarshal(v, &name) != nil {
			return p, codecError("Not a string: " + compactJSON(v))
		}
		p.Name = &name
	}
	if v, ok := field(obj, "id"); ok {
		var str string
		if json.Unmarshal(v, &str) != nil {
			return p, codecError("Not a string: " + compactJSON(v))
		}
		id, err := uuid.Parse(str)
		if err != nil {
			return p, codecError(fmt.Sprintf("Invalid UUID %s: %v", str, err))
		}
		p.ID = &id
	}
	return p, nil
}

func (s *Server) lookup(p playerIn) (player.Profile, bool) {
	name := ""
	if p.Name != nil {
		name = *p.Name
	}
	if p.ID == nil && p.Name == nil {
		return player.Profile{}, false
	}
	return s.host.LookupProfile(p.ID, name)
}

func resolveList[In, T any](raw json.RawMessage, decode func(json.RawMessage) (In, error), resolve func(In) (T, bool)) ([]T, error) {
	in, err := decodeList(raw, decode)
	if err != nil {
		return nil, errInvalidParams(err.Error())
	}
	out := make([]T, 0, len(in))
	for _, x := range in {
		if t, ok := resolve(x); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *Server) resolvePlayers(raw json.RawMessage) ([]player.Profile, error) {
	return resolveList(raw, decodePlayer, s.lookup)
}

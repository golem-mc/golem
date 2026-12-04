package protocol

import (
	"encoding/json"
	"fmt"
)

type StatusResponse struct {
	Version             StatusVersion     `json:"version"`
	Players             StatusPlayers     `json:"players"`
	Description         StatusDescription `json:"description"`
	Favicon             string            `json:"favicon,omitempty"`
	EnforcesSecureChat  bool              `json:"enforcesSecureChat"`
	PreventsChatReports bool              `json:"preventsChatReports,omitempty"`
}

type StatusVersion struct {
	Name     string `json:"name"`
	Protocol int    `json:"protocol"`
}

type StatusPlayers struct {
	Max    int            `json:"max"`
	Online int            `json:"online"`
	Sample []StatusPlayer `json:"sample,omitempty"`
}

type StatusPlayer struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type StatusDescription struct {
	Text      string          `json:"text"`
	Component json.RawMessage `json:"-"`
}

func (s StatusDescription) MarshalJSON() ([]byte, error) {
	if s.Component != nil {
		return s.Component, nil
	}
	return json.Marshal(struct {
		Text string `json:"text"`
	}{s.Text})
}

func (s StatusResponse) Encode() ([]byte, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("marshal status response: %w", err)
	}
	var b Buffer
	b.PutString(string(data))
	return b.Bytes(), nil
}

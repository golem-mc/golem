package chatsecurity

import "time"

const InvalidCommandSignature Failure = "chat.disabled.invalid_command_signature"

type Argument struct {
	Name, Value string
}

type ArgumentSignature struct {
	Name      string
	Signature Signature
}

type Arguments struct {
	messages map[string]Message
}

func (a Arguments) Message(name string) (Message, bool) {
	message, ok := a.messages[name]
	return message, ok
}

func (d *Decoder) CollectArguments(parsed []Argument, entries []ArgumentSignature, timestamp, salt int64, lastSeen []Signature, now time.Time) (Arguments, error) {
	messages := make(map[string]Message, len(parsed))
	if len(entries) == 0 {
		for _, argument := range parsed {
			message, err := d.Decode(nil, NewBody(argument.Value, now.UnixMilli(), 0, nil), now)
			if err != nil {
				return Arguments{}, err
			}
			messages[argument.Name] = message
		}
		return Arguments{messages}, nil
	}
	for _, entry := range entries {
		var expected *Argument
		for i := range parsed {
			if parsed[i].Name == entry.Name {
				expected = &parsed[i]
				break
			}
		}
		if expected == nil {
			d.BreakChain()
			return Arguments{}, InvalidCommandSignature
		}
		message, err := d.Decode(&entry.Signature, NewBody(expected.Value, timestamp, salt, lastSeen), now)
		if err != nil {
			return Arguments{}, err
		}
		messages[expected.Name] = message
	}
	for _, argument := range parsed {
		if _, ok := messages[argument.Name]; !ok {
			return Arguments{}, InvalidCommandSignature
		}
	}
	return Arguments{messages}, nil
}

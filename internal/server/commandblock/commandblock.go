package commandblock

import (
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
)

type State struct {
	Command             string
	SuccessCount        int
	TrackOutput         bool
	LastOutput          *protocol.Text
	UpdateLastExecution bool
	LastExecution       int64
}

func New() State {
	return State{TrackOutput: true, UpdateLastExecution: true, LastExecution: -1}
}

func (s *State) SetCommand(line string) {
	s.Command = line
	s.SuccessCount = 0
}

func (s *State) Program(line string, trackOutput bool) {
	s.SetCommand(line)
	s.TrackOutput = trackOutput
	if !trackOutput {
		s.LastOutput = nil
	}
}

type Step int

const (
	Gated Step = iota
	Answered
	Idle
	Run
)

func (s *State) Begin(gameTime int64, commandsWork bool) Step {
	if s.UpdateLastExecution && s.LastExecution == gameTime {
		return Gated
	}
	if strings.EqualFold(s.Command, "Searge") {
		out := protocol.Text{Text: "#itzlipofutzli"}
		s.LastOutput = &out
		s.SuccessCount = 1
		return Answered
	}
	s.SuccessCount = 0
	if s.Command != "" && commandsWork {
		s.LastOutput = nil
		return Run
	}
	return Idle
}

func (s *State) End(gameTime int64, step Step, success int, output *protocol.Text) {
	if step == Run {
		s.SuccessCount = success
		s.LastOutput = output
	}
	if s.UpdateLastExecution {
		s.LastExecution = gameTime
	} else {
		s.LastExecution = -1
	}
}

func (s *State) Save(tag nbt.CompoundTag) {
	tag.Set("Command", nbt.String(s.Command))
	tag.Set("SuccessCount", nbt.Int(int32(s.SuccessCount)))
	tag.Set("TrackOutput", flag(s.TrackOutput))
	if s.TrackOutput && s.LastOutput != nil {
		tag.Set("LastOutput", protocol.TextTag(*s.LastOutput))
	}
	tag.Set("UpdateLastExecution", flag(s.UpdateLastExecution))
	if s.UpdateLastExecution && s.LastExecution != -1 {
		tag.Set("LastExecution", nbt.Long(s.LastExecution))
	}
}

func (s *State) Load(tag nbt.Compound) {
	s.Command = ""
	if v, ok := nbt.Get[nbt.String](tag, "Command"); ok {
		s.Command = string(v)
	}
	count, _ := nbt.IntField(tag, "SuccessCount")
	s.SuccessCount = int(count)
	s.TrackOutput = true
	if _, ok := tag["TrackOutput"]; ok {
		s.TrackOutput = nbt.BoolField(tag, "TrackOutput")
	}
	s.LastOutput = nil
	if text, ok := protocol.StyledTextOf(tag["LastOutput"]); ok && s.TrackOutput {
		s.LastOutput = &text
	}
	s.UpdateLastExecution = true
	if _, ok := tag["UpdateLastExecution"]; ok {
		s.UpdateLastExecution = nbt.BoolField(tag, "UpdateLastExecution")
	}
	s.LastExecution = -1
	if v, ok := nbt.LongValue(tag["LastExecution"]); ok && s.UpdateLastExecution {
		s.LastExecution = v
	}
}

func flag(v bool) nbt.Tag {
	if v {
		return nbt.Byte(1)
	}
	return nbt.Byte(0)
}

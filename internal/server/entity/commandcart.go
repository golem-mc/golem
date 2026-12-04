package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/commandblock"
)

const CommandCartDelay = 4

type CommandCart struct {
	commandblock.State
	Age, LastActivated int

	output   string
	outputOf *protocol.Text
	outputOK bool
}

func NewCommandCart() *CommandCart {
	return &CommandCart{State: commandblock.New()}
}

func (c *CommandCart) Output() string {
	if !c.outputOK || c.outputOf != c.LastOutput {
		var b protocol.Buffer
		if c.LastOutput == nil {
			b.PutText(protocol.Text{})
		} else {
			b.PutText(*c.LastOutput)
		}
		c.output, c.outputOf, c.outputOK = string(b.Bytes()), c.LastOutput, true
	}
	return c.output
}

func (c *CommandCart) Activate() bool {
	if c.Age-c.LastActivated < CommandCartDelay {
		return false
	}
	c.LastActivated = c.Age
	return true
}

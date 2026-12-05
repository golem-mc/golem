package command

import (
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var Swing = Command{
	Name:   "swing",
	Level:  PermLevelGamemasters,
	Build:  swingNode,
	Run:    discardResult(runSwing),
	Result: runSwing,
}

const swingFailedKey = "commands.swing.failed.notliving"

var swingAnimationTypes = []string{"none", "whack", "stab"}

func swingNode() *Node {
	hand := func(name string) *Node {
		duration := &Node{
			Type: NodeArgument, Name: "duration", Parser: ParserTime, Executable: true,
			Check:      checkTimeMin(1),
			Properties: func(b *protocol.Buffer) { b.PutI32(1) },
		}
		animation := &Node{
			Type: NodeArgument, Name: "animation", Parser: ParserSwingAnimation, Executable: true,
			Check: checkSwingAnimationArg, Children: []*Node{duration},
		}
		return &Node{Type: NodeLiteral, Name: name, Executable: true, Children: []*Node{animation}}
	}
	return &Node{
		Type:       NodeLiteral,
		Name:       "swing",
		Executable: true,
		Required:   PermLevelGamemasters,
		Children: []*Node{
			runnable(entityArg("targets", entityTargets(), []*Node{hand("mainhand"), hand("offhand")}...)),
		},
	}
}

func checkSwingAnimationArg(word string) *ParseError {
	if slices.Contains(swingAnimationTypes, word) {
		return nil
	}
	return &ParseError{Key: "argument.swing_animation.invalid", With: []string{word}, Cursor: len(word)}
}

func runSwing(src Source, input string, args []string) (int32, error) {
	word, rest := splitTargets(input, args)
	targets, err := resolveEntitiesOrSelf(src, word)
	if err != nil {
		return 0, err
	}
	offHand := len(rest) > 0 && rest[0] == "offhand"
	anim := registry.DefaultSwingAnimation
	if len(rest) > 1 {
		anim.Type = int32(slices.Index(swingAnimationTypes, rest[1]))
	}
	if len(rest) > 2 {
		ticks, _ := ParseTimeArg(rest[2])
		anim.Duration = int32(ticks)
	}

	var swung []Entity
	for _, target := range targets {
		if target.Swing(offHand, anim) {
			swung = append(swung, target)
		}
	}
	if len(swung) == 0 {
		return 0, refuse(src, swingFailedKey)
	}

	if !wantsFeedback(src) {
		return int32(len(swung)), nil
	}
	key := "commands.swing.success.single"
	with := []protocol.Text{formatDisplayNames(swung)}
	if len(swung) > 1 {
		key = "commands.swing.success.multiple"
		with = []protocol.Text{entityCount(len(swung))}
	}
	return resultOf(int32(len(swung)), feedbackToAdmins(src, key, with...))
}

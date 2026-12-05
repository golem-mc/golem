package command

import (
	"math"
)

var Rotate = Command{
	Name:  "rotate",
	Level: PermLevelGamemasters,
	Build: rotateNode,
	Run:   runRotate,
}

const rotateSuccessKey = "commands.rotate.success"

func rotateNode() *Node {
	facingEntityArg := runnable(entityArg("facingEntity", &EntityArg{Single: true}))
	facingAnchorArg := &Node{
		Type:       NodeArgument,
		Name:       "facingAnchor",
		Executable: true,
		Parser:     ParserEntityAnch,
	}
	facingEntityArg.Children = []*Node{facingAnchorArg}
	facingLocationArg := &Node{
		Type:       NodeArgument,
		Name:       "facingLocation",
		Executable: true,
		Parser:     ParserVec3,
	}
	facingNode := &Node{
		Type: NodeLiteral,
		Name: "facing",
		Children: []*Node{
			facingLocationArg,
			{Type: NodeLiteral, Name: "entity", Children: []*Node{facingEntityArg}},
		},
	}

	rotationArg := &Node{
		Type:       NodeArgument,
		Name:       "rotation",
		Executable: true,
		Parser:     ParserRotation,
	}

	targetsArg := entityArg("target", &EntityArg{Single: true}, []*Node{rotationArg, facingNode}...)

	return &Node{
		Type:     NodeLiteral,
		Name:     "rotate",
		Required: PermLevelGamemasters,
		Children: []*Node{
			targetsArg,
		},
	}
}

func runRotate(src Source, input string, words []string) error {
	if len(words) == 0 {
		src.Debug("incomplete rotate command")
		return nil
	}

	word, rest := splitTargets(input, words)
	targets, err := resolveEntities(src, word)
	if err != nil {
		return err
	}

	var facing bool
	var look LookAt
	var yaw, pitch float32
	if rest[0] == "facing" {
		facing = true
		var ok bool
		look, ok, err = parseFacingClause(src, input, rest[1:])
		if err != nil || !ok {
			return err
		}
	} else {
		ryaw, rpitch, ok := parseRotation(rest)
		if !ok {
			src.Debug("rotate rotation did not parse", "args", rest)
			return nil
		}
		at := src.Position()
		yaw = WrapDegrees(float32(ryaw.resolve(float64(at.Yaw))))
		pitch = float32(min(max(math.Mod(rpitch.resolve(float64(at.Pitch)), 360), -90), 90))
	}

	for _, target := range targets {
		if facing {
			from := target.Position()
			if look.FromEyes {
				from = target.EyePosition()
			}
			fy, fp := lookAnglesFrom(from, look.Pos)
			target.LookAt(fy, fp, look)
			continue
		}
		target.Rotate(yaw, pitch)
	}
	if !wantsFeedback(src) {
		return nil
	}
	return feedbackToAdmins(src, rotateSuccessKey, formatDisplayNames(targets))
}

package command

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

func runRotate(src Source, input string, words []string) (int32, error) {
	if len(words) == 0 {
		return 1, nil
	}

	word, rest := splitTargets(input, words)
	targets, err := resolveEntities(src, word)
	if err != nil {
		return 0, err
	}

	var facing bool
	var look LookAt
	var yaw, pitch float32
	var relYaw, relPitch bool
	if rest[0] == "facing" {
		facing = true
		var ok bool
		look, ok, err = parseFacingClause(src, input, rest[1:])
		if err != nil || !ok {
			return 0, err
		}
	} else {
		ryaw, rpitch, ok := parseRotation(rest)
		if !ok {
			return 1, nil
		}
		at := src.Position()
		yaw = float32(ryaw.resolve(float64(at.Yaw)))
		pitch = float32(rpitch.resolve(float64(at.Pitch)))
		relYaw = ryaw.relative
		relPitch = rpitch.relative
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
		ty, tp := yaw, pitch
		if relYaw || relPitch {
			cur := target.Position()
			if relYaw {
				ty -= cur.Yaw
			}
			if relPitch {
				tp -= cur.Pitch
			}
		}
		target.Rotate(ty, relYaw, tp, relPitch)
	}
	if !wantsFeedback(src) {
		return 1, nil
	}
	return resultOf(1, feedbackToAdmins(src, rotateSuccessKey, formatDisplayNames(targets)))
}

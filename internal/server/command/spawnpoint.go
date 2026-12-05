package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

var Spawnpoint = Command{
	Name:   "spawnpoint",
	Level:  PermLevelGamemasters,
	Build:  spawnpointNode,
	Run:    discardResult(runSpawnpoint),
	Result: runSpawnpoint,
}

func spawnpointNode() *Node {
	targetsArg := runnable(entityArg("targets", &EntityArg{PlayersOnly: true}))
	posArg := &Node{
		Type:       NodeArgument,
		Name:       "pos",
		Executable: true,
		Parser:     ParserBlockPos,
	}
	rotationArg := &Node{
		Type:       NodeArgument,
		Name:       "rotation",
		Executable: true,
		Parser:     ParserRotation,
	}
	posArg.Children = []*Node{rotationArg}
	targetsArg.Children = []*Node{posArg}
	return &Node{
		Type:       NodeLiteral,
		Name:       "spawnpoint",
		Executable: true,
		Required:   PermLevelGamemasters,
		Children:   []*Node{targetsArg},
	}
}

func runSpawnpoint(src Source, input string, args []string) (int32, error) {
	word, rest := "", args
	if len(args) > 0 && !isCoordish(args[0]) {
		word, rest = splitTargets(input, args)
	}
	targets, err := resolvePlayersOrSelf(src, word)
	if err != nil {
		return 0, err
	}

	pos := world.SpawnPos{
		X: rules.BlockOf(src.Position().X),
		Y: rules.BlockOf(src.Position().Y),
		Z: rules.BlockOf(src.Position().Z),
	}
	yaw, pitch := float32(0), float32(0)
	if len(rest) > 0 {
		x, y, z, ok := resolveBlockPos(src, rest)
		if !ok {
			src.Debug("spawnpoint position did not parse", "args", rest)
			return 0, nil
		}
		if !inSpawnableBounds(float64(x), float64(y), float64(z)) {
			src.Debug("spawnpoint position is out of bounds", "x", x, "y", y, "z", z)
			return 0, refuse(src, keyPosOutOfBounds)
		}
		at := src.Position()
		pos = world.SpawnPos{X: x, Y: y, Z: z}
		if r := rest[3:]; len(r) > 0 {
			ry, rp, ok := parseRotation(r)
			if !ok {
				src.Debug("spawnpoint rotation did not parse", "args", r)
				return 0, nil
			}
			yaw = WrapDegrees(float32(ry.resolve(float64(at.Yaw))))
			pitch = ClampPitch(float32(rp.resolve(float64(at.Pitch))))
		}
	}

	for _, target := range targets {
		target.SetSpawnPoint(pos, yaw, pitch, src.DimensionName())
	}

	key := "commands.spawnpoint.success.single"
	with := []protocol.Text{
		entityCount(int(pos.X)),
		entityCount(int(pos.Y)),
		entityCount(int(pos.Z)),
		entityFraction(yaw),
		entityFraction(pitch),
		{Text: src.DimensionName()},
		formatNames(targets),
	}
	if len(targets) > 1 {
		key = "commands.spawnpoint.success.multiple"
		with[len(with)-1] = protocol.Text{Text: formatInt(int64(len(targets)))}
	}
	return resultOf(int32(len(targets)), feedbackToAdmins(src, key, with...))
}

func WrapDegrees(v float32) float32 {
	return world.WrapDegrees(v)
}

func ClampPitch(v float32) float32 {
	return min(max(v, -90), 90)
}

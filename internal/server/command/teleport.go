package command

import (
	"math"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
)

var (
	Teleport = Command{
		Name:   "teleport",
		Level:  PermLevelGamemasters,
		Build:  teleportNode,
		Run:    discardResult(runTeleport),
		Result: runTeleport,
	}
	Tp = Command{
		Name:  "tp",
		Level: PermLevelGamemasters,
		Build: tpNode,
	}
)

func teleportNode() *Node {
	destinationArg := runnable(entityArg("destination", &EntityArg{Single: true}))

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

	ownLocationArg := &Node{
		Type:       NodeArgument,
		Name:       "location",
		Executable: true,
		Parser:     ParserVec3,
	}

	locationArg := &Node{
		Type:       NodeArgument,
		Name:       "location",
		Executable: true,
		Parser:     ParserVec3,
	}
	rotationArg := &Node{
		Type:       NodeArgument,
		Name:       "rotation",
		Executable: true,
		Parser:     ParserRotation,
	}
	locationArg.Children = []*Node{rotationArg, facingNode}

	targetsArg := entityArg("targets", entityTargets(), []*Node{locationArg, destinationArg}...)

	return &Node{
		Type:     NodeLiteral,
		Name:     "teleport",
		Required: PermLevelGamemasters,
		Children: []*Node{
			ownLocationArg,
			destinationArg,
			targetsArg,
		},
	}
}

func tpNode() *Node {
	return &Node{
		Type:         NodeLiteral,
		Name:         "tp",
		Required:     PermLevelGamemasters,
		RedirectName: "teleport",
	}
}

type shapeMemo struct {
	tree  *Node
	input string
	allow bool
	shape []string
}

var lastShape atomic.Pointer[shapeMemo]

func teleportShape(src Source, input string) []string {
	tree := src.CommandTree()
	allow := src.PermLevel() >= PermLevelGamemasters
	if m := lastShape.Load(); m != nil && m.tree == tree && m.allow == allow && m.input == input {
		return m.shape
	}
	path, _ := MatchPath(tree, input, Tokenize(input), allow)
	var shape []string
	for _, node := range path {
		if node.Type == NodeArgument {
			shape = append(shape, node.Name)
		} else if len(shape) > 0 {
			shape = append(shape, node.Name)
		}
	}
	lastShape.Store(&shapeMemo{tree: tree, input: input, allow: allow, shape: shape})
	return shape
}

func runTeleport(src Source, input string, words []string) (int32, error) {
	if len(words) == 0 {
		src.Debug("incomplete teleport command")
		return 0, nil
	}

	shape := teleportShape(src, input)
	if len(shape) == 0 {
		src.Debug("teleport command walked no arguments", "input", input)
		return 0, nil
	}

	word, rest := "", words
	if shape[0] == "targets" {
		word, rest = splitTargets(input, words)
		shape = shape[1:]
	}
	targets, err := resolveEntitiesOrSelf(src, word)
	if err != nil {
		return 0, err
	}

	if shape[0] == "destination" {
		destWord, _ := splitTargets(input, rest)
		destination, err := resolveEntities(src, destWord)
		if err != nil {
			return 0, err
		}
		move := Move{Pos: destination[0].Position()}
		for _, target := range targets {
			target.Teleport(commandMove(resolvedMove(move, target)), destination[0].DimensionName(), src.Name())
		}
		return resultOf(int32(len(targets)), teleportFeedback(src, targets, player.Position{}, destination[0]))
	}

	p, ok := parseVec3(rest)
	if !ok {
		src.Debug("teleport position did not parse", "args", rest)
		return 0, nil
	}
	x, y, z := p.at(src)
	if len(targets) > 0 && !inSpawnableBounds(x, y, z) {
		return 0, refuse(src, "commands.teleport.invalidPosition")
	}
	at := src.Position()
	to := player.Position{X: x, Y: y, Z: z}
	yaw, pitch := at.Yaw, at.Pitch
	relYaw, relPitch := false, false
	keepRotation := false
	var lookAt *LookAt

	remaining := rest[3:]
	switch {
	case len(remaining) > 0 && shape[1] == "facing":
		look, ok, err := parseFacingClause(src, input, remaining[1:])
		if err != nil || !ok {
			return 0, err
		}
		relYaw, relPitch = true, true
		lookAt = &look
	case len(remaining) > 0:
		ryaw, rpitch, ok := parseRotation(remaining)
		if !ok {
			src.Debug("teleport rotation did not parse", "args", remaining)
			return 0, nil
		}
		relYaw, relPitch = ryaw.relative, rpitch.relative
		yaw, pitch = float32(ryaw.resolve(float64(at.Yaw))), float32(rpitch.resolve(float64(at.Pitch)))
		if !relYaw {
			yaw = WrapDegrees(yaw)
		}
		if !relPitch {
			pitch = WrapDegrees(pitch)
		}
	default:
		keepRotation = true
		relYaw, relPitch = true, true
	}
	to.Yaw, to.Pitch = yaw, pitch
	move := Move{Pos: to, LookAt: lookAt}
	if p.local {
		move.RelX, move.RelY, move.RelZ = true, true, true
		move.DeltaX, move.DeltaY, move.DeltaZ = true, true, true
	} else {
		move.RelX, move.RelY, move.RelZ = p.x.relative, p.y.relative, p.z.relative
		move.DeltaX, move.DeltaY, move.DeltaZ = p.x.relative, p.y.relative, p.z.relative
	}
	move.RelYaw, move.RelPitch = relYaw, relPitch
	move.KeepRotation = keepRotation
	for _, target := range targets {
		target.Teleport(commandMove(resolvedMove(move, target)), src.DimensionName(), src.Name())
	}
	return resultOf(int32(len(targets)), teleportFeedback(src, targets, to, nil))
}

func resolvedMove(move Move, target Entity) Move {
	cur := target.Position()
	if move.LookAt == nil && move.KeepRotation {
		move.Pos.Yaw, move.Pos.Pitch = cur.Yaw, cur.Pitch
	}
	move.Want = move.Pos
	if move.LookAt != nil {
		from := move.Pos
		if move.LookAt.FromEyes {
			from.Y += target.EyePosition().Y - target.Position().Y
		}
		move.Pos.Yaw, move.Pos.Pitch = lookAnglesFrom(from, move.LookAt.Pos)
	}
	move.Offset = player.Position{
		X:     move.Pos.X - cur.X,
		Y:     move.Pos.Y - cur.Y,
		Z:     move.Pos.Z - cur.Z,
		Yaw:   move.Pos.Yaw - cur.Yaw,
		Pitch: move.Pos.Pitch - cur.Pitch,
	}
	if move.LookAt != nil {
		move.Offset.Yaw, move.Offset.Pitch = 0, 0
		return move
	}
	return move.AgainstAngles(cur.Yaw, cur.Pitch)
}

func (m Move) AgainstAngles(yaw, pitch float32) Move {
	if m.RelYaw {
		m.Offset.Yaw = WrapDegrees(m.Want.Yaw - yaw)
		m.Pos.Yaw = yaw + m.Offset.Yaw
	}
	if m.RelPitch {
		m.Offset.Pitch = WrapDegrees(m.Want.Pitch - pitch)
		m.Pos.Pitch = ClampPitch(pitch + m.Offset.Pitch)
	}
	return m
}

func lookAnglesFrom(from, to player.Position) (float32, float32) {
	dx := to.X - from.X
	dy := to.Y - from.Y
	dz := to.Z - from.Z
	yaw := WrapDegrees(float32(world.MthAtan2(dz, dx)*world.MthRadToDeg) - 90)
	horizontal := math.Sqrt(dx*dx + dz*dz)
	pitch := WrapDegrees(float32(-(world.MthAtan2(dy, horizontal) * world.MthRadToDeg)))
	return yaw, pitch
}

func parseFacingClause(src Source, input string, words []string) (LookAt, bool, error) {
	if len(words) == 0 {
		src.Debug("incomplete facing clause")
		return LookAt{}, false, nil
	}
	if words[0] == "entity" {
		if len(words) < 2 {
			src.Debug("incomplete facing entity")
			return LookAt{}, false, nil
		}
		targetWord, after := splitTargets(input, words[1:])
		lookAt, err := resolveEntities(src, targetWord)
		if err != nil {
			return LookAt{}, false, err
		}
		p := lookAt[0].Position()
		eyes := len(after) > 0 && after[0] == "eyes"
		if eyes {
			p = lookAt[0].EyePosition()
		}
		return LookAt{Pos: p, FromEyes: src.AnchorEyes(), Entity: lookAt[0].EntityID(), ToEyes: eyes}, true, nil
	}
	x, y, z, ok := resolveVec3(src, words)
	if !ok {
		src.Debug("facing position did not parse", "args", words)
		return LookAt{}, false, nil
	}
	return LookAt{Pos: player.Position{X: x, Y: y, Z: z}, FromEyes: src.AnchorEyes()}, true, nil
}

func teleportFeedback(src Source, targets []Entity, to player.Position, dest Entity) error {
	if !wantsFeedback(src) {
		return nil
	}
	key := "commands.teleport.success.location.single"
	with := []protocol.Text{formatDisplayNames(targets),
		{Text: formatCoord(to.X)},
		{Text: formatCoord(to.Y)},
		{Text: formatCoord(to.Z)},
	}
	var destName protocol.Text
	if dest != nil {
		destName = dest.DisplayName()
		key = "commands.teleport.success.entity.single"
		with = []protocol.Text{formatDisplayNames(targets), destName}
	}
	if len(targets) > 1 {
		count := entityCount(len(targets))
		if dest != nil {
			key = "commands.teleport.success.entity.multiple"
			with = []protocol.Text{count, destName}
		} else {
			key = "commands.teleport.success.location.multiple"
			with = []protocol.Text{count,
				{Text: formatCoord(to.X)},
				{Text: formatCoord(to.Y)},
				{Text: formatCoord(to.Z)},
			}
		}
	}
	return feedbackToAdmins(src, key, with...)
}

func commandMove(move Move) Move {
	move.Command = true
	return move
}

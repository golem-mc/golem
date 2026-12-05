package command

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

var Damage = Command{
	Name:  "damage",
	Level: PermLevelGamemasters,
	Build: damageNode,
	Run:   runDamage,
}

type DamageTarget interface {
	Damage(amount float32, damageType registry.DamageType, origin DamageOrigin) bool
}

type DamageOrigin struct {
	At     *player.Position
	Direct Entity
	Cause  Entity
}

const damageTypeRegistry = "minecraft:damage_type"

func damageNode() *Node {
	entityNode := func(name string) *Node {
		return runnable(entityArg(name, &EntityArg{Single: true}))
	}
	cause := entityNode("cause")
	by := entityNode("entity")
	by.Children = []*Node{{Type: NodeLiteral, Name: "from", Children: []*Node{cause}}}
	damageType := &Node{
		Type:       NodeArgument,
		Name:       "damageType",
		Executable: true,
		Parser:     ParserResource,
		Resource:   &ResourceArg{Registry: damageTypeRegistry},
		Suggests:   AskServerSuggestion,
		Completions: func(_ any, partial string) (int, []string) {
			reg, _ := registry.Get(damageTypeRegistry)
			return 0, ResourceSuggestions(partial, reg.Entries...)
		},
		Children: []*Node{
			{Type: NodeLiteral, Name: "at", Children: []*Node{
				{Type: NodeArgument, Name: "location", Executable: true, Parser: ParserVec3},
			}},
			{Type: NodeLiteral, Name: "by", Children: []*Node{by}},
		},
	}
	amount := &Node{
		Type:       NodeArgument,
		Name:       "amount",
		Executable: true,
		Parser:     ParserFloat,
		Float:      &FloatArg{Min: 0, HasMin: true},
		Children:   []*Node{damageType},
	}
	target := entityArg("target", &EntityArg{Single: true}, []*Node{amount}...)
	return &Node{Type: NodeLiteral, Name: "damage", Required: PermLevelGamemasters, Children: []*Node{target}}
}

func runDamage(src Source, input string, args []string) (int32, error) {
	word, rest := splitTargets(input, args)
	if word == "" || len(rest) < 1 {
		return 1, nil
	}
	found, err := resolveEntities(src, word)
	if err != nil {
		return 0, err
	}
	amount, perr := readDoubleWord(rest[0])
	if perr != nil {
		return 1, nil
	}
	damageType := registry.DamageTypeGeneric
	if len(rest) > 1 {
		name, ok := parseResourceLocation(rest[1])
		if !ok {
			return 1, nil
		}
		damageType, _ = registry.DamageTypeByName(name)
	}
	var origin DamageOrigin
	if len(rest) > 2 {
		var ok bool
		var err error
		if origin, ok, err = damageOrigin(src, input, rest[2:]); err != nil || !ok {
			return 0, err
		}
	}
	target := found[0]
	if t, ok := target.(DamageTarget); !ok || !t.Damage(float32(amount), damageType, origin) {
		return 0, refuse(src, "commands.damage.invulnerable")
	}
	if !wantsFeedback(src) {
		return 1, nil
	}
	return resultOf(1, feedbackToAdmins(src, "commands.damage.success",
		protocol.Text{Text: formatJavaFloat(float32(amount))}, target.DisplayName()))
}

func damageOrigin(src Source, input string, words []string) (origin DamageOrigin, ok bool, err error) {
	switch words[0] {
	case "at":
		if len(words) != 4 {
			return origin, false, nil
		}
		x, y, z, valid := resolveVec3(src, words[1:])
		if !valid {
			return origin, false, nil
		}
		origin.At = &player.Position{X: x, Y: y, Z: z}
	case "by":
		word, rest := splitTargets(input, words[1:])
		if word == "" {
			return origin, false, nil
		}
		by, err := resolveEntities(src, word)
		if err != nil {
			return origin, false, err
		}
		origin.Direct = by[0]
		if len(rest) == 0 {
			return origin, true, nil
		}
		if rest[0] != "from" {
			return origin, false, nil
		}
		word, _ = splitTargets(input, rest[1:])
		if word == "" {
			return origin, false, nil
		}
		cause, err := resolveEntities(src, word)
		if err != nil {
			return origin, false, err
		}
		origin.Cause = cause[0]
	default:
		return origin, false, nil
	}
	return origin, true, nil
}

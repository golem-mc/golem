package command

import (
	"errors"
	"strconv"
	"strings"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

var Summon = Command{
	Name:  "summon",
	Level: PermLevelGamemasters,
	Build: summonNode,
	Run:   runSummon,
}

const (
	summonSuccessKey       = "commands.summon.success"
	summonFailedKey        = "commands.summon.failed"
	summonFailedUUIDKey    = "commands.summon.failed.uuid"
	summonPeacefulKey      = "commands.summon.failed.peaceful"
	summonInvalidIDKey     = "argument.id.invalid"
	summonNotSummonableKey = "entity.not_summonable"
	summonBadNBTKey        = "argument.nbt.expected.compound"
	summonTrailingNBTKey   = "argument.nbt.trailing"
	summonInvalidPosKey    = "commands.summon.invalidPosition"
)

var ErrDuplicateUUID = errors.New("duplicate uuid")

const entityTypeRegistry = "minecraft:entity_type"

const summonSuggestionType = "minecraft:summonable_entities"

func summonNode() *Node {
	entityArg := &Node{
		Type:       NodeArgument,
		Name:       "entity",
		Executable: true,
		Parser:     ParserResource,
		Resource:   &ResourceArg{Registry: entityTypeRegistry},
		Suggests:   summonSuggestionType,
	}
	posArg := &Node{
		Type:       NodeArgument,
		Name:       "pos",
		Executable: true,
		Parser:     ParserVec3,
	}
	nbtArg := &Node{
		Type:       NodeArgument,
		Name:       "nbt",
		Executable: true,
		Parser:     ParserNbtCompound,
		Nbt:        true,
	}
	posArg.Children = []*Node{nbtArg}
	entityArg.Children = []*Node{posArg}
	return &Node{
		Type:     NodeLiteral,
		Name:     "summon",
		Required: PermLevelGamemasters,
		Children: []*Node{entityArg},
	}
}

func runSummon(src Source, input string, args []string) (int32, error) {
	name, ok := parseResourceLocation(args[0])
	if !ok {
		return 0, refuse(src, summonInvalidIDKey)
	}
	if !entityTypeSummonable(name) {
		return 0, refuse(src, summonNotSummonableKey, protocol.Text{Text: name})
	}
	kind := SummonKindOf(name)
	if kind == SummonNone {
		return 0, refuse(src, summonFailedKey)
	}

	at := src.Position()
	x, y, z := at.X, at.Y, at.Z
	rest := args[1:]
	if len(rest) >= 3 {
		var ok bool
		if x, y, z, ok = resolveVec3(src, rest[:3]); !ok {
			return 1, nil
		}
		rest = rest[3:]
	}

	scalars := map[string]string{}
	values := map[string]string{}
	var compound nbt.Compound
	tagged := len(rest) > 0
	if len(rest) > 0 {
		verdict, entries, spans, tag := readSummonTag(wordsIn(input, rest, 0, len(rest)))
		switch verdict {
		case nbtNotCompound:
			return 0, refuse(src, summonBadNBTKey)
		case nbtTrailing:
			return 0, refuse(src, summonTrailingNBTKey)
		case nbtMalformed:
			return 0, refuse(src, summonFailedKey)
		}
		scalars, values, compound = entries, spans, tag
		dropInvalidBlockStates(compound, entity.BlockStateNBTKeys, true)
	}

	if !inSpawnableBounds(x, y, z) {
		return 0, refuse(src, summonInvalidPosKey)
	}
	if src.Difficulty() == 0 && entity.GoneInPeaceful(entity.MobTypeOf(name)) {
		return 0, refuse(src, summonPeacefulKey)
	}

	identity, baseName, ok, err := summonBody(src, name, kind, x, y, z, compound, scalars, values, tagged)
	if refused := summonErr(src, err, name); refused != nil {
		return resultOf(1, refused)
	}
	if !ok {
		return 0, refuse(src, summonFailedKey)
	}
	if team, joined := JoinTagTeam(src.Scoreboard(), identity, compound); team != "" && !joined {
		src.Info("unable to add entity to team (that team probably doesn't exist)", "team", team)
	}
	display := protocol.Text{Translate: "entity.minecraft." + strings.TrimPrefix(name, "minecraft:")}
	if baseName != nil {
		display = *baseName
	}
	if custom := summonDisplayName(compound); custom != nil {
		display = *custom
	}
	display = src.EntityDisplayName(name, identity, display)
	return resultOf(1, feedbackToAdmins(src, summonSuccessKey, display))
}

func summonBody(src Source, name string, kind SummonKind, x, y, z float64, compound nbt.Compound, scalars, values map[string]string, tagged bool) (identity uuid.UUID, display *protocol.Text, ok bool, err error) {
	switch kind {
	case SummonItem:
		stack, pickupDelay, stackOK := summonItemStack(values, scalars)
		if !stackOK {
			return uuid.New(), &protocol.Text{Translate: "block.minecraft.air"}, true, nil
		}
		itemTag, _ := nbt.Get[nbt.Compound](compound, "Item")
		if full, whole := registry.StoredStack(itemTag); whole && !full.Empty() {
			stack = full
		} else {
			compound["Item"] = registry.StackTag(stack)
		}
		itemName := rules.ItemTypeName(stack)
		display = &itemName
		compound["PickupDelay"] = nbt.Long(pickupDelay)
	case SummonFallingBlock:
		display = &protocol.Text{
			Translate: "entity.minecraft.falling_block_type",
			With:      []protocol.Text{{Translate: summonBlockKey(compound[entity.BlockStateKeyFalling])}},
		}
	case SummonMob:
		if !tagged {
			_, identity, ok = src.SummonMob(name, x, y, z)
			return identity, nil, ok, nil
		}
	}
	_, identity, err = src.Summon(name, x, y, z, compound)
	return identity, display, err == nil, err
}

func summonErr(src Source, err error, name string) error {
	if errors.Is(err, ErrDuplicateUUID) {
		return refuse(src, summonFailedUUIDKey)
	}
	return nil
}

func dropInvalidBlockStates(tag nbt.CompoundTag, keys []string, passengers bool) {
	if tag == nil {
		return
	}
	entries := tag.Entries()
	if entries == nil {
		return
	}
	for _, key := range keys {
		if val, ok := entries[key]; ok {
			if _, _, valid := registry.BlockStateOfCodec(val); !valid {
				tag.Delete(key)
			}
		}
	}
	if !passengers {
		return
	}
	if list, ok := nbt.Get[nbt.List](entries, "Passengers"); ok {
		for _, item := range list.Items {
			if rider, ok := item.(nbt.CompoundTag); ok {
				dropInvalidBlockStates(rider, keys, true)
			}
		}
	}
}

func summonBlockKey(tag nbt.Tag) string {
	state := registry.BlockSand.DefaultState()
	if name, props, ok := registry.BlockStateOfCodec(tag); ok {
		if resolved, found := registry.FindState(registry.Qualify(name), props); found {
			state = resolved
		}
	}
	namespace, path, _ := strings.Cut(registry.BlockOf(state).Name(), ":")
	return "block." + namespace + "." + path
}

func summonDisplayName(compound nbt.Compound) *protocol.Text {
	tag, ok := compound["CustomName"]
	if !ok {
		return nil
	}
	text, ok := protocol.StyledTextOf(tag)
	if !ok {
		return nil
	}
	text = text.WithoutClick()
	return &text
}

func inSpawnableBounds(x, y, z float64) bool {
	bx, by, bz := rules.BlockOf(x), rules.BlockOf(y), rules.BlockOf(z)
	return by >= -20000000 && by < 20000000 && rules.InWorldBoundsHorizontal(bx, bz)
}

func parseResourceLocation(word string) (string, bool) {
	name, _, ok := readIdentifier(word)
	return name, ok
}

func entityTypeExists(name string) bool {
	return resourceExists(entityTypeRegistry, name)
}

var noSummonEntityTypes = map[string]bool{
	"minecraft:player":         true,
	"minecraft:fishing_bobber": true,
}

func entityTypeSummonable(name string) bool {
	return !noSummonEntityTypes[name]
}

type SummonKind uint8

const (
	SummonNone SummonKind = iota
	SummonOrb
	SummonItem
	SummonTNT
	SummonArmorStand
	SummonFallingBlock
	SummonArrow
	SummonThrown
	SummonSaved
	SummonPainting
	SummonFrame
	SummonFixture
	SummonMinecart
	SummonBoat
	SummonMob
)

func SummonKindOf(name string) SummonKind {
	switch name {
	case "minecraft:experience_orb":
		return SummonOrb
	case "minecraft:item":
		return SummonItem
	case "minecraft:tnt":
		return SummonTNT
	case "minecraft:armor_stand":
		return SummonArmorStand
	case "minecraft:falling_block":
		return SummonFallingBlock
	case "minecraft:arrow", "minecraft:spectral_arrow", "minecraft:trident":
		return SummonArrow
	case "minecraft:snowball", "minecraft:egg", "minecraft:ender_pearl",
		"minecraft:splash_potion", "minecraft:lingering_potion", "minecraft:experience_bottle",
		"minecraft:small_fireball", "minecraft:fireball", "minecraft:dragon_fireball", "minecraft:wither_skull",
		"minecraft:wind_charge", "minecraft:breeze_wind_charge", "minecraft:shulker_bullet", "minecraft:llama_spit":
		return SummonThrown
	case "minecraft:lightning_bolt", "minecraft:end_crystal", "minecraft:area_effect_cloud", "minecraft:evoker_fangs",
		"minecraft:firework_rocket", "minecraft:eye_of_ender", "minecraft:leash_knot", "minecraft:mannequin":
		return SummonSaved
	case "minecraft:painting":
		return SummonPainting
	case "minecraft:item_frame", "minecraft:glow_item_frame":
		return SummonFrame
	}
	switch {
	case entity.FixtureKind(name):
		return SummonFixture
	case entity.BoatKind(name) != "":
		return SummonBoat
	case entity.SpawnableKind(entity.MobTypeOf(name)):
		return SummonMob
	}
	if _, cart := entity.MinecartKindOf(name); cart {
		return SummonMinecart
	}
	return SummonNone
}

func summonItemStack(values, scalars map[string]string) (protocol.ItemStack, int, bool) {
	verdict, inner, _ := readSummonNBT(values["Item"])
	if verdict != nbtIsCompound {
		return protocol.ItemStack{}, 0, false
	}
	id, ok := registry.ItemID(registry.Qualify(unquoted(inner["id"])))
	if !ok {
		return protocol.ItemStack{}, 0, false
	}
	count := summonInt(inner["count"])
	if count <= 0 {
		count = 1
	}
	return protocol.ItemStack{ItemID: id, Count: int32(count)}, summonInt(scalars["PickupDelay"]), true
}

func summonInt(text string) int {
	for len(text) > 0 {
		last := text[len(text)-1]
		if last >= '0' && last <= '9' {
			break
		}
		if last == '-' || last == '+' {
			return 0
		}
		text = text[:len(text)-1]
	}
	v, err := strconv.ParseInt(text, 10, 32)
	if err != nil {
		return 0
	}
	return int(v)
}

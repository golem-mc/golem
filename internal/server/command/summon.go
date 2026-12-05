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

func runSummon(src Source, input string, args []string) error {
	name, ok := parseResourceLocation(args[0])
	if !ok {
		src.Debug("summon entity name is not a resource location", "name", args[0])
		return refuse(src, summonInvalidIDKey)
	}
	if !entityTypeSummonable(name) {
		return refuse(src, summonNotSummonableKey, protocol.Text{Text: name})
	}
	kind := summonKindOf(name)
	if kind == summonNone {
		src.Debug("summon names a type this server does not simulate", "name", name)
		return refuse(src, summonFailedKey)
	}

	at := src.Position()
	x, y, z := at.X, at.Y, at.Z
	rest := args[1:]
	if len(rest) >= 3 {
		var ok bool
		if x, y, z, ok = resolveVec3(src, rest[:3]); !ok {
			src.Debug("summon position did not parse", "args", rest[:3])
			return nil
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
			return refuse(src, summonBadNBTKey)
		case nbtTrailing:
			return refuse(src, summonTrailingNBTKey)
		case nbtMalformed:
			src.Debug("summon nbt did not parse", "nbt", wordsIn(input, rest, 0, len(rest)))
			return refuse(src, summonFailedKey)
		}
		scalars, values, compound = entries, spans, tag
		dropInvalidBlockStates(compound, entity.BlockStateNBTKeys, true)
	}

	if !inSpawnableBounds(x, y, z) {
		src.Debug("summon position is out of bounds", "x", x, "y", y, "z", z)
		return refuse(src, summonInvalidPosKey)
	}
	if src.Difficulty() == 0 && entity.GoneInPeaceful(entity.MobTypeOf(name)) {
		return refuse(src, summonPeacefulKey)
	}

	id, identity, baseName, ok, err := summonBody(src, name, kind, x, y, z, compound, scalars, values, tagged)
	if refused := summonErr(src, err, name); refused != nil {
		return refused
	}
	if !ok {
		src.Debug("summon came to nothing", "name", name)
		return refuse(src, summonFailedKey)
	}
	src.Debug("summoned entity", "name", name, "id", id, "by", src.Name())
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
	return feedbackToAdmins(src, summonSuccessKey, display)
}

func summonBody(src Source, name string, kind summonKind, x, y, z float64, compound nbt.Compound, scalars, values map[string]string, tagged bool) (id int32, identity uuid.UUID, display *protocol.Text, ok bool, err error) {
	switch kind {
	case summonOrb:
		value, _ := nbt.ShortField(compound, "Value")
		id, identity, err = src.SummonOrb(x, y, z, int(value), nbt.BoolField(compound, "NoGravity"), compound)
		ok = err == nil
	case summonItem:
		stack, pickupDelay, stackOK := summonItemStack(values, scalars)
		if !stackOK {
			display = &protocol.Text{Translate: "block.minecraft.air"}
			id, identity, ok = 0, uuid.New(), true
			break
		}
		itemTag, _ := nbt.Get[nbt.Compound](compound, "Item")
		if full, whole := registry.StoredStack(itemTag); whole && !full.Empty() {
			stack = full
		}
		itemName := rules.ItemTypeName(stack)
		display = &itemName
		id, identity, err = src.SummonItem(x, y, z, stack, pickupDelay, nbt.BoolField(compound, "NoGravity"), compound)
		ok = err == nil
	case summonLightning:
		id, identity, err = src.SummonSaved(name, x, y, z, compound)
		ok = err == nil
	case summonTNT:
		fuse := entity.TNTDefaultFuse
		if v, isNumber := nbt.ShortField(compound, "fuse"); isNumber {
			fuse = int(v)
		}
		id, identity, err = src.SummonTNT(x, y, z, fuse, nbt.BoolField(compound, "NoGravity"), compound)
		ok = err == nil
	case summonArmorStand:
		id, identity, err = src.SummonArmorStand(x, y, z, compound)
		ok = err == nil
	case summonFallingBlock:
		display = &protocol.Text{
			Translate: "entity.minecraft.falling_block_type",
			With:      []protocol.Text{{Translate: summonBlockKey(compound[entity.BlockStateKeyFalling])}},
		}
		id, identity, err = src.SummonFallingBlock(x, y, z, compound)
		ok = err == nil
	case summonArrow:
		id, identity, err = src.SummonArrow(name, x, y, z, compound)
		ok = err == nil
	case summonThrown:
		id, identity, err = src.SummonThrown(name, x, y, z, compound)
		ok = err == nil
	case summonSaved:
		id, identity, err = src.SummonSaved(name, x, y, z, compound)
		ok = err == nil
	case summonPainting:
		id, identity, err = src.SummonPainting(x, y, z, compound)
		ok = err == nil
	case summonFrame:
		id, identity, err = src.SummonFrame(name, x, y, z, compound)
		ok = err == nil
	case summonFixture:
		id, identity, err = src.SummonFixture(name, x, y, z, compound)
		ok = err == nil
	case summonMinecart:
		id, identity, err = src.SummonMinecart(name, x, y, z, compound)
		ok = err == nil
	case summonBoat:
		id, identity, err = src.SummonBoat(entity.BoatKind(name), x, y, z, compound)
		ok = err == nil
	case summonMob:
		if tagged {
			id, identity, err = src.SummonMobTagged(name, x, y, z, compound)
			ok = err == nil
		} else {
			id, identity, ok = src.SummonMob(name, x, y, z)
		}
	}
	return id, identity, display, ok, err
}

func summonErr(src Source, err error, name string) error {
	if errors.Is(err, ErrDuplicateUUID) {
		src.Debug("summon tag's UUID is already a live body's", "name", name)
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

type summonKind uint8

const (
	summonNone summonKind = iota
	summonOrb
	summonItem
	summonLightning
	summonTNT
	summonArmorStand
	summonFallingBlock
	summonArrow
	summonThrown
	summonSaved
	summonPainting
	summonFrame
	summonFixture
	summonMinecart
	summonBoat
	summonMob
)

func summonKindOf(name string) summonKind {
	switch name {
	case "minecraft:experience_orb":
		return summonOrb
	case "minecraft:item":
		return summonItem
	case "minecraft:lightning_bolt":
		return summonLightning
	case "minecraft:tnt":
		return summonTNT
	case "minecraft:armor_stand":
		return summonArmorStand
	case "minecraft:falling_block":
		return summonFallingBlock
	case "minecraft:arrow", "minecraft:spectral_arrow", "minecraft:trident":
		return summonArrow
	case "minecraft:snowball", "minecraft:egg", "minecraft:ender_pearl",
		"minecraft:splash_potion", "minecraft:lingering_potion", "minecraft:experience_bottle",
		"minecraft:small_fireball", "minecraft:fireball", "minecraft:dragon_fireball", "minecraft:wither_skull",
		"minecraft:wind_charge", "minecraft:breeze_wind_charge", "minecraft:shulker_bullet", "minecraft:llama_spit":
		return summonThrown
	case "minecraft:end_crystal", "minecraft:area_effect_cloud", "minecraft:evoker_fangs",
		"minecraft:firework_rocket", "minecraft:eye_of_ender", "minecraft:leash_knot", "minecraft:mannequin":
		return summonSaved
	case "minecraft:painting":
		return summonPainting
	case "minecraft:item_frame", "minecraft:glow_item_frame":
		return summonFrame
	}
	switch {
	case entity.FixtureKind(name):
		return summonFixture
	case entity.BoatKind(name) != "":
		return summonBoat
	case entity.SpawnableKind(entity.MobTypeOf(name)):
		return summonMob
	}
	if _, cart := entity.MinecartKindOf(name); cart {
		return summonMinecart
	}
	return summonNone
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

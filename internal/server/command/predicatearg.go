package command

import (
	"encoding/json"
	"errors"
	"math/rand"

	"github.com/golem-mc/golem/internal/commandsyntax"
	"github.com/golem-mc/golem/internal/server/datapack"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type lootWorld interface {
	BlockAt(x, y, z int32) uint16
	BiomeAt(x, y, z int32) string
	LocationReader() rules.LocationReader
	EnvironmentFloat(attribute string, x, y, z float64) float32
	EnvironmentColor(attribute string, x, y, z float64) registry.EnvColor
	IsRaining() bool
	IsThundering() bool
	ClockTime(clock string) (worldAge, total int64, ok bool)
	Scoreboard() Scoreboard
	ReadCommandStorage(id string, fn func(storage nbt.CompoundTag))
	LootRandom(id string) rules.LootRand
}

func fillLootWorld(ctx *rules.LootContext, w lootWorld, pos player.Position) {
	x, y, z := rules.BlockOf(pos.X), rules.BlockOf(pos.Y), rules.BlockOf(pos.Z)
	ctx.BlockAt = func(dx, dy, dz int32) uint16 { return w.BlockAt(x+dx, y+dy, z+dz) }
	var here string
	var hereKnown bool
	ctx.BiomeAt = func(dx, dy, dz int32) string {
		if dx|dy|dz != 0 {
			return w.BiomeAt(x+dx, y+dy, z+dz)
		}
		if !hereKnown {
			here, hereKnown = w.BiomeAt(x, y, z), true
		}
		return here
	}
	ctx.Origin, ctx.HasOrigin = [3]float64{pos.X, pos.Y, pos.Z}, true
	ctx.Level = lootLevel(w, pos)
	ctx.Dimension = w.LocationReader().DimensionName()
}

func lootLevel(w lootWorld, pos player.Position) rules.LootLevel {
	return rules.LevelAt(locatedWorld{w, w.LocationReader()}, lootReads{w}, pos.X, pos.Y, pos.Z)
}

type locatedWorld struct {
	lootWorld
	rules.LocationReader
}

type lootReads struct{ w lootWorld }

func (r lootReads) Score(holder, objective string) (int32, bool) {
	s, ok := r.w.Scoreboard().Score(holder, objective)
	return s.Value, ok
}

func (r lootReads) StorageNumber(storage, path string) (nbt.Tag, bool) {
	return StorageNumber(r.w.ReadCommandStorage, storage, path)
}

func (r lootReads) Storage(id string) nbt.Compound { return Storage(r.w.ReadCommandStorage, id) }

func (r lootReads) LootRandom(id string) rules.LootRand { return r.w.LootRandom(id) }

func Storage(read func(id string, fn func(nbt.CompoundTag)), id string) nbt.Compound {
	var out nbt.Compound
	read(id, func(storage nbt.CompoundTag) {
		out = nbt.Snapshot(storage).(nbt.CompoundTag).Entries()
	})
	return out
}

func StorageNumber(read func(id string, fn func(nbt.CompoundTag)), storage, path string) (nbt.Tag, bool) {
	p, perr := parseNBTPath(path)
	if perr != nil {
		return nil, false
	}
	var found nbt.Tag
	read(storage, func(root nbt.CompoundTag) {
		if tags, err := p.get(root); err == nil && len(tags) == 1 {
			if _, isNumber := nbt.NumberValue(tags[0]); isNumber {
				found = tags[0]
			}
		}
	})
	return found, found != nil
}

type lootPredicateWant commandsyntax.LootPredicateWant

func (w lootPredicateWant) filter(src Source) func(Entity) bool {
	return func(e Entity) bool {
		cond, ok := registry.FindPredicate(w.Name)
		if !ok {
			return false
		}
		ctx := rules.LootContext{This: lootEntityOf(e)}
		if view, ok := src.InContext(Context{Dim: e.DimensionName(), HasDim: true}); ok {
			fillLootWorld(&ctx, view, e.Position())
		}
		dice := selectorDice.Get().(*rand.Rand)
		defer selectorDice.Put(dice)
		return rules.TestLootCondition(cond, &ctx, dice) != w.Invert
	}
}

func parsePredicate(text string, layers *registry.PackLayers) (registry.LootCondition, *ParseError) {
	if name, n, ok := readIdentifier(text); ok && n == len(text) {
		if cond, found := layers.FindPredicate(registry.Qualify(name)); found {
			return cond, nil
		}
		return nil, &ParseError{
			Key:    predicateNotFoundKey,
			With:   []string{registry.Qualify(name), "minecraft:predicate"},
			Cursor: len(text),
		}
	}
	tag, n, pe := nbt.ParseValueTag(text)
	if pe != nil {
		span := joinSelector([]Token{{Text: text}})
		return nil, snbtRefusal(pe, span, pe.Offset)
	}
	if n != len(text) {
		return nil, &ParseError{Key: "command.unknown.argument", Cursor: n}
	}
	datapack.MarkTypedNBT(tag)
	data, err := json.Marshal(datapack.TagJSON(tag))
	if err == nil {
		var cond registry.LootCondition
		if cond, err = datapack.DecodePredicate(layers, data); err == nil {
			return cond, nil
		}
	}
	if errors.Is(err, datapack.ErrWeightOverflow) {
		return nil, weightOverflowError(err, len(text))
	}
	return nil, &ParseError{Key: modifierFailedParseKey, With: []string{err.Error()}, Cursor: len(text)}
}

func predicateArgumentCheck(layers *registry.PackLayers) func(string) *ParseError {
	return func(text string) *ParseError {
		_, err := parsePredicate(text, layers)
		return err
	}
}

func FillLootWorld(ctx *rules.LootContext, src Source, pos player.Position) {
	fillLootWorld(ctx, src, pos)
}

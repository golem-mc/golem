package world

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/golem-mc/golem/nbt"
)

func entitiesRegionFilePath(dir string, rx, rz int32) string {
	return filepath.Join(dir, "entities", fmt.Sprintf("r.%d.%d.mca", rx, rz))
}

func (w *World) LoadChunkEntities(pos ChunkPos) ([]nbt.Tag, bool, error) {
	if entities, ok := w.pendingChunkEntities(pos); ok {
		return entities, len(entities) > 0, nil
	}
	rx, rz := regionCoords(pos)
	path := entitiesRegionFilePath(w.storage, rx, rz)
	if _, err := os.Stat(path); err != nil {
		return nil, false, nil
	}
	rf, err := w.entityRegion(rx, rz)
	if err != nil {
		return nil, false, err
	}
	defer w.releaseEntityRegion(rf)
	index := regionIndex(pos.X, pos.Z)
	data, err := rf.readChunk(pos)
	if err != nil {
		return nil, false, err
	}
	if data == nil {
		return nil, false, nil
	}
	root, err := decodeRoot(data)
	if err != nil {
		rf.markUnreadable(index)
		return nil, false, fmt.Errorf("entities of chunk (%d,%d): %w", pos.X, pos.Z, err)
	}
	version, _ := nbt.Get[nbt.Int](root, "DataVersion")
	if version != 0 && version < entityDataVersionFloor {
		rf.markUnreadable(index)
		return nil, false, fmt.Errorf("entities of chunk (%d,%d): data version %d is below %d",
			pos.X, pos.Z, version, entityDataVersionFloor)
	}
	entities, ok := nbt.Get[nbt.List](root, "Entities")
	if !ok {
		return nil, true, nil
	}
	upgradeEntities(entities, int32(version))
	return entities.Items, true, nil
}

func upgradeEntities(entities nbt.List, version int32) {
	if version == 0 {
		return
	}
	for _, e := range entities.Items {
		c, ok := e.(nbt.CompoundTag)
		if !ok {
			continue
		}
		if version < attributeIdPrefixVersion {
			upgradeLegacyEntity(c, version)
		}
		if version < equipmentFormatVersion {
			upgradeEquipment(c, version)
		}
		if version < dataVersion {
			fixStoredComponents(c, version)
			fixEntityTexts(c, version)
		}
		if version < blockStateFieldsVersion {
			upgradeEntityShapes(c, version)
		}
	}
}

func upgradeEmbeddedEntity(tag nbt.Tag, itemID string, version int32) {
	c, ok := tag.(nbt.CompoundTag)
	if !ok || len(c.Entries()) == 0 {
		return
	}
	if _, has := c.Entries()["id"]; !has {
		if id := legacyItemEntities[itemID]; id != "" {
			c.Set("id", nbt.String(id))
		}
	}
	upgradeEntities(nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{c}}, version)
}

func UpgradePlayerData(root nbt.Compound) {
	version, _ := nbt.Get[nbt.Int](root, "DataVersion")
	if version == 0 || version >= dataVersion {
		return
	}
	if version < legacyDimensionIDVersion {
		fixLegacyDimensionID(root)
	}
	if version < attributeIdPrefixVersion {
		upgradeLegacyEntity(root, int32(version))
	}
	if vehicle, ok := nbt.CompoundView(root["RootVehicle"]); ok {
		upgradeEmbeddedEntity(vehicle["Entity"], "", int32(version))
	}
	upgradeEmbeddedEntity(root["ShoulderEntityLeft"], "", int32(version))
	upgradeEmbeddedEntity(root["ShoulderEntityRight"], "", int32(version))
	if pearls, ok := nbt.Get[nbt.List](root, "ender_pearls"); ok {
		upgradeEntities(pearls, int32(version))
	}
	fixStoredComponents(root, int32(version))
	fixEntityTexts(root, int32(version))
	root["DataVersion"] = nbt.Int(dataVersion)
}

const legacyDimensionIDVersion = 2537

func fixLegacyDimensionID(root nbt.Compound) {
	v, ok := nbt.NumberValue(root["Dimension"])
	if !ok {
		return
	}
	switch int32(int64(v)) {
	case -1:
		root["Dimension"] = nbt.String("minecraft:the_nether")
	case 1:
		root["Dimension"] = nbt.String("minecraft:the_end")
	default:
		root["Dimension"] = nbt.String("minecraft:overworld")
	}
}

func entityTextKeys(entries nbt.Compound) []string {
	id, _ := nbt.Get[nbt.String](entries, "id")
	switch id {
	case "minecraft:text_display":
		return []string{"CustomName", "text"}
	case "minecraft:command_block_minecart":
		return []string{"CustomName", "LastOutput"}
	}
	return []string{"CustomName"}
}

func fixTextField(entries nbt.Compound, key string, version int32) {
	if version < textComponentVersion {
		unflattenText(entries, key)
	}
	if v, ok := entries[key]; ok && version < clickEventVersion {
		entries[key] = fixTextEvents(v)
	}
}

func fixEntityTexts(e nbt.CompoundTag, version int32) {
	entries := e.Entries()
	if version < attributeIdPrefixVersion {
		attributes, _ := nbt.Get[nbt.List](entries, "attributes")
		for _, a := range attributes.Items {
			if m, ok := nbt.CompoundView(a); ok {
				if id, ok := m["id"].(nbt.String); ok {
					m["id"] = nbt.String(stripAttributePrefix(string(id)))
				}
			}
		}
	}
	for _, key := range entityTextKeys(entries) {
		fixTextField(entries, key, version)
	}
	if passengers, ok := nbt.Get[nbt.List](entries, "Passengers"); ok {
		for _, p := range passengers.Items {
			if c, ok := p.(nbt.CompoundTag); ok {
				fixEntityTexts(c, version)
			}
		}
	}
}

const (
	dropChancesFormatVersion  = 4293
	saddleEquipmentVersion    = 4300
	equipmentFormatVersion    = 4301
	defaultEquipmentDropOdds  = float32(0.085)
	saddleEquipmentDropChance = float32(2)
)

func upgradeEquipment(e nbt.CompoundTag, version int32) {
	if version < dropChancesFormatVersion {
		upgradeDropChances(e)
	}
	if version < saddleEquipmentVersion {
		upgradeSaddle(e)
	}
	moveEquipment(e)
	if passengers, ok := nbt.Get[nbt.List](e.Entries(), "Passengers"); ok {
		for _, p := range passengers.Items {
			if c, ok := p.(nbt.CompoundTag); ok {
				upgradeEquipment(c, version)
			}
		}
	}
}

func upgradeDropChances(e nbt.CompoundTag) {
	chances := nbt.NewOrderedCompound(8)
	for _, field := range equipmentLists {
		if list, ok := nbt.Get[nbt.List](e.Entries(), field.chances); ok {
			for i, slot := range field.slots {
				if i >= len(list.Items) {
					break
				}
				chance, ok := nbt.FloatField(nbt.Compound{"v": list.Items[i]}, "v")
				if !ok {
					chance = defaultEquipmentDropOdds
				}
				if chance != defaultEquipmentDropOdds {
					chances.Set(slot, nbt.Float(chance))
				}
			}
		}
	}
	if body, ok := nbt.FloatField(e.Entries(), "body_armor_drop_chance"); ok && body != defaultEquipmentDropOdds {
		chances.Set("body", nbt.Float(body))
	}
	for _, field := range equipmentLists {
		e.Delete(field.chances)
	}
	e.Delete("body_armor_drop_chance")
	if len(chances.Entries()) > 0 {
		e.Set("drop_chances", chances)
	}
}

func upgradeSaddle(e nbt.CompoundTag) {
	id, _ := nbt.Get[nbt.String](e.Entries(), "id")
	name := string(id)
	if !strings.Contains(name, ":") {
		name = "minecraft:" + name // vanilla: NamespacedSchema.ensureNamespaced
	}
	switch name {
	case "minecraft:horse", "minecraft:skeleton_horse", "minecraft:zombie_horse", "minecraft:donkey",
		"minecraft:mule", "minecraft:camel", "minecraft:llama", "minecraft:trader_llama":
		item, ok := e.Entries()["SaddleItem"]
		if !ok {
			return
		}
		e.Delete("SaddleItem")
		e.Set("saddle", item)
	case "minecraft:pig", "minecraft:strider":
		saddled := nbt.BoolField(e.Entries(), "Saddle")
		e.Delete("Saddle")
		if !saddled {
			return
		}
		e.Set("saddle", nbt.Compound{"id": nbt.String("minecraft:saddle"), "count": nbt.Int(1)})
	default:
		return
	}
	chances, ok := e.Entries()["drop_chances"].(nbt.CompoundTag)
	if !ok {
		chances = nbt.NewOrderedCompound(2)
		e.Set("drop_chances", chances)
	}
	chances.Set("saddle", nbt.Float(saddleEquipmentDropChance))
}

var equipmentLists = [...]struct {
	items, chances string
	slots          []string
}{
	{"ArmorItems", "ArmorDropChances", []string{"feet", "legs", "chest", "head"}},
	{"HandItems", "HandDropChances", []string{"mainhand", "offhand"}},
}

func moveEquipment(e nbt.CompoundTag) {
	equipment := nbt.NewOrderedCompound(8)
	put := func(slot string, item nbt.Tag) {
		if c, ok := item.(nbt.CompoundTag); ok {
			if _, ok := c.Entries()["id"]; ok {
				equipment.Set(slot, c)
			}
		}
	}
	for _, field := range equipmentLists {
		if list, ok := nbt.Get[nbt.List](e.Entries(), field.items); ok {
			for i, slot := range field.slots {
				if i < len(list.Items) {
					put(slot, list.Items[i])
				}
			}
		}
		e.Delete(field.items)
	}
	put("body", e.Entries()["body_armor_item"])
	put("saddle", e.Entries()["saddle"])
	e.Delete("body_armor_item")
	e.Delete("saddle")
	if len(equipment.Entries()) > 0 {
		e.Set("equipment", equipment)
	}
}

func (w *World) SaveChunkEntities(pos ChunkPos, entities []nbt.Tag) error {
	rx, rz := regionCoords(pos)
	rf, err := w.entityRegion(rx, rz)
	if err != nil {
		return err
	}
	defer w.releaseEntityRegion(rf)
	if len(entities) == 0 {
		return skipUnreadable(rf.removeChunk(pos), "chunk's entities", pos)
	}
	root := nbt.Compound{
		"DataVersion": nbt.Int(dataVersion),
		"Position":    nbt.IntArray{int32(pos.X), int32(pos.Z)},
		"Entities":    nbt.List{Elem: nbt.TypeCompound, Items: entities},
	}
	data, err := nbt.Encode("", root)
	if err != nil {
		return fmt.Errorf("serialize entities of chunk (%d,%d): %w", pos.X, pos.Z, err)
	}
	err = rf.writeChunk(pos, data)
	return skipUnreadable(err, "chunk's entities", pos)
}

func (w *World) entityRegion(rx, rz int32) (*regionFile, error) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	return w.entityRegions.get(rx, rz)
}

func (w *World) releaseEntityRegion(rf *regionFile) {
	w.regionMu.Lock()
	defer w.regionMu.Unlock()
	w.entityRegions.release(rf)
}

func (w *World) moveChunkEntities(pos ChunkPos, root nbt.Compound) (moved bool, err error) {
	entities, ok := nbt.Get[nbt.List](root, "entities")
	if !ok || len(entities.Items) == 0 {
		return false, nil
	}
	if _, has, err := w.LoadChunkEntities(pos); err != nil || has {
		return err == nil, err
	}
	version, _ := nbt.Get[nbt.Int](root, "DataVersion")
	upgradeEntities(entities, int32(version))
	return true, w.SaveChunkEntities(pos, entities.Items)
}

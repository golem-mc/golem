package entity

import "github.com/golem-mc/golem/nbt"

func (m *Mob) SetCollarColour(colour string, kind MobType) {
	if m.Type == kind {
		m.SetMetadataCollar(colour)
	}
}

func (m *Mob) SetSheepColour(colour string) {
	if m.Type == TypeSheep {
		m.SetMetadataColour(colour)
	}
}

func (m *Mob) SetShulkerDye(dye uint8) {
	if m.Type == TypeShulker {
		m.SetShulkerColor(dye)
	}
}

func (m *Mob) SetFoxVariant(id int32) {
	if m.Type == TypeFox {
		m.SetMetadataFoxVariant(id)
	}
}

func (m *Mob) SetMooshroomVariant(name string) {
	if m.Type == TypeMooshroom {
		m.SetMetadataMushroom(name)
	}
}

func (m *Mob) SetHorseColour(id int32) {
	if m.Type == TypeHorse {
		m.SetMetadataHorseVariant(id&0xFF | m.Horse.Variant&^0xFF)
	}
}

func (m *Mob) SetLlamaVariant(id int32) {
	if IsLlama(m.Type) {
		m.SetMetadataHorseVariant(id)
	}
}

func (m *Mob) SetVillagerVariant(name string) {
	if m.Type == TypeVillager || m.Type == TypeZombieVillager {
		m.SetMetadataVillagerType(name)
		m.SetMetadataVillagerFinalized(true)
	}
}

func (m *Mob) SetVariantEntry(kind MobType, name string) {
	if m.Type == kind {
		m.Variant = name
	}
}

func (m *Mob) SetSoundVariantEntry(kind MobType, name string) {
	if m.Type == kind {
		m.SoundVariant = name
	}
}

func (m *Mob) SetSalmonVariant(size int) {
	if m.Type == TypeSalmon && m.SalmonSize != size {
		m.SalmonSize = size
		m.cacheBoxDimensions()
	}
}

func (m *Mob) SetTropicalPart(mask, shift, value int32) {
	if m.Type == TypeTropicalFish {
		m.SetMetadataTropicalVariant(m.TropicalVariant&^(mask<<shift) | value&mask<<shift)
	}
}

func (m *Mob) SetCustomData(data nbt.Compound) {
	m.CustomData = nil
	if len(data) > 0 {
		m.CustomData = nbt.Copy(data).(nbt.Compound)
	}
}

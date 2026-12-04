package protocol

var equipmentSlotNames = [...]string{"mainhand", "feet", "legs", "chest", "head", "offhand", "body", "saddle"}

func EquipmentSlotID(name string) (int32, bool) {
	for id, n := range equipmentSlotNames {
		if n == name {
			return int32(id), true
		}
	}
	return 0, false
}

type Equippable struct {
	Slot            string
	EquipSound      SoundHolder
	AssetID         string
	CameraOverlay   string
	AllowedEntities EntityTypeSet
	Dispensable     bool
	Swappable       bool
	DamageOnHurt    bool
	EquipOnInteract bool
	CanBeSheared    bool
	ShearingSound   SoundHolder
}

type SoundHolder struct {
	ID       int32
	Name     string
	Range    float32
	HasRange bool
}

type EntityTypeSet struct {
	Present bool
	Tag     string
	IDs     []int32
}

func readEquippable(r *Reader) (Equippable, bool) {
	var e Equippable
	slotID := r.ReadVarInt()
	if r.Err() != nil || slotID < 0 || int(slotID) >= len(equipmentSlotNames) {
		return e, false
	}
	e.Slot = equipmentSlotNames[slotID]
	var ok bool
	if e.EquipSound, ok = readSoundHolder(r); !ok {
		return e, false
	}
	for _, id := range []*string{&e.AssetID, &e.CameraOverlay} {
		if !r.ReadBool() {
			continue
		}
		*id = r.ReadString(32767)
		if r.Err() != nil || !ValidIdentifier(*id) {
			return e, false
		}
	}
	if r.ReadBool() {
		if e.AllowedEntities, ok = readEntitySet(r); !ok {
			return e, false
		}
	}
	e.Dispensable = r.ReadBool()
	e.Swappable = r.ReadBool()
	e.DamageOnHurt = r.ReadBool()
	e.EquipOnInteract = r.ReadBool()
	e.CanBeSheared = r.ReadBool()
	if e.ShearingSound, ok = readSoundHolder(r); !ok || r.Err() != nil {
		return e, false
	}
	return e, true
}

func readSoundHolder(r *Reader) (SoundHolder, bool) {
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 || n > RegistrySizeSoundEvent {
		return SoundHolder{}, false
	}
	if n > 0 {
		return SoundHolder{ID: n - 1}, true
	}
	s := SoundHolder{Name: r.ReadString(32767)}
	if r.Err() != nil || !ValidIdentifier(s.Name) {
		return SoundHolder{}, false
	}
	if s.HasRange = r.ReadBool(); s.HasRange {
		s.Range = r.ReadF32()
	}
	return s, r.Err() == nil
}

func readEntitySet(r *Reader) (EntityTypeSet, bool) {
	set := EntityTypeSet{Present: true}
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 {
		return set, false
	}
	if n == 0 {
		set.Tag = r.ReadString(32767)
		return set, r.Err() == nil && ValidIdentifier(set.Tag)
	}
	set.IDs = make([]int32, 0, min(n-1, int32(r.Remaining())))
	for range n - 1 {
		id := r.ReadVarInt()
		if r.Err() != nil || id < 0 || id >= RegistrySizeEntityType {
			return set, false
		}
		set.IDs = append(set.IDs, id)
	}
	return set, true
}

func (s ItemStack) EquippableOf() (Equippable, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentEquippable {
			continue
		}
		r := NewReader(raw.Data)
		e, ok := readEquippable(r)
		return e, ok && r.Remaining() == 0
	}
	return Equippable{}, false
}

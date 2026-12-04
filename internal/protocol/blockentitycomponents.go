package protocol

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/google/uuid"
)

const dyeColorCount = 16

type BannerPatternLayer struct {
	Pattern        int32
	Dye            int32
	AssetID        string
	TranslationKey string
}

func (s *ItemStack) SetBannerPatterns(layers []BannerPatternLayer) bool {
	for _, layer := range layers {
		if layer.Dye < 0 || layer.Dye >= dyeColorCount {
			return false
		}
		if layer.Pattern < 0 {
			if !ValidIdentifier(layer.AssetID) {
				return false
			}
			continue
		}
		if layer.Pattern >= sizeBannerPattern() {
			return false
		}
	}
	s.setRaw(DataComponentBannerPatterns, func(value *Buffer) {
		value.PutVarInt(int32(len(layers)))
		for _, layer := range layers {
			if layer.Pattern < 0 {
				value.PutVarInt(0)
				value.PutString(layer.AssetID)
				value.PutString(layer.TranslationKey)
			} else {
				value.PutVarInt(layer.Pattern + 1)
			}
			value.PutVarInt(layer.Dye)
		}
	})
	return true
}

func (s ItemStack) BannerPatternsOf() ([]BannerPatternLayer, bool) {
	r, ok := s.rawReader(DataComponentBannerPatterns)
	if !ok {
		return nil, false
	}
	layers, ok := bannerPatternsValue(r)
	if !ok || r.Remaining() != 0 {
		return nil, false
	}
	return layers, true
}

func bannerPatternsValue(r *Reader) ([]BannerPatternLayer, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, false
	}
	layers := make([]BannerPatternLayer, 0, min(count, int32(r.Remaining()/2)))
	for range count {
		layer := BannerPatternLayer{Pattern: -1}
		switch pattern := r.ReadVarInt(); {
		case pattern == 0:
			asset := r.ReadString(32767)
			if r.Err() != nil || !ValidIdentifier(asset) {
				return nil, false
			}
			layer.AssetID = asset
			layer.TranslationKey = r.ReadString(32767)
		case pattern > 0 && pattern <= sizeBannerPattern():
			layer.Pattern = pattern - 1
		default:
			return nil, false
		}
		layer.Dye = r.ReadVarInt()
		if r.Err() != nil {
			return nil, false
		}
		layers = append(layers, layer)
	}
	if r.Err() != nil {
		return nil, false
	}
	return layers, true
}

type ProfileProperty struct {
	Name      string
	Value     string
	Signature string
	Signed    bool
}

type SkinPatch struct {
	Body   string
	Cape   string
	Elytra string
	Model  string
}

type Profile struct {
	UUID       uuid.UUID
	Name       string
	HasUUID    bool
	HasName    bool
	Properties []ProfileProperty
	Skin       SkinPatch
}

func (s *ItemStack) SetProfile(p Profile) bool {
	var value Buffer
	if p.HasName && p.HasUUID {
		value.PutBool(true)
		value.PutUUID(p.UUID)
		value.PutString(p.Name)
	} else {
		value.PutBool(false)
		value.PutBool(p.HasName)
		if p.HasName {
			value.PutString(p.Name)
		}
		value.PutBool(p.HasUUID)
		if p.HasUUID {
			value.PutUUID(p.UUID)
		}
	}
	value.PutVarInt(int32(len(p.Properties)))
	for _, prop := range p.Properties {
		value.PutString(prop.Name)
		value.PutString(prop.Value)
		value.PutBool(prop.Signed)
		if prop.Signed {
			value.PutString(prop.Signature)
		}
	}
	for _, tex := range []string{p.Skin.Body, p.Skin.Cape, p.Skin.Elytra} {
		value.PutBool(tex != "")
		if tex != "" {
			value.PutString(tex)
		}
	}
	value.PutBool(p.Skin.Model != "")
	if p.Skin.Model != "" {
		value.PutBool(p.Skin.Model == "slim")
	}
	if r := NewReader(value.Bytes()); !readProfile(r) || r.Remaining() != 0 {
		return false
	}
	s.SetRaw(RawComponent{Type: DataComponentProfile, Data: value.Bytes()})
	return true
}

func (s ItemStack) ProfileOf() (Profile, bool) {
	r, ok := s.rawReader(DataComponentProfile)
	if !ok {
		return Profile{}, false
	}
	p, ok := profileValue(r)
	if !ok || r.Remaining() != 0 {
		return Profile{}, false
	}
	return p, true
}

func profileValue(r *Reader) (Profile, bool) {
	var p Profile
	if r.ReadBool() {
		p.UUID = r.ReadUUID()
		p.HasUUID = true
		p.Name = r.ReadString(16)
		p.HasName = true
	} else {
		if r.ReadBool() {
			p.Name = r.ReadString(16)
			p.HasName = true
		}
		if r.ReadBool() {
			p.UUID = r.ReadUUID()
			p.HasUUID = true
		}
	}
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 || count > 16 {
		return Profile{}, false
	}
	for range count {
		var prop ProfileProperty
		prop.Name = r.ReadString(64)
		prop.Value = r.ReadString(32767)
		if r.ReadBool() {
			prop.Signature = r.ReadString(1024)
			prop.Signed = true
		}
		p.Properties = append(p.Properties, prop)
	}
	skin, ok := skinPatchValue(r)
	if !ok {
		return Profile{}, false
	}
	p.Skin = skin
	return p, true
}

func skinPatchValue(r *Reader) (SkinPatch, bool) {
	var p SkinPatch
	for _, dst := range []*string{&p.Body, &p.Cape, &p.Elytra} {
		if r.ReadBool() {
			id := r.ReadString(32767)
			if r.Err() != nil || !ValidIdentifier(id) {
				return SkinPatch{}, false
			}
			*dst = id
		}
	}
	if r.ReadBool() {
		p.Model = "wide"
		if r.ReadBool() {
			p.Model = "slim"
		}
	}
	if r.Err() != nil {
		return SkinPatch{}, false
	}
	return p, true
}

func (s *ItemStack) SetNoteBlockSound(id string) bool {
	if !ValidIdentifier(id) {
		return false
	}
	s.setRaw(DataComponentNoteBlockSound, func(value *Buffer) {
		value.PutString(id)
	})
	return true
}

func (s ItemStack) NoteBlockSoundOf() (string, bool) {
	r, ok := s.rawReader(DataComponentNoteBlockSound)
	if !ok {
		return "", false
	}
	id := r.ReadString(32767)
	if r.Err() != nil || r.Remaining() != 0 || !ValidIdentifier(id) {
		return "", false
	}
	return id, true
}

func (s ItemStack) JukeboxPlayableOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentJukeboxPlayable)
	if !ok {
		return 0, false
	}
	id := r.ReadVarInt()
	if r.Err() != nil || r.Remaining() != 0 || id < 1 || id > sizeJukeboxSong() {
		return 0, false
	}
	return id - 1, true
}

func (s *ItemStack) SetJukeboxPlayable(id int32) {
	s.setRaw(DataComponentJukeboxPlayable, func(value *Buffer) {
		value.PutVarInt(id + 1)
	})
}

func (s *ItemStack) SetPotDecorations(sides [4]ItemStack) bool {
	var value Buffer
	for _, side := range sides {
		if side.Empty() {
			value.PutBool(false)
			continue
		}
		if side.ItemID <= 0 || side.ItemID >= RegistrySizeItem || side.Count < 1 {
			return false
		}
		value.PutBool(true)
		value.PutItemTemplate(side)
	}
	s.SetRaw(RawComponent{Type: DataComponentPotDecorations, Data: value.Bytes()})
	return true
}

func (s ItemStack) PotDecorationsOf() ([4]ItemStack, bool) {
	r, ok := s.rawReader(DataComponentPotDecorations)
	if !ok {
		return [4]ItemStack{}, false
	}
	sides, ok := potDecorationsValue(r, 0)
	if !ok || r.Remaining() != 0 {
		return [4]ItemStack{}, false
	}
	return sides, true
}

func potDecorationsValue(r *Reader, depth int) ([4]ItemStack, bool) {
	var sides [4]ItemStack
	for i := range sides {
		present := r.ReadBool()
		if r.Err() != nil {
			return [4]ItemStack{}, false
		}
		if !present {
			continue
		}
		side, ok := readItemTemplate(r, depth)
		if !ok {
			return [4]ItemStack{}, false
		}
		sides[i] = side
	}
	return sides, true
}

func readNoteBlockSound(r *Reader) bool {
	return readIdentifier(r)
}

func readPotDecorations(r *Reader, depth int) bool {
	_, ok := potDecorationsValue(r, depth)
	return ok
}

type Bee struct {
	EntityType     int32
	Data           nbt.CompoundTag
	TicksInHive    int32
	MinTicksInHive int32
}

func (s *ItemStack) SetBees(bees []Bee) bool {
	var value Buffer
	value.PutVarInt(int32(len(bees)))
	for _, bee := range bees {
		if bee.EntityType < 0 || bee.EntityType >= RegistrySizeEntityType {
			return false
		}
		data, err := nbt.EncodeNetwork(withoutEntityID(bee.Data))
		if err != nil {
			return false
		}
		value.PutVarInt(bee.EntityType)
		value.PutRaw(data)
		value.PutVarInt(bee.TicksInHive)
		value.PutVarInt(bee.MinTicksInHive)
	}
	s.SetRaw(RawComponent{Type: DataComponentBees, Data: value.Bytes()})
	return true
}

func (s ItemStack) BeesOf() ([]Bee, bool) {
	r, ok := s.rawReader(DataComponentBees)
	if !ok {
		return nil, false
	}
	bees, ok := beesValue(r)
	if !ok || r.Remaining() != 0 {
		return nil, false
	}
	return bees, true
}

func readBees(r *Reader) bool {
	_, ok := beesValue(r)
	return ok
}

func beesValue(r *Reader) ([]Bee, bool) {
	count := r.ReadVarInt()
	if r.Err() != nil || count < 0 {
		return nil, false
	}
	bees := make([]Bee, 0, min(count, int32(r.Remaining()/5)))
	for range count {
		entityType := r.ReadVarInt()
		if r.Err() != nil || entityType < 0 || entityType >= RegistrySizeEntityType {
			return nil, false
		}
		tag, n, err := nbt.DecodeNetworkOrderedQuota(r.data[r.pos:], nbt.NetworkQuota)
		if err != nil {
			r.fail(err)
			return nil, false
		}
		data, ok := tag.(nbt.CompoundTag)
		if !ok {
			return nil, false
		}
		r.pos += n
		ticks := r.ReadVarInt()
		minTicks := r.ReadVarInt()
		if r.Err() != nil {
			return nil, false
		}
		bees = append(bees, Bee{
			EntityType:     entityType,
			Data:           withoutEntityID(data),
			TicksInHive:    ticks,
			MinTicksInHive: minTicks,
		})
	}
	if r.Err() != nil {
		return nil, false
	}
	return bees, true
}

func (s *ItemStack) SetBaseColor(dye int32) bool {
	if dye < 0 || dye >= dyeColorCount {
		return false
	}
	s.setRaw(DataComponentBaseColor, func(value *Buffer) {
		value.PutVarInt(dye)
	})
	return true
}

func (s ItemStack) BaseColorOf() (int32, bool) {
	r, ok := s.rawReader(DataComponentBaseColor)
	if !ok {
		return 0, false
	}
	dye := r.ReadVarInt()
	if r.Err() != nil || r.Remaining() != 0 {
		return 0, false
	}
	if dye < 0 || dye >= dyeColorCount {
		dye = 0
	}
	return dye, true
}

func readBaseColor(r *Reader) bool {
	r.ReadVarInt()
	return r.Err() == nil
}

type SignText struct {
	Messages [4]nbt.Tag
	Filtered *[4]nbt.Tag
	Dye      int32
	Glowing  bool
}

func signTextComponent(front bool) int32 {
	if front {
		return DataComponentSignTextFront
	}
	return DataComponentSignTextBack
}

func (s *ItemStack) SetSignText(front bool, text SignText) {
	s.setRaw(signTextComponent(front), func(value *Buffer) {
		for _, line := range text.Messages {
			value.PutText(Text{Raw: line})
		}
		value.PutBool(text.Filtered != nil)
		if text.Filtered != nil {
			for _, line := range text.Filtered {
				value.PutText(Text{Raw: line})
			}
		}
		value.PutVarInt(text.Dye)
		value.PutBool(text.Glowing)
	})
}

func (s ItemStack) SignTextOf(front bool) (SignText, bool) {
	component := signTextComponent(front)
	r, ok := s.rawReader(component)
	if !ok {
		return SignText{}, false
	}
	text, ok := signTextValue(r)
	return text, ok && r.Remaining() == 0
}

func readSignText(r *Reader) bool {
	_, ok := signTextValue(r)
	return ok
}

func signTextValue(r *Reader) (SignText, bool) {
	var text SignText
	if !readSignLines(r, &text.Messages) {
		return SignText{}, false
	}
	if r.ReadBool() {
		var filtered [4]nbt.Tag
		if !readSignLines(r, &filtered) {
			return SignText{}, false
		}
		text.Filtered = &filtered
	}
	text.Dye = r.ReadVarInt()
	text.Glowing = r.ReadBool()
	return text, r.Err() == nil
}

func readSignLines(r *Reader, lines *[4]nbt.Tag) bool {
	for i := range lines {
		line, ok := ReadComponentText(r)
		if !ok {
			return false
		}
		lines[i] = TextTag(line)
	}
	return true
}

func (s *ItemStack) SetWaxed() {
	s.SetRaw(RawComponent{Type: DataComponentWaxed})
}

func (s ItemStack) Waxed() bool {
	_, ok := s.rawReader(DataComponentWaxed)
	return ok
}

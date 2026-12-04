package protocol

import "slices"

type CustomModelData struct {
	Floats  []float32
	Flags   []bool
	Strings []string
	Colors  []int32
}

func (s *ItemStack) SetCustomModelData(d CustomModelData) {
	var b Buffer
	b.PutVarInt(int32(len(d.Floats)))
	for _, f := range d.Floats {
		b.PutF32(f)
	}
	b.PutVarInt(int32(len(d.Flags)))
	for _, f := range d.Flags {
		b.PutBool(f)
	}
	b.PutVarInt(int32(len(d.Strings)))
	for _, str := range d.Strings {
		b.PutString(str)
	}
	b.PutVarInt(int32(len(d.Colors)))
	for _, c := range d.Colors {
		b.PutI32(c)
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentCustomModelData, Data: b.Bytes()})
}

func (s ItemStack) CustomModelDataOf() (CustomModelData, bool) {
	for _, raw := range s.Raw {
		if raw.Type == DataComponentCustomModelData {
			return readCustomModelData(NewReader(raw.Data))
		}
	}
	return CustomModelData{}, false
}

func readCustomModelData(r *Reader) (CustomModelData, bool) {
	var d CustomModelData
	count := func() int {
		n := r.ReadVarInt()
		if r.Err() != nil || n < 0 || int(n) > r.Remaining() {
			return -1
		}
		return int(n)
	}
	n := count()
	for range n {
		d.Floats = append(d.Floats, r.ReadF32())
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Flags = append(d.Flags, r.ReadBool())
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Strings = append(d.Strings, r.ReadString(32767))
	}
	if n < 0 {
		return CustomModelData{}, false
	}
	n = count()
	for range n {
		d.Colors = append(d.Colors, r.ReadI32())
	}
	if n < 0 || r.Err() != nil {
		return CustomModelData{}, false
	}
	return d, true
}

type ContainerLoot struct {
	Table string
	Seed  int64
}

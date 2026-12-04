package registry

import (
	"sync/atomic"

	"github.com/golem-mc/golem/nbt"
)

// SoundVariantSet is one mob sound set of a *_sound_variant entry; a field a registry's entries do not have stays SoundNone.
type SoundVariantSet struct {
	Ambient, Hurt, Death, Eat, Step               Sound
	Growl, Whine, Pant                            Sound
	BegForFood, Hiss, Purr, Purreow, StrayAmbient Sound
}

// SoundVariantRegistries are the registries SoundVariantOf serves.
var SoundVariantRegistries = []string{
	"minecraft:cat_sound_variant",
	"minecraft:chicken_sound_variant",
	"minecraft:cow_sound_variant",
	"minecraft:pig_sound_variant",
	"minecraft:wolf_sound_variant",
}

var soundVariantFields = map[string]func(*SoundVariantSet) *Sound{
	"ambient_sound":       func(s *SoundVariantSet) *Sound { return &s.Ambient },
	"hurt_sound":          func(s *SoundVariantSet) *Sound { return &s.Hurt },
	"death_sound":         func(s *SoundVariantSet) *Sound { return &s.Death },
	"eat_sound":           func(s *SoundVariantSet) *Sound { return &s.Eat },
	"step_sound":          func(s *SoundVariantSet) *Sound { return &s.Step },
	"growl_sound":         func(s *SoundVariantSet) *Sound { return &s.Growl },
	"whine_sound":         func(s *SoundVariantSet) *Sound { return &s.Whine },
	"pant_sound":          func(s *SoundVariantSet) *Sound { return &s.Pant },
	"beg_for_food_sound":  func(s *SoundVariantSet) *Sound { return &s.BegForFood },
	"hiss_sound":          func(s *SoundVariantSet) *Sound { return &s.Hiss },
	"purr_sound":          func(s *SoundVariantSet) *Sound { return &s.Purr },
	"purreow_sound":       func(s *SoundVariantSet) *Sound { return &s.Purreow },
	"stray_ambient_sound": func(s *SoundVariantSet) *Sound { return &s.StrayAmbient },
}

type soundVariantKey [2]string

var soundVariantsNow = func() *atomic.Pointer[map[soundVariantKey][2]SoundVariantSet] {
	var p atomic.Pointer[map[soundVariantKey][2]SoundVariantSet]
	m := buildSoundVariants()
	p.Store(&m)
	return &p
}()

func reindexSoundVariants() {
	m := buildSoundVariants()
	soundVariantsNow.Store(&m)
}

// SoundVariantOf returns the adult or baby sound set of a *_sound_variant entry, false for an entry the registry does not have.
func SoundVariantOf(registryName, entry string, baby bool) (SoundVariantSet, bool) {
	sets, ok := (*soundVariantsNow.Load())[soundVariantKey{registryName, entry}]
	if !ok {
		return SoundVariantSet{}, false
	}
	if baby {
		return sets[1], true
	}
	return sets[0], true
}

func buildSoundVariants() map[soundVariantKey][2]SoundVariantSet {
	out := map[soundVariantKey][2]SoundVariantSet{}
	for _, regName := range SoundVariantRegistries {
		r, ok := Get(regName)
		if !ok {
			continue
		}
		for _, name := range r.Entries {
			if data, packed := nbt.CompoundView(r.Data[name]); packed {
				if sets, ok := packSoundSets(regName, data); ok {
					out[soundVariantKey{regName, name}] = sets
					continue
				}
			}
			if raw, ok := builtinSoundVariants[regName][name]; ok {
				var sets [2]SoundVariantSet
				for i := range sets {
					sets[i], _ = soundSetOf(regName, raw[i], false)
				}
				out[soundVariantKey{regName, name}] = sets
			}
		}
	}
	return out
}

func packSoundSets(regName string, data nbt.Compound) ([2]SoundVariantSet, bool) {
	var sets [2]SoundVariantSet
	adult, hasAdult := nbt.CompoundView(data["adult_sounds"])
	baby, hasBaby := nbt.CompoundView(data["baby_sounds"])
	if !hasAdult {
		adult, baby, hasBaby = data, data, true
	}
	if !hasBaby {
		return sets, false
	}
	for i, c := range [2]nbt.Compound{adult, baby} {
		raw := make(map[string]string, len(c))
		for key, tag := range c {
			raw[key] = soundEventName(tag)
		}
		set, ok := soundSetOf(regName, raw, true)
		if !ok {
			return sets, false
		}
		sets[i] = set
	}
	return sets, true
}

func soundEventName(tag nbt.Tag) string {
	if s, ok := tag.(nbt.String); ok {
		return Qualify(string(s))
	}
	if c, ok := nbt.CompoundView(tag); ok {
		if s, ok := c["sound_id"].(nbt.String); ok {
			return Qualify(string(s))
		}
	}
	return ""
}

func soundSetOf(regName string, raw map[string]string, strict bool) (SoundVariantSet, bool) {
	var set SoundVariantSet
	if strict {
		for key := range builtinSoundVariants[regName]["minecraft:classic"][0] {
			if raw[key] == "" {
				return set, false
			}
		}
	}
	for key, name := range raw {
		if field, ok := soundVariantFields[key]; ok && name != "" {
			*field(&set) = SoundByName(name)
		}
	}
	return set, true
}

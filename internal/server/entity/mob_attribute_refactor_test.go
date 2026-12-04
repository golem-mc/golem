package entity

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"slices"
	"strings"
	"testing"
)

var updateAttributeRefactor = flag.Bool("update-attribute-refactor", false, "print the supplier baseline digest")

func TestMobAttributeSupplierRefactorBaseline(t *testing.T) {
	var canonical []byte
	for _, test := range attributeRefactorCases() {
		supplier := test.mob.AttributeSupplier()
		names := make([]string, 0, len(supplier.Names))
		for name := range supplier.Names {
			names = append(names, name)
		}
		slices.Sort(names)
		keys := make([]string, 0, len(supplier.Bases))
		for name := range supplier.Bases {
			keys = append(keys, name)
		}
		slices.Sort(keys)
		text := fmt.Sprintf("%s names=%q", test.name, names)
		for _, name := range keys {
			text += fmt.Sprintf(" %q=%v", name, supplier.Bases[name])
		}
		canonical = append(canonical, text+"\n"...)
	}
	sum := sha256.Sum256(canonical)
	digest := hex.EncodeToString(sum[:])
	const want = "5308ca6c98a181b8ff0e912a357cac1a7315bad0f14f4577b64337430879f15c"
	if *updateAttributeRefactor {
		fmt.Println(digest)
		return
	}
	if digest != want {
		t.Fatalf("supplier digest = %s, want %s", digest, want)
	}
}

type attributeRefactorCase struct {
	name string
	mob  *Mob
}

func attributeRefactorCases() []attributeRefactorCase {
	resolveKinds()
	var tests []attributeRefactorCase
	for typ, kind := range kinds {
		if kind == nil {
			continue
		}
		name := MobType(typ).Name()
		tests = append(tests, attributeRefactorCase{
			name: name,
			mob:  NewMob(MobType(typ), 1, 0, 64, 0, 1),
		})
	}
	slices.SortFunc(tests, func(a, b attributeRefactorCase) int {
		return strings.Compare(a.name, b.name)
	})
	baby := NewMob(TypeCow, 2, 0, 64, 0, 2)
	baby.BabyAge = -1
	tests = append(tests, attributeRefactorCase{"baby cow", baby})
	for _, typ := range []MobType{TypeSlime, TypeMagmaCube, TypeSulfurCube} {
		for i, size := range []int{1, 2, 4} {
			mob := NewMob(typ, int32(3+i), 0, 64, 0, 3)
			mob.SetSize(size, true)
			tests = append(tests, attributeRefactorCase{
				name: fmt.Sprintf("%s size %d", typ.Name(), size),
				mob:  mob,
			})
		}
	}
	killer := NewMob(TypeRabbit, 13, 0, 64, 0, 13)
	killer.RabbitType = rabbitEvil
	tests = append(tests, attributeRefactorCase{"killer bunny", killer})
	return tests
}

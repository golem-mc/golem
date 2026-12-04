package main

import (
	"fmt"
	"regexp"
	"strconv"
)

func init() {
	register(generator{
		name: "entitysizes",
		doc:  "registry/entitysizes_gen.go: the size, tracking range, update interval and fire immunity of every entity type",
		run:  runEntitySizes,
	})
}

var entitySizeLine = regexp.MustCompile(`(?m)ENTITYTYPE (\S+) (\S+) (\S+) (\S+) (\d+) (\d+) (true|false)$`)

func runEntitySizes(e *env) error {
	lines, err := e.asked("EntityTypeSizes", entitySizeLine)
	if err != nil {
		return err
	}
	if err := needAtLeast(len(lines), 100, "entity types"); err != nil {
		return err
	}
	registries, err := e.ref.Registries()
	if err != nil {
		return err
	}
	names, err := registries.NamesByID("minecraft:entity_type")
	if err != nil {
		return err
	}
	if len(lines) != len(names) {
		return fmt.Errorf("entitysizes: the dump has %d entity types, the registry %d", len(lines), len(names))
	}
	f := e.file("registry", "from the entity types of the vanilla server of Minecraft {version}")
	f.WriteString("// EntityTypeSize is what an entity type's builder in EntityTypes sets: the\n" +
		"// bounding box and eye height (float, as in vanilla), the client tracking range\n" +
		"// in chunks and the movement update interval in ticks.\n" +
		"type EntityTypeSize struct {\n" +
		"\tWidth, Height, EyeHeight float32\n" +
		"\tTrackingRange, UpdateInterval int\n" +
		"\tFireImmune bool\n}\n\n" +
		"// entityTypeSizes is indexed by entity type ID.\nvar entityTypeSizes = [...]EntityTypeSize{\n")
	for i, m := range lines {
		if m[1] != names[i] {
			return fmt.Errorf("entitysizes: entity type %d is %s in the dump and %s in the registry", i, m[1], names[i])
		}
		f.Printf("\t{%s, %s, %s, %s, %s, %s}, // %s\n", floatLit(m[2]), floatLit(m[3]), floatLit(m[4]), m[5], m[6], m[7], m[1])
	}
	f.WriteString("}\n")
	return e.emit("registry/entitysizes_gen.go", f)
}

// floatLit spells a Java float as the shortest literal that reads back as
// the same float32.
func floatLit(s string) string {
	v, err := strconv.ParseFloat(s, 32)
	if err != nil {
		fail("%q is not a float", s)
	}
	return strconv.FormatFloat(v, 'g', -1, 32)
}

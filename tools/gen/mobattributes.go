package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/golem-mc/golem/tools/internal/gogen"
)

func init() {
	register(generator{
		name: "mobattributes",
		doc:  "internal/server/entity/mob_attributes_gen.go: the attribute set and non-default bases of every living entity type",
		run:  runMobAttributes,
	})
}

var mobAttributeLine = regexp.MustCompile(`(?m)ATTR (\S+) (\S+) (\S+) (\S+)$`)

func runMobAttributes(e *env) error {
	registries, err := e.ref.Registries()
	if err != nil {
		return err
	}
	attributes, err := registries.NamesByID("minecraft:attribute")
	if err != nil {
		return err
	}
	if len(attributes) >= 64 {
		return fmt.Errorf("mobattributes: %d attributes do not fit the generated mask", len(attributes))
	}
	attributeIDs := map[string]int{}
	for id, name := range attributes {
		attributeIDs[name] = id
	}

	lines, err := e.asked("MobAttributes", mobAttributeLine)
	if err != nil {
		return err
	}
	type base struct {
		id      int
		value   float64
		changed bool
	}
	dumps := map[string][]base{}
	for _, line := range lines {
		attrID, ok := attributeIDs[line[2]]
		if !ok {
			return fmt.Errorf("mobattributes: unknown attribute %s", line[2])
		}
		value, fallback := atof(line[3]), atof(line[4])
		dumps[line[1]] = append(dumps[line[1]], base{attrID, value, value != fallback})
	}
	if err := needAtLeast(len(dumps), 80, "mob attribute suppliers"); err != nil {
		return err
	}
	for typeName := range dumps {
		slices.SortFunc(dumps[typeName], func(a, b base) int { return a.id - b.id })
	}

	entityTypes, err := registries.NamesByID("minecraft:entity_type")
	if err != nil {
		return err
	}
	f := e.file("entity", "by tools/gen mobattributes from DefaultAttributes in the vanilla {version} server")
	f.WriteString("import \"github.com/golem-mc/golem/registry\"\n\n")
	f.WriteString("type mobAttributeDefaults struct {\n\thas, changed uint64\n\tbases [registry.NumAttributes]float64\n}\n\n")
	f.WriteString("var mobAttributeSuppliers = [registry.EntityTypeCount]mobAttributeDefaults{\n")
	for _, name := range entityTypes {
		bases, ok := dumps[name]
		if !ok {
			continue
		}
		entityIdent, err := ident("EntityType", name)
		if err != nil {
			return fmt.Errorf("mobattributes: %w", err)
		}
		has := make([]string, len(bases))
		changed := make([]string, 0, len(bases))
		values := make([]string, 0, len(bases))
		for i, entry := range bases {
			attrIdent, err := ident("Attribute", attributes[entry.id])
			if err != nil {
				return fmt.Errorf("mobattributes: %w", err)
			}
			has[i] = "1<<registry." + attrIdent
			if entry.changed {
				changed = append(changed, has[i])
				values = append(values, "registry."+attrIdent+": "+gogen.Float(entry.value))
			}
		}
		f.Printf("\tregistry.%s: {has: %s,\n", entityIdent, strings.Join(has, " |\n\t\t"))
		if len(changed) == 0 {
			f.WriteString("\t\tchanged: 0, bases: [registry.NumAttributes]float64{},\n")
		} else {
			f.Printf("\t\tchanged: %s,\n\t\tbases: [registry.NumAttributes]float64{\n", strings.Join(changed, " |\n\t\t\t"))
			for _, value := range values {
				f.WriteString("\t\t\t" + value + ",\n")
			}
			f.WriteString("\t\t},\n")
		}
		f.WriteString("\t},\n")
	}
	f.WriteString("}\n")
	return e.emit("internal/server/entity/mob_attributes_gen.go", f)
}

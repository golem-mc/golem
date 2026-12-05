package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type contactSet uint16

const (
	contactFire contactSet = 1 << iota
	contactCactus
	contactLavaCauldron
	contactPowderSnow
	contactLayeredCauldron
	contactWitherRose
	contactEyeblossom
	contactCrop
	contactBubbleColumn
	contactBerryBush
	contactStuck
	contactHoney
)

var contactOf = func() *[registry.BlockCount]contactSet {
	t := new([registry.BlockCount]contactSet)
	for s := range uint16(registry.StateCount) {
		var set contactSet
		if _, lit := rules.CampfireDamage(s); lit || rules.IsFire(s) {
			set |= contactFire
		}
		for _, c := range []struct {
			bit  contactSet
			test func(uint16) bool
		}{
			{contactCactus, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockCactus }},
			{contactBerryBush, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockSweetBerryBush }},
			{contactStuck, func(s uint16) bool { _, _, _, ok := rules.StuckMultiplier(s, true, false); return ok }},
			{contactLavaCauldron, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockLavaCauldron }},
			{contactPowderSnow, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockPowderSnow }},
			{contactLayeredCauldron, rules.IsLayeredCauldron},
			{contactWitherRose, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockWitherRose }},
			{contactCrop, rules.IsTrampledCrop},
			{contactEyeblossom, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockOpenEyeblossom }},
			{contactHoney, func(s uint16) bool { return registry.BlockOf(s) == registry.BlockHoneyBlock }},
			{contactBubbleColumn, func(s uint16) bool { _, ok := rules.BubbleColumnDrag(s); return ok }},
		} {
			if c.test(s) {
				set |= c.bit
			}
		}
		t[registry.BlockOf(s)] |= set
	}
	return t
}()

type contactScan struct {
	box AABB
	set contactSet
	ok  bool
}

func (m *Mob) touches(w World, scan *contactScan, want contactSet) bool {
	return scan.touches(w, m.mobBox(), want)
}

func (scan *contactScan) touches(w World, box AABB, want contactSet) bool {
	if !scan.ok || box != scan.box {
		scan.box, scan.set, scan.ok = box, 0, true
		box.insideCells(func(x, y, z int32) {
			scan.set |= contactOf[registry.BlockOf(w.BlockAt(x, y, z))]
		})
	}
	return scan.set&want != 0
}

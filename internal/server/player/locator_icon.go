package player

import (
	"math"

	"github.com/golem-mc/golem/nbt"
)

const DefaultWaypointStyle = "minecraft:default"

type LocatorIcon struct {
	Style    string
	Color    int32
	HasColor bool
}

func (i LocatorIcon) HasData() bool {
	return i.Style != DefaultWaypointStyle && i.Style != "" || i.HasColor
}

func (i LocatorIcon) StyleName() string {
	if i.Style == "" {
		return DefaultWaypointStyle
	}
	return i.Style
}

func (i LocatorIcon) Tag() nbt.Compound {
	tag := nbt.Compound{"style": nbt.String(i.StyleName())}
	if i.HasColor {
		tag["color"] = nbt.Int(i.Color)
	}
	return tag
}

func LocatorIconFromTag(tag nbt.Compound) LocatorIcon {
	icon := LocatorIcon{Style: DefaultWaypointStyle}
	if style, ok := nbt.Get[nbt.String](tag, "style"); ok && style != "" {
		icon.Style = string(style)
	}
	switch color := tag["color"].(type) {
	case nbt.Int:
		icon.Color, icon.HasColor = int32(color), true
	case nbt.List:
		if len(color.Items) != 3 {
			break
		}
		rgb := int32(-1 << 24)
		for n, item := range color.Items {
			f, ok := item.(nbt.Float)
			if !ok {
				return icon
			}
			rgb |= (int32(math.Floor(float64(f*255))) & 0xFF) << (16 - 8*n)
		}
		icon.Color, icon.HasColor = rgb, true
	}
	return icon
}

func (p *Player) LocatorIcon() LocatorIcon {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return LocatorIcon{Style: p.locatorIcon.StyleName(), Color: p.locatorIcon.Color, HasColor: p.locatorIcon.HasColor}
}

func (p *Player) SetLocatorIcon(icon LocatorIcon) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.locatorIcon = icon
}

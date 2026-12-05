package rules

import (
	"math"
	"strings"

	"github.com/golem-mc/golem/registry"
)

var signFacingYaw = map[string]float64{
	"north": 180,
	"south": 0,
	"west":  90,
	"east":  270,
}

var signPanelCentre = map[string][2]float64{
	"north": {0.5, 0.9375},
	"south": {0.5, 0.0625},
	"west":  {0.9375, 0.5},
	"east":  {0.0625, 0.5},
}

func SignFrontFacing(state uint16, x, z int32, px, pz float64) bool {
	frontYaw := 0.0
	cx, cz := 0.5, 0.5
	if segment, ok := registry.StateInt(state, registry.PropRotation); ok {

		frontYaw = float64(segment) * 22.5
	} else if facing := registry.StateValue(state, registry.PropFacing); facing != "" {
		yaw, known := signFacingYaw[facing]
		if !known {
			return false
		}
		frontYaw = yaw

		if registry.BlockOf(state).InGroup(registry.GroupWallSign) {
			if centre, ok := signPanelCentre[facing]; ok {
				cx, cz = centre[0], centre[1]
			}
		}
	} else {
		return false
	}

	playerYaw := math.Atan2(pz-(float64(z)+cz), px-(float64(x)+cx))*180/math.Pi - 90

	return math.Abs(math.Remainder(playerYaw-frontYaw, 360)) <= 90
}

func StripFormatting(line string) string {
	if !strings.Contains(line, "§") {
		return line
	}
	var out strings.Builder
	out.Grow(len(line))
	for i := 0; i < len(line); i++ {
		if i+2 < len(line) && line[i] == 0xC2 && line[i+1] == 0xA7 && isFormatCode(line[i+2]) {
			i += 2
			continue
		}
		out.WriteByte(line[i])
	}
	return out.String()
}

func isFormatCode(c byte) bool {
	lower := c | 0x20
	return (c >= '0' && c <= '9') || (lower >= 'a' && lower <= 'f') ||
		(lower >= 'k' && lower <= 'o') || lower == 'r'
}

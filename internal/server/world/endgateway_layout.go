package world

import "github.com/golem-mc/golem/registry"

var EndGatewayState = registry.MustState("minecraft:end_gateway", nil)

var bedrockLayoutState = registry.MustState("minecraft:bedrock", nil)

type EndGatewayPortalCell struct {
	X, Y, Z int32
	State   uint16
}

func EndGatewayPortalCells(ox, oy, oz int32) []EndGatewayPortalCell {
	var out []EndGatewayPortalCell
	for z := oz - 1; z <= oz+1; z++ {
		for y := oy - 2; y <= oy+2; y++ {
			for x := ox - 1; x <= ox+1; x++ {
				sameX, sameY, sameZ := x == ox, y == oy, z == oz
				end := y == oy-2 || y == oy+2
				state := bedrockLayoutState
				switch {
				case sameX && sameY && sameZ:
					state = EndGatewayState
				case sameY, !sameX && !sameZ || end:
					state = airState
				}
				if end && sameX && sameZ {
					state = bedrockLayoutState
				}
				out = append(out, EndGatewayPortalCell{x, y, z, state})
			}
		}
	}
	return out
}

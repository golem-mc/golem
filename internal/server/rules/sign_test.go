package rules

import "testing"

func TestSignFrontFacing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		block     string
		props     map[string]string
		x, z      int32
		px, pz    float64
		wantFront bool
	}{
		{

			name: "standing front", block: "minecraft:oak_sign", props: map[string]string{"rotation": "0", "waterlogged": "false"},
			x: 4, z: 7, px: 4.5, pz: 8.5, wantFront: true,
		},
		{
			name: "standing back", block: "minecraft:oak_sign", props: map[string]string{"rotation": "0", "waterlogged": "false"},
			x: 4, z: 7, px: 4.5, pz: 5.5, wantFront: false,
		},
		{

			name: "standing turned", block: "minecraft:oak_sign", props: map[string]string{"rotation": "8", "waterlogged": "false"},
			x: 0, z: 0, px: 0.5, pz: -2, wantFront: true,
		},
		{

			name: "standing west", block: "minecraft:oak_sign", props: map[string]string{"rotation": "4"},
			x: 0, z: 0, px: -3, pz: 0.5, wantFront: true,
		},
		{

			name: "standing east", block: "minecraft:oak_sign", props: map[string]string{"rotation": "4"},
			x: 0, z: 0, px: 2, pz: 0.5, wantFront: false,
		},
		{

			name: "wall front", block: "minecraft:oak_wall_sign", props: map[string]string{"facing": "north"},
			x: 4, z: 7, px: 4.5, pz: 5.5, wantFront: true,
		},
		{
			name: "wall back", block: "minecraft:oak_wall_sign", props: map[string]string{"facing": "north"},
			x: 4, z: 7, px: 4.5, pz: 8.5, wantFront: false,
		},
		{

			name: "wall east", block: "minecraft:oak_wall_sign", props: map[string]string{"facing": "east"},
			x: 0, z: 0, px: 2.5, pz: 0.5, wantFront: true,
		},
		{

			name: "wall south", block: "minecraft:oak_wall_sign", props: map[string]string{"facing": "south"},
			x: 0, z: 0, px: 0.5, pz: 2.5, wantFront: true,
		},
		{

			name: "hanging front", block: "minecraft:oak_hanging_sign", props: map[string]string{"rotation": "0", "attached": "false"},
			x: 4, z: 7, px: 4.5, pz: 8.5, wantFront: true,
		},
		{

			name: "wall hanging back", block: "minecraft:oak_wall_hanging_sign", props: map[string]string{"facing": "west"},
			x: 0, z: 0, px: 2, pz: 0.5, wantFront: false,
		},
		{

			name: "wall hanging centre", block: "minecraft:oak_wall_hanging_sign", props: map[string]string{"facing": "north"},
			x: 4, z: 7, px: 4.5, pz: 7.7, wantFront: false,
		},
	}
	for _, tc := range tests {
		if got := SignFrontFacing(stateWith(t, tc.block, tc.props), tc.x, tc.z, tc.px, tc.pz); got != tc.wantFront {
			t.Errorf("%s: SignFrontFacing = %v, want %v", tc.name, got, tc.wantFront)
		}
	}
}

func TestStripFormatting(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in, want string
	}{
		{"plain", "plain"},
		{"§6Gold", "Gold"},
		{"§l§oBold italics§r", "Bold italics"},
		{"§rreset", "reset"},
		{"§", "§"},
		{"§xNot a code", "§xNot a code"},
		{"A§1B§2C", "ABC"},
		{"colour §achar and §zchar", "colour char and §zchar"},
		{"", ""},
	}
	for _, tc := range tests {
		if got := StripFormatting(tc.in); got != tc.want {
			t.Errorf("StripFormatting(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

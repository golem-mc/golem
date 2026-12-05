// The scenarios a probe runs once the world has loaded: SETUP commands, a
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func scenario(c *protocol.Conn) {
	if os.Getenv("SETUP") == "" && os.Getenv("FALL") == "" &&
		os.Getenv("EAT") == "" && os.Getenv("ENCHANT") == "" &&
		os.Getenv("SLEEP") == "" && os.Getenv("LID") == "" &&
		os.Getenv("PISTON") == "" && os.Getenv("ANVIL") == "" &&
		os.Getenv("BOUNCE") == "" {
		return
	}
	traceSurvivalPackets()
	defer func() { traceScenarioPacket = nil }()
	time.Sleep(1500 * time.Millisecond)
	setupCommands(c)
	if fall := os.Getenv("FALL"); fall != "" {
		time.Sleep(1000 * time.Millisecond)
		replayFall(c, fall)
	}
	if os.Getenv("BOUNCE") != "" {
		time.Sleep(1000 * time.Millisecond)
		replayBounce(c)
	}
	if os.Getenv("EAT") != "" {
		if delay, err := strconv.Atoi(os.Getenv("EAT_DELAY")); err == nil && delay > 0 {
			time.Sleep(time.Duration(delay) * time.Second)
		}
		time.Sleep(1000 * time.Millisecond)
		holdMeal(c)
	}
	if os.Getenv("ENCHANT") != "" {
		time.Sleep(1000 * time.Millisecond)
		enchantScenario(c)
	}
	if os.Getenv("SLEEP") != "" {
		time.Sleep(1000 * time.Millisecond)
		sleepScenario(c)
	}
	if os.Getenv("LID") != "" {
		time.Sleep(1000 * time.Millisecond)
		lidScenario(c)
	}
	if os.Getenv("PISTON") != "" {
		time.Sleep(1000 * time.Millisecond)
		pistonScenario(c)
	}
	if os.Getenv("ANVIL") != "" {
		time.Sleep(1000 * time.Millisecond)
		anvilScenario(c)
	}
}

func setupCommands(c *protocol.Conn) {
	spec := os.Getenv("SETUP")
	if spec == "" {
		return
	}
	for command := range strings.SplitSeq(spec, "|") {
		command = strings.TrimSpace(command)
		if command == "" {
			continue
		}
		scenarioCommand(c, command)
		time.Sleep(700 * time.Millisecond)
	}
}

func scenarioCommand(c *protocol.Conn, command string) {
	var b protocol.Buffer
	b.PutString(command)
	if err := c.WritePacket(protocol.IDPlayChatCommand, b.Bytes()); err != nil {
		fmt.Printf("PLAY scenario stopped: %v\n", err)
		return
	}
	fmt.Printf("PLAY scenario command %q\n", command)
}

func movePacket(c *protocol.Conn, x, y, z float64, onGround bool) {
	var b protocol.Buffer
	b.PutF64(x)
	b.PutF64(y)
	b.PutF64(z)
	b.PutF32(0)
	b.PutF32(0)
	var flags uint8
	if onGround {
		flags = 0x01
	}
	b.PutU8(flags)
	must(c.WritePacket(protocol.IDPlayPositionAndRotation, b.Bytes()))
}

func statusPacket(c *protocol.Conn, onGround bool) {
	var flags uint8
	if onGround {
		flags = 0x01
	}
	must(c.WritePacket(protocol.IDPlayMovementFlags, []byte{flags}))
}

type bounceStep struct {
	y        float64
	onGround bool
	status   bool
}

func bounceApproach(y, last float64, n int) []bounceStep {
	steps := make([]bounceStep, n)
	for i := n - 1; i >= 0; i-- {
		y += last
		last = last/0.98 - 0.08
		steps[i] = bounceStep{y: y}
	}
	return steps
}

func replayBounce(c *protocol.Conn) {
	const tick = 50 * time.Millisecond
	sequences := []struct {
		name  string
		steps []bounceStep
	}{
		{"A", append(bounceApproach(-59.110, 0.83, 5), []bounceStep{{-59.110, false, false}, {-60.000, true, false}, {-58.909, false, false}}...)},
		{"B", append(bounceApproach(-59.170, 0.6957, 5), []bounceStep{{-59.170, false, false}, {-59.930, false, false}, {0, true, true}, {-59.593, false, false}}...)},
	}
	scenarioCommand(c, "scoreboard objectives add jj minecraft.custom:minecraft.jump")
	scenarioCommand(c, "gamemode survival")
	scenarioCommand(c, "fill -3 -62 -3 3 -62 3 stone")
	scenarioCommand(c, "setblock 0 -61 0 slime_block")
	time.Sleep(700 * time.Millisecond)
	for _, seq := range sequences {
		scenarioCommand(c, "scoreboard players set @s jj 0")
		start := seq.steps[0].y
		teleportTo(c, 0.5, start, 0.5)
		for range 2 {
			movePacket(c, 0.5, start, 0.5, true)
			must(c.WritePacket(protocol.IDPlayClientTickEnd, nil))
			time.Sleep(400 * time.Millisecond)
		}
		for _, st := range seq.steps {
			if st.status {
				statusPacket(c, st.onGround)
			} else {
				movePacket(c, 0.5, st.y, 0.5, st.onGround)
			}
			must(c.WritePacket(protocol.IDPlayClientTickEnd, nil))
			if st.status {
				time.Sleep(3 * time.Millisecond)
				continue
			}
			time.Sleep(tick)
		}
		time.Sleep(300 * time.Millisecond)
		fmt.Printf("PLAY scenario bounce sequence %s sent\n", seq.name)
		scenarioCommand(c, "scoreboard players get @s jj")
		time.Sleep(500 * time.Millisecond)
	}
}

func settleStep(c *protocol.Conn, x, y, z float64) {
	movePacket(c, x, y, z, true)
	time.Sleep(400 * time.Millisecond)
	movePacket(c, x, y, z, true)
	time.Sleep(400 * time.Millisecond)
}

func teleportTo(c *protocol.Conn, x, y, z float64) {
	scenarioCommand(c, teleportCommand(x, y, z))
	time.Sleep(700 * time.Millisecond)
}

func teleportCommand(x, y, z float64) string {
	return "tp " + strconv.FormatFloat(x, 'f', 2, 64) + " " +
		strconv.FormatFloat(y, 'f', 2, 64) + " " +
		strconv.FormatFloat(z, 'f', 2, 64)
}

func fallStep(v float64) float64 {
	return (v - 0.08) * 0.98
}

func replayFall(c *protocol.Conn, name string) {
	const tick = 50 * time.Millisecond
	edgeX := 68.5
	switch name {
	case "sprint2":
		teleportTo(c, 66.5, 200, 66.5)
		settleStep(c, 66.5, 200, 66.5)
		replayJump(c, edgeX, 200, 66.5, 198, 0.30, tick)
	case "jump4":
		teleportTo(c, 66.5, 200, 82.5)
		settleStep(c, 66.5, 200, 82.5)
		replayJump(c, edgeX, 200, 82.5, 196, 0.30, tick)
	case "drop2":
		teleportTo(c, 66.5, 200, 66.5)
		settleStep(c, 66.5, 200, 66.5)
		replayWalkOff(c, edgeX, 200, 66.5, 198, 0.28, tick)
	case "fall4":
		teleportTo(c, 66.5, 200, 82.5)
		settleStep(c, 66.5, 200, 82.5)
		replayWalkOff(c, edgeX, 200, 82.5, 196, 0.28, tick)
	case "fall6":
		teleportTo(c, 66.5, 200, 114.5)
		settleStep(c, 66.5, 200, 114.5)
		replayWalkOff(c, edgeX, 200, 114.5, 194, 0.28, tick)
	case "water4":
		teleportTo(c, 66.5, 200, 146.5)
		settleStep(c, 66.5, 200, 146.5)
		replayWalkOff(c, edgeX, 200, 146.5, 195, 0.28, tick)
	case "bump":
		teleportTo(c, 66.5, 200, 98.5)
		settleStep(c, 66.5, 200, 98.5)
		replayBump(c, 66.5, 200, 98.5, 202.0, tick)
	default:
		fmt.Printf("PLAY scenario: unknown fall %q\n", name)
		return
	}
	fmt.Printf("PLAY scenario fall %q done\n", name)
}

func replayJump(c *protocol.Conn, edgeX, floorY, z, landY, pace float64, tick time.Duration) {
	x, y := edgeX, floorY
	vy := 0.42
	for range 60 {
		x += pace
		y += vy
		vy = fallStep(vy)
		if y <= landY {
			movePacket(c, x, landY, z, true)
			fmt.Printf("PLAY scenario landed y=%.4f x=%.4f\n", landY, x)
			return
		}
		movePacket(c, x, y, z, false)
		time.Sleep(tick)
	}
	fmt.Printf("PLAY scenario: the jump never landed\n")
}

func replayWalkOff(c *protocol.Conn, edgeX, floorY, z, landY, pace float64, tick time.Duration) {
	x, y := edgeX-1.2, floorY
	for range 8 {
		x += pace
		movePacket(c, x, y, z, true)
		time.Sleep(tick)
	}
	vy := 0.0
	for range 60 {
		x += pace
		vy = fallStep(vy)
		y -= -vy
		if y <= landY {
			movePacket(c, x, landY, z, true)
			fmt.Printf("PLAY scenario landed y=%.4f x=%.4f\n", landY, x)
			return
		}
		movePacket(c, x, y, z, false)
		time.Sleep(tick)
	}
	fmt.Printf("PLAY scenario: the walk-off never landed\n")
}

func replayBump(c *protocol.Conn, x, floorY, z, ceilY float64, tick time.Duration) {
	y := floorY
	vy := 0.42
	headroom := ceilY - 1.8
	for i := range 30 {
		y += vy
		if y+1.8 > ceilY {
			y = headroom
			vy = 0
		} else {
			vy = fallStep(vy)
		}
		if i > 2 && y <= floorY {
			movePacket(c, x, floorY, z, true)
			fmt.Printf("PLAY scenario landed y=%.4f\n", floorY)
			return
		}
		movePacket(c, x, y, z, false)
		time.Sleep(tick)
	}
	fmt.Printf("PLAY scenario: the bump never landed\n")
}

func holdMeal(c *protocol.Conn) {
	const meal = 2000 * time.Millisecond
	if os.Getenv("EAT") == "release" {
		useItem(c)
		time.Sleep(600 * time.Millisecond)
		releaseUse(c)
		time.Sleep(1200 * time.Millisecond)
		fmt.Printf("PLAY scenario eat released\n")
		return
	}
	meals := 3
	if v, err := strconv.Atoi(os.Getenv("EAT_MEALS")); err == nil && v > 0 {
		meals = v
	}
	for i := 0; i < meals; i++ {
		useItem(c)
		time.Sleep(meal)
	}
	fmt.Printf("PLAY scenario eat done\n")
}

func useItem(c *protocol.Conn) {
	var b protocol.Buffer
	b.PutVarInt(protocol.HandMain)
	b.PutVarInt(1)
	b.PutF32(0)
	b.PutF32(0)
	if err := c.WritePacket(protocol.IDPlayUseItem, b.Bytes()); err != nil {
		fmt.Printf("PLAY scenario stopped: %v\n", err)
		return
	}
	fmt.Printf("PLAY scenario use-item\n")
}

func releaseUse(c *protocol.Conn) {
	var b protocol.Buffer
	b.PutVarInt(protocol.PlayerActionReleaseUseItem)
	b.PutPosition(0, 0, 0)
	b.PutI8(0)
	b.PutVarInt(0)
	if err := c.WritePacket(protocol.IDPlayPlayerAction, b.Bytes()); err != nil {
		fmt.Printf("PLAY scenario stopped: %v\n", err)
		return
	}
	fmt.Printf("PLAY scenario release-use\n")
}

func sleepScenario(c *protocol.Conn) {
	var x, y, z int32
	if n, err := fmt.Sscanf(os.Getenv("SLEEP"), "%d %d %d", &x, &y, &z); err != nil || n != 3 {
		fmt.Printf("PLAY scenario stopped: SLEEP=%q is not a head position\n", os.Getenv("SLEEP"))
		return
	}
	teleportTo(c, float64(x)+1.5, float64(y), float64(z)-0.5)
	settleStep(c, float64(x)+1.5, float64(y), float64(z)-0.5)
	useItemOnBlock(c, x, y, z, 1)
	hold := 2500 * time.Millisecond
	if v, err := strconv.Atoi(os.Getenv("SLEEP_HOLD")); err == nil && v > 0 {
		hold = time.Duration(v) * time.Second
	}
	time.Sleep(hold)
	if os.Getenv("SLEEP_LEAVE") != "no" {
		leaveBed(c)
		time.Sleep(1200 * time.Millisecond)
	}
	fmt.Printf("PLAY scenario sleep done\n")
}

func leaveBed(c *protocol.Conn) {
	var b protocol.Buffer
	b.PutVarInt(0)
	b.PutVarInt(protocol.PlayerCommandLeaveBed)
	b.PutVarInt(0)
	if err := c.WritePacket(protocol.IDPlayPlayerCommand, b.Bytes()); err != nil {
		fmt.Printf("PLAY scenario stopped: %v\n", err)
		return
	}
	fmt.Printf("PLAY scenario leave-bed\n")
}

var eatSoundNames = []string{"minecraft:entity.generic.eat", "minecraft:entity.player.burp",
	"minecraft:block.enchantment_table.use"}

var soundIDs = func() map[int32]string {
	byID := map[int32]string{}
	for _, name := range eatSoundNames {
		if id, ok := registry.SoundEventID(name); ok {
			byID[id] = name
		}
	}
	return byID
}()

var traceScenarioPacket func(id int32, data []byte)

func traceSurvivalPackets() {
	traceScenarioPacket = func(id int32, data []byte) {
		switch id {
		case protocol.IDPlaySetHealth:
			r := protocol.NewReader(data)
			health, food, saturation := r.ReadF32(), r.ReadVarInt(), r.ReadF32()
			fmt.Printf("PLAY set-health health=%.2f food=%d saturation=%.2f\n", health, food, saturation)
		case protocol.IDPlayContainerSlot:
			r := protocol.NewReader(data)
			window, state := r.ReadVarInt(), r.ReadVarInt()
			slot := r.ReadI16()
			stack, ok := r.ReadSlot()
			count := int32(0)
			if ok {
				count = stack.Count
			}
			clickState.Store(state)
			fmt.Printf("PLAY container-slot window=%d state=%d slot=%d count=%d\n", window, state, slot, count)
		case protocol.IDPlayContainerContent:
			r := protocol.NewReader(data)
			window, state := r.ReadVarInt(), r.ReadVarInt()
			clickState.Store(state)
			n := r.ReadVarInt()
			var counts []int32
			for range n {
				if stack, ok := r.ReadSlot(); ok {
					counts = append(counts, stack.Count)
				} else {
					break
				}
			}
			fmt.Printf("PLAY container-content window=%d state=%d slots=%d counts=%v\n", window, state, n, counts)
		case protocol.IDPlayContainerProperty:
			r := protocol.NewReader(data)
			window, property, value := r.ReadVarInt(), r.ReadI16(), r.ReadI16()
			fmt.Printf("PLAY container-property window=%d property=%d value=%d\n", window, property, value)
		case protocol.IDPlayOpenScreen:
			r := protocol.NewReader(data)
			window, menu := r.ReadVarInt(), r.ReadVarInt()
			openWindow.Store(window)
			fmt.Printf("PLAY open-screen window=%d menu=%d\n", window, menu)
		case protocol.IDPlayEntityEvent:
			r := protocol.NewReader(data)
			fmt.Printf("PLAY entity-event entity=%d status=%d\n", r.ReadI32(), r.ReadU8())
		case protocol.IDPlaySoundEffect:
			r := protocol.NewReader(data)
			soundID := r.ReadVarInt()
			category := r.ReadVarInt()
			x, y, z := r.ReadI32(), r.ReadI32(), r.ReadI32()
			volume, pitch := r.ReadF32(), r.ReadF32()
			sound := ""
			if soundID != 0 {
				sound = soundIDs[soundID-1]
			}
			fmt.Printf("PLAY sound-effect sound=%q id=%d category=%d pos=(%.2f %.2f %.2f) volume=%.2f pitch=%.3f\n",
				sound, soundID-1, category, float64(x)/8, float64(y)/8, float64(z)/8, volume, pitch)
		case protocol.IDPlayEntityMetadata:
			if entityID := protocol.NewReader(data).ReadVarInt(); entityID == selfEntityID {
				fmt.Printf("PLAY self-metadata %x\n", data)
			}
		case protocol.IDPlaySystemChat:
			fmt.Printf("PLAY system-chat %x\n", data)
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			fmt.Printf("PLAY block-update (%d %d %d) state=%d\n", x, y, z, r.ReadVarInt())
		case protocol.IDPlaySectionBlocks:
			fmt.Printf("PLAY section-blocks %x\n", data)
		case protocol.IDPlayEntityAnimation:
			r := protocol.NewReader(data)
			fmt.Printf("PLAY animation entity=%d animation=%d\n", r.ReadVarInt(), r.ReadU8())
		case protocol.IDPlayUpdateTime:
			r := protocol.NewReader(data)
			age := r.ReadI64()
			r.ReadVarInt()
			r.ReadVarInt()
			fmt.Printf("PLAY update-time age=%d time=%d\n", age, r.ReadVarLong())
		case protocol.IDPlayRespawn, protocol.IDPlayCombatDeath, protocol.IDPlaySyncPosition:
			fmt.Printf("PLAY packet 0x%02X (%d bytes)\n", id, len(data))
		}
	}
}

var clickState atomic.Int32

var openWindow atomic.Int32

func enchantScenario(c *protocol.Conn) {
	teleportTo(c, 66.5, 200, 96.5)
	settleStep(c, 66.5, 200, 96.5)

	var commands []string
	if os.Getenv("ENCHANT_SETBLOCK") != "" {
		for _, mid := range [][3]int32{
			{-1, 0, -1}, {0, 0, -1}, {1, 0, -1}, {-1, 0, 0}, {1, 0, 0},
			{-1, 0, 1}, {0, 0, 1}, {1, 0, 1},
			{-1, 1, -1}, {0, 1, -1}, {1, 1, -1}, {-1, 1, 0}, {1, 1, 0},
			{-1, 1, 1}, {0, 1, 1}, {1, 1, 1},
		} {
			commands = append(commands,
				fmt.Sprintf("setblock %d %d %d minecraft:air", 66+mid[0], 200+mid[1], 100+mid[2]))
		}
		commands = append(commands, "setblock 66 200 100 minecraft:enchanting_table")
		if os.Getenv("ENCHANT_SHELVES") != "0" {
			for _, off := range shelfOffsets {
				commands = append(commands,
					fmt.Sprintf("setblock %d %d %d minecraft:bookshelf", 66+off[0], 200+off[1], 100+off[2]))
			}
		}
	} else {
		commands = append(commands,
			"fill 62 200 96 70 205 104 air",
			"setblock 66 200 100 minecraft:enchanting_table",
		)
		if os.Getenv("ENCHANT_SHELVES") != "0" {
			commands = append(commands,
				"fill 64 200 98 68 201 98 minecraft:bookshelf",
				"fill 64 200 102 68 201 102 minecraft:bookshelf",
				"fill 64 200 99 64 201 101 minecraft:bookshelf",
				"fill 68 200 99 68 201 101 minecraft:bookshelf",
			)
		}
	}
	commands = append(commands,
		"xp add @s 40 levels",
		"clear @s",
		"give @s minecraft:"+itemOr("diamond_sword")+" 1",
		"give @s minecraft:lapis_lazuli 16",
	)
	for _, command := range commands {
		scenarioCommand(c, command)
		time.Sleep(400 * time.Millisecond)
	}

	useItemOnBlock(c, 66, 200, 100, 2)
	time.Sleep(1200 * time.Millisecond)

	clickContainer(c, 29, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 0, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 30, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 1, 0, 0)
	time.Sleep(800 * time.Millisecond)

	for one := range strings.SplitSeq(buttonsOr("0"), ",") {
		button, err := strconv.Atoi(strings.TrimSpace(one))
		if err != nil {
			fmt.Printf("PLAY enchant: bad button %q\n", one)
			continue
		}
		sendContainerButton(c, int32(button))
		time.Sleep(800 * time.Millisecond)
	}

	scenarioCommand(c, "setblock 66 200 100 minecraft:air")
	scenarioCommand(c, "setblock 66 201 100 minecraft:air")
	time.Sleep(1500 * time.Millisecond)
	fmt.Printf("PLAY scenario enchant done\n")
}

var shelfOffsets = func() [][3]int32 {
	var offsets [][3]int32
	for dy := int32(0); dy <= 1; dy++ {
		for dx := int32(-2); dx <= 2; dx++ {
			for dz := int32(-2); dz <= 2; dz++ {
				if dx*dx != 4 && dz*dz != 4 {
					continue
				}
				offsets = append(offsets, [3]int32{dx, dy, dz})
			}
		}
	}
	return offsets
}()

func itemOr(fallback string) string {
	if item := strings.TrimSpace(os.Getenv("ENCHANT_ITEM")); item != "" {
		return item
	}
	return fallback
}

func buttonsOr(fallback string) string {
	if buttons := os.Getenv("ENCHANT_BUTTONS"); buttons != "" {
		return buttons
	}
	return fallback
}

func useItemOnBlock(c *protocol.Conn, x, y, z int32, face int32) {
	var b protocol.Buffer
	b.PutVarInt(protocol.HandMain)
	b.PutPosition(x, y, z)
	b.PutVarInt(face)
	b.PutF32(0.5)
	b.PutF32(0.5)
	b.PutF32(0.5)
	b.PutBool(false)
	b.PutBool(false)
	b.PutVarInt(1)
	must(c.WritePacket(protocol.IDPlayUseItemOn, b.Bytes()))
	fmt.Printf("PLAY scenario use-item-on (%d %d %d) face=%d\n", x, y, z, face)
}

func clickContainer(c *protocol.Conn, slot int32, button int8, mode int32) {
	var b protocol.Buffer
	b.PutVarInt(openWindow.Load())
	b.PutVarInt(clickState.Load())
	b.PutI16(int16(slot))
	b.PutI8(button)
	b.PutVarInt(mode)
	b.PutVarInt(0)
	b.PutU8(0)
	must(c.WritePacket(protocol.IDPlayClickContainer, b.Bytes()))
	fmt.Printf("PLAY scenario click slot=%d button=%d mode=%d state=%d\n",
		slot, button, mode, clickState.Load())
}

func sendContainerButton(c *protocol.Conn, button int32) {
	var b protocol.Buffer
	b.PutVarInt(openWindow.Load())
	b.PutVarInt(button)
	must(c.WritePacket(protocol.IDPlayContainerButtonClickIn, b.Bytes()))
	fmt.Printf("PLAY scenario container-button window=%d button=%d\n", openWindow.Load(), button)
}

func lidScenario(c *protocol.Conn) {
	kind := strings.TrimSpace(os.Getenv("LID"))
	if kind == "" {
		fmt.Printf("PLAY scenario stopped: LID names no block\n")
		return
	}
	prev := traceScenarioPacket
	traceScenarioPacket = func(id int32, data []byte) {
		if id == protocol.IDPlayBlockAction {
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			fmt.Printf("PLAY block-action (%d %d %d) action=%d param=%d block=%d at=%dms\n",
				x, y, z, r.ReadU8(), r.ReadU8(), r.ReadVarInt(), time.Since(timing.start).Milliseconds())
			return
		}
		if prev != nil {
			prev(id, data)
		}
	}
	defer func() { traceScenarioPacket = prev }()

	teleportTo(c, 66.5, 200, 96.5)
	settleStep(c, 66.5, 200, 96.5)
	for _, command := range []string{
		"fill 62 200 96 70 205 104 air",
		"setblock 66 200 100 minecraft:" + kind,
	} {
		scenarioCommand(c, command)
		time.Sleep(500 * time.Millisecond)
	}

	for range 2 {
		useItemOnBlock(c, 66, 200, 100, 2)
		time.Sleep(1500 * time.Millisecond)
		var b protocol.Buffer
		b.PutVarInt(openWindow.Load())
		must(c.WritePacket(protocol.IDPlayCloseContainerIn, b.Bytes()))
		fmt.Printf("PLAY scenario close window=%d\n", openWindow.Load())
		time.Sleep(1500 * time.Millisecond)
	}

	scenarioCommand(c, "setblock 66 200 100 minecraft:air")
	time.Sleep(1200 * time.Millisecond)
	fmt.Printf("PLAY scenario lid done\n")
}

func pistonStepScenario(c *protocol.Conn) {
	for _, command := range []string{
		"tick unfreeze", "forceload add 60 90 72 110",
		"fill 63 199 97 69 199 103 minecraft:stone",
		"tp 66.5 200 103.5",
		"fill 63 200 97 69 205 103 minecraft:air",
		"setblock 66 200 100 minecraft:sticky_piston[facing=east]",
		"setblock 67 200 100 minecraft:stone",
		"setblock 68 200 100 minecraft:oak_log",
		"tick freeze", "setblock 66 200 101 minecraft:redstone_block",
		"tick step 1", "tick step 1", "tick step 1", "tick unfreeze",
	} {
		fmt.Printf("PLAY step-command %s\n", command)
		scenarioCommand(c, command)
		time.Sleep(400 * time.Millisecond)
	}
}

func pistonScenario(c *protocol.Conn) {
	prev := traceScenarioPacket
	traceScenarioPacket = func(id int32, data []byte) {
		switch id {
		case protocol.IDPlayBlockAction:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			fmt.Printf("PLAY block-action (%d %d %d) action=%d param=%d block=%d at=%dms\n",
				x, y, z, r.ReadU8(), r.ReadU8(), r.ReadVarInt(), time.Since(timing.start).Milliseconds())
			return
		case protocol.IDPlayTickingStep:
			fmt.Printf("PLAY trace ticking-step steps=%d at=%dms\n", protocol.NewReader(data).ReadVarInt(), time.Since(timing.start).Milliseconds())
			return
		case protocol.IDPlayTickingState:
			r := protocol.NewReader(data)
			fmt.Printf("PLAY trace ticking-state rate=%.1f frozen=%v\n", r.ReadF32(), r.ReadBool())
			return
		case protocol.IDPlayBlockEntityData:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			fmt.Printf("PLAY block-entity-data (%d %d %d) type=%d nbt=%s\n",
				x, y, z, r.ReadVarInt(), readNBT(r))
			return
		case protocol.IDPlaySectionBlocks:
			r := protocol.NewReader(data)
			packed := r.ReadI64()
			chunkX, chunkZ := int32(packed>>42)&0x3FFFFF, int32(packed>>20)&0x3FFFFF
			sectionY := int32(packed & 0xFFFFF)
			for range r.ReadVarInt() {
				entry := r.ReadVarLong()
				state, cell := uint16(entry>>12), entry&0xFFF
				fmt.Printf("PLAY batch-block (%d %d %d) state=%d %s\n",
					chunkX*16+int32(cell>>8), sectionY*16+int32(cell&0xF),
					chunkZ*16+int32(cell>>4&0xF), state, stateNameOf(state))
			}
			fmt.Printf("PLAY batch-block leftover=%d err=%v\n", r.Remaining(), r.Err())
			return
		case protocol.IDPlayBlockUpdate:
			r := protocol.NewReader(data)
			x, y, z := r.ReadPosition()
			state := r.ReadVarInt()
			fmt.Printf("PLAY block-update (%d %d %d) state=%d %s\n", x, y, z, state, stateNameOf(uint16(state)))
			return
		}
		if prev != nil {
			prev(id, data)
		}
	}
	defer func() { traceScenarioPacket = prev }()

	if os.Getenv("PISTON") == "step" {
		pistonStepScenario(c)
		return
	}
	teleportTo(c, 66.5, 200, 103.5)
	settleStep(c, 66.5, 200, 103.5)
	stopBeating := make(chan struct{})
	defer close(stopBeating)
	go func() {
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopBeating:
				return
			case <-tick.C:
				movePacket(c, 66.5, 200, 103.5, true)
			}
		}
	}()
	for _, command := range []string{
		"fill 63 199 97 69 199 103 minecraft:stone",
		"fill 63 200 97 69 205 103 minecraft:air",
		"setblock 66 200 100 minecraft:sticky_piston[facing=east]",
		"setblock 67 200 100 minecraft:stone",
	} {
		scenarioCommand(c, command)
		time.Sleep(500 * time.Millisecond)
	}

	scenarioCommand(c, "setblock 66 200 101 minecraft:redstone_block")
	time.Sleep(1500 * time.Millisecond)

	scenarioCommand(c, "setblock 66 200 101 minecraft:air")
	time.Sleep(1500 * time.Millisecond)

	if os.Getenv("PISTON") == "door" {
		scenarioCommand(c, "fill 63 200 97 69 205 103 minecraft:air")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 63 200 100 minecraft:sticky_piston[facing=east]")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 69 200 100 minecraft:sticky_piston[facing=west]")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 64 200 100 minecraft:stone")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 65 200 100 minecraft:stone")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 63 200 99 minecraft:redstone_block")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 69 200 99 minecraft:redstone_block")
		time.Sleep(1500 * time.Millisecond)
		scenarioCommand(c, "setblock 63 200 99 minecraft:air")
		time.Sleep(700 * time.Millisecond)
		scenarioCommand(c, "setblock 69 200 99 minecraft:air")
		time.Sleep(1500 * time.Millisecond)
	}
	fmt.Printf("PLAY scenario piston done\n")
}

func stateNameOf(state uint16) string {
	name, raw, ok := registry.BlockStateName(state)
	if !ok {
		return "<unknown>"
	}
	return name + "[" + raw + "]"
}

func anvilScenario(c *protocol.Conn) {
	teleportTo(c, 66.5, 200, 96.5)
	settleStep(c, 66.5, 200, 96.5)

	mode := "survival"
	if os.Getenv("ANVIL_CREATIVE") != "" {
		mode = "creative"
	}
	commands := []string{
		"fill 62 199 96 70 199 104 minecraft:stone",
		"fill 62 200 96 70 205 104 air",
		"setblock 66 200 100 minecraft:anvil",
		"gamemode " + mode,
		"xp add @s 40 levels",
		"clear @s",
		"give @s minecraft:" + giveOr("ANVIL_GIVE1", "diamond_sword[minecraft:damage=100] 1"),
		"give @s minecraft:" + giveOr("ANVIL_GIVE2", "diamond 2"),
	}
	for _, command := range commands {
		scenarioCommand(c, command)
		time.Sleep(400 * time.Millisecond)
	}

	useItemOnBlock(c, 66, 200, 100, 2)
	time.Sleep(1200 * time.Millisecond)

	clickContainer(c, 30, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 0, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 31, 0, 0)
	time.Sleep(600 * time.Millisecond)
	clickContainer(c, 1, 0, 0)
	time.Sleep(800 * time.Millisecond)

	if rename := os.Getenv("ANVIL_RENAME"); rename != "" {
		sendRenameItem(c, strings.ReplaceAll(rename, "%20", " "))
		time.Sleep(800 * time.Millisecond)
	}

	if os.Getenv("ANVIL_NOTAKE") == "" {
		if os.Getenv("ANVIL_SHIFT") != "" {
			clickContainer(c, 2, 0, 2)
		} else {
			clickContainer(c, 2, 0, 0)
		}
		time.Sleep(1500 * time.Millisecond)
		if os.Getenv("ANVIL_XPCHECK") != "" {
			scenarioCommand(c, "xp add @s 1 levels")
			time.Sleep(800 * time.Millisecond)
		}
	}

	scenarioCommand(c, "setblock 66 200 100 minecraft:air")
	scenarioCommand(c, "setblock 66 201 100 minecraft:air")
	scenarioCommand(c, "tp @s 0.5 -60.0 0.5")
	scenarioCommand(c, "fill 62 199 96 70 199 104 air")
	time.Sleep(1500 * time.Millisecond)
	fmt.Printf("PLAY scenario anvil done\n")
}

func giveOr(name, fallback string) string {
	if give := strings.TrimSpace(os.Getenv(name)); give != "" {
		return give
	}
	return fallback
}

func sendRenameItem(c *protocol.Conn, text string) {
	var b protocol.Buffer
	b.PutString(text)
	must(c.WritePacket(protocol.IDPlayRenameItemIn, b.Bytes()))
	fmt.Printf("PLAY scenario rename-item %q\n", text)
}

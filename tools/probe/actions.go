package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

var selfEntityID int32

var position struct {
	sync.Mutex
	x, y, z float64
}

func walk(c *protocol.Conn) {
	chunks, err := strconv.Atoi(os.Getenv("WALK"))
	if err != nil || chunks <= 0 {
		return
	}

	const step = 4.0
	position.Lock()
	startX := position.x
	position.Unlock()

	var x float64
	for range chunks * 8 {
		time.Sleep(100 * time.Millisecond)

		position.Lock()
		position.x += step
		x = position.x
		y, z := position.y, position.z
		position.Unlock()

		var b protocol.Buffer
		b.PutF64(x)
		b.PutF64(y)
		b.PutF64(z)
		b.PutU8(0x01)
		if err := c.WritePacket(protocol.IDPlayPosition, b.Bytes()); err != nil {
			fmt.Printf("PLAY walk stopped: %v\n", err)
			return
		}
		if x-startX >= float64(chunks*16) {
			break
		}
	}
	fmt.Printf("PLAY walked %.0f blocks east, to x=%.1f\n", x-startX, x)
}

func clientInformation(b *protocol.Buffer, skinParts uint8) {
	b.PutString("en_GB")
	b.PutI8(int8(viewDistance()))
	b.PutVarInt(0)
	b.PutBool(true)
	b.PutU8(skinParts)
	b.PutVarInt(1)
	b.PutBool(false)
	b.PutBool(true)
	b.PutVarInt(0)
}

func viewDistance() int {
	if v := os.Getenv("VIEW_DISTANCE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 128 {
			return n
		}
	}
	return 4
}

func dumpedPackets() map[int32]bool {
	spec := os.Getenv("HEXDUMP")
	if spec == "" {
		return nil
	}

	ids := map[int32]bool{}
	for one := range strings.SplitSeq(spec, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(one), 0, 32)
		if err != nil {
			fmt.Printf("HEXDUMP %q: not a packet ID\n", one)
			continue
		}
		ids[int32(id)] = true
	}
	return ids
}

func sendGive(c *protocol.Conn) {
	spec := os.Getenv("GIVE")
	if spec == "" {
		return
	}

	for one := range strings.SplitSeq(spec, ",") {
		parts := strings.Split(one, ":")
		if len(parts) < 3 || len(parts)%2 == 0 {
			fmt.Printf("PLAY give %q: want slot:item:count[:enchant:level]...\n", one)
			continue
		}
		slot, errSlot := strconv.Atoi(parts[0])
		item, errItem := strconv.Atoi(parts[1])
		count, errCount := strconv.Atoi(parts[2])
		if errSlot != nil || errItem != nil || errCount != nil {
			fmt.Printf("PLAY give %q: want three numbers\n", one)
			continue
		}
		stack := protocol.ItemStack{ItemID: int32(item), Count: int32(count)}
		if len(parts) > 3 {
			enchantments, err := giveEnchantments(parts[3:])
			if err != nil {
				fmt.Printf("PLAY give %q: %v\n", one, err)
				continue
			}
			stack.Enchantments = enchantments
		}

		var b protocol.Buffer
		b.PutI16(int16(slot))
		b.PutUntrustedSlot(stack)
		must(c.WritePacket(protocol.IDPlayCreativeSlot, b.Bytes()))
		fmt.Printf("PLAY gave slot=%d item=%d count=%d enchantments=%v\n", slot, item, count, stack.Enchantments)
	}
}

func giveEnchantments(pairs []string) (map[int32]int32, error) {
	enchantments := make(map[int32]int32, len(pairs)/2)
	for len(pairs) >= 2 {
		id, ok := registry.EnchantmentID("minecraft:" + pairs[0])
		if !ok {
			return nil, fmt.Errorf("unknown enchantment %q", pairs[0])
		}
		level, err := strconv.Atoi(pairs[1])
		if err != nil || level < 1 || level > 255 {
			return nil, fmt.Errorf("level %q is not between 1 and 255", pairs[1])
		}
		enchantments[id] = int32(level)
		pairs = pairs[2:]
	}
	return enchantments, nil
}

func sendUse(c *protocol.Conn) {
	if os.Getenv("USE") == "" {
		return
	}

	var b protocol.Buffer
	b.PutVarInt(protocol.HandMain)
	b.PutVarInt(1)
	b.PutF32(0)
	b.PutF32(0)
	must(c.WritePacket(protocol.IDPlayUseItem, b.Bytes()))
	fmt.Println("PLAY sent use-item")
}

func act(c *protocol.Conn) {
	if os.Getenv("ACT") == "" {
		return
	}

	steps := []struct {
		what   string
		id     int32
		fields func(*protocol.Buffer)
	}{
		{"punch", protocol.IDPlayPunch, func(*protocol.Buffer) {}},
		{"start sneaking", protocol.IDPlayPlayerInput, func(b *protocol.Buffer) {
			b.PutU8(protocol.InputSneak)
		}},
		{"stop sneaking", protocol.IDPlayPlayerInput, func(b *protocol.Buffer) {
			b.PutU8(0)
		}},
		{"start sprinting", protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
			b.PutVarInt(0)
			b.PutVarInt(protocol.PlayerCommandStartSprinting)
			b.PutVarInt(0)
		}},
		{"stop sprinting", protocol.IDPlayPlayerCommand, func(b *protocol.Buffer) {
			b.PutVarInt(0)
			b.PutVarInt(protocol.PlayerCommandStopSprinting)
			b.PutVarInt(0)
		}},
		{"hide the skin layers", protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
			clientInformation(b, 0x00)
		}},
		{"show the skin layers", protocol.IDPlayClientInformation, func(b *protocol.Buffer) {
			clientInformation(b, 0x7F)
		}},
	}

	for _, step := range steps {
		time.Sleep(500 * time.Millisecond)
		var b protocol.Buffer
		step.fields(&b)
		if err := c.WritePacket(step.id, b.Bytes()); err != nil {
			fmt.Printf("PLAY acting stopped: %v\n", err)
			return
		}
		fmt.Printf("PLAY sent %s\n", step.what)
	}
}

func subscribeDebugSamples(c *protocol.Conn) {
	if os.Getenv("DEBUG_SAMPLES") == "" {
		return
	}
	var b protocol.Buffer
	b.PutVarInt(1)
	b.PutVarInt(protocol.DebugSubscriptionTickTime)
	must(c.WritePacket(protocol.IDPlayDebugSubscriptionRequest, b.Bytes()))
	fmt.Println("PLAY sent debug subscription request")
}

func sendChat(c *protocol.Conn) {
	message := os.Getenv("CHAT")
	if message == "" {
		return
	}

	var b protocol.Buffer
	b.PutString(message)
	b.PutI64(time.Now().UnixMilli())
	b.PutI64(0)
	b.PutBool(false)
	b.PutVarInt(0)
	b.PutRaw([]byte{0, 0, 0})
	b.PutU8(1)

	must(c.WritePacket(protocol.IDPlayChatMessage, b.Bytes()))
	fmt.Printf("PLAY sent chat %q\n", message)
}

func sendCommand(c *protocol.Conn) {
	command := os.Getenv("COMMAND")
	if command == "" {
		return
	}
	if delay, err := strconv.Atoi(os.Getenv("COMMAND_DELAY")); err == nil && delay > 0 {
		time.Sleep(time.Duration(delay) * time.Second)
	}

	var b protocol.Buffer
	b.PutString(command)
	must(c.WritePacket(protocol.IDPlayChatCommand, b.Bytes()))
	fmt.Printf("PLAY sent command %q\n", command)

	second := os.Getenv("COMMAND2")
	if second == "" {
		return
	}
	if delay, err := strconv.Atoi(os.Getenv("COMMAND2_DELAY")); err == nil && delay > 0 {
		time.Sleep(time.Duration(delay) * time.Second)
	}
	b = protocol.Buffer{}
	b.PutString(second)
	must(c.WritePacket(protocol.IDPlayChatCommand, b.Bytes()))
	fmt.Printf("PLAY sent command2 %q\n", second)
}

func sendCommandSuggestion(c *protocol.Conn) {
	text := os.Getenv("SUGGEST")
	if text == "" {
		return
	}

	var b protocol.Buffer
	b.PutVarInt(1)
	b.PutString(text)
	must(c.WritePacket(protocol.IDPlayCommandSuggestion, b.Bytes()))
	fmt.Printf("PLAY sent command-suggestion %q\n", text)
}

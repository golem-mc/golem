package items

// The filled maps a vanilla world already holds: the pixels each map keeps
// under data/minecraft/maps/<id>.dat, sent as Map Item Data to the player
// carrying the map — the player file can bring one in hand — and to every
// player near an item frame holding one.

import (
	"bytes"
	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/servertest"
	"testing"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

// mapColours are the known colours of the test's saved map: one byte per
// pixel, none of them the zero a blank map's would be.
func mapColours() []byte {
	colours := make([]byte, servertest.MapSide*servertest.MapSide)
	for i := range colours {
		colours[i] = byte(i%255) + 1
	}
	return colours
}

// TestAHeldFilledMapShowsItsSavedData is the issue's first half: a world
// brought over from vanilla holds a map under data/minecraft/maps/0.dat, the
// player file hands the player the filled map pointing at it, and the join
// sends the map's own pixels — the scale and the locked flag and the full
// colour patch — instead of showing blank parchment.
func TestAHeldFilledMapShowsItsSavedData(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	const name = "Cartographer"
	colours := mapColours()
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 1, true, colours)
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, name), nbt.Compound{
		"Inventory": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
			nbt.Compound{
				"Slot":  nbt.Byte(0),
				"id":    nbt.String("minecraft:filled_map"),
				"count": nbt.Int(1),
				"components": nbt.Compound{
					"minecraft:map_id": nbt.Int(0),

					"minecraft:map_decorations": nbt.Compound{"+": nbt.Compound{"type": nbt.String("minecraft:monument"), "x": nbt.Double(64), "z": nbt.Double(64), "rotation": nbt.Float(180)}},
				},
			},
		}},
		"SelectedItemSlot": nbt.Int(0),
	})

	_, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login(name)
	c.Configure()
	slots, passed := c.JoinWindow(t)

	// The map itself must make it into the window: a stack whose file
	// carries a component the stack codec cannot read stays the file's
	// own, which is the blank parchment of the bug itself.
	held := slots[player.HotbarSlot]
	if held.ItemID != servertest.ItemID(t, "minecraft:filled_map") || held.Count != 1 {
		t.Fatalf("the held slot = %+v, want the file's filled map", held)
	}
	if id, ok := held.MapIDOf(); !ok || id != 0 {
		t.Errorf("the held map's id = %d, %v; want the file's map_id 0", id, ok)
	}

	// The map data rides within the join itself — the first tick after
	// the join puts the player in the world, while the chunk stream is
	// still loading — so whatever of it slipped past the window read is
	// still waiting behind it.
	if len(passed) == 0 {
		data, ok := servertest.ReadUntil(t, c, servertest.JoinTimeout, protocol.IDPlayMapData)
		if !ok {
			t.Fatalf("no map item data for the held map within %s", servertest.JoinTimeout)
		}
		passed = append(passed, data)
	}
	update := servertest.ParseMapData(t, passed[0])
	c.MarkLoaded()
	if update.Scale != 1 {
		t.Errorf("the map's scale = %d, want the file's 1", update.Scale)
	}
	if !update.Locked {
		t.Error("the map is unlocked, want the file's locked flag")
	}
	// The holder's own marker: the player starts at (0.5, 64, 0.5) facing
	// zero, 31.75 pixels west and north of the centre (64, 64) at scale 1;
	// the placement pins both to -63 and turns the marker to 0.
	if !update.HasIcons || len(update.Icons) != 2 {
		t.Fatalf("the map carries %d markers (present %v), want the target and holder",
			len(update.Icons), update.HasIcons)
	}
	if icon := update.Icons[0]; icon.TypeID != 9 || icon.X != 0 || icon.Y != 0 || icon.Rot != 8 {
		t.Fatalf("target marker %+v", icon)
	}
	if icon := update.Icons[1]; icon.TypeID != 0 || int8(icon.X) != -63 || int8(icon.Y) != -63 || int8(icon.Rot) != 0 {
		t.Errorf("the holder's marker = type %d at (%d, %d) rot %d, want the player marker at (-63, -63) rot 0",
			icon.TypeID, int8(icon.X), int8(icon.Y), int8(icon.Rot))
	}
	if update.Columns != servertest.MapSide || update.Rows != servertest.MapSide || update.X != 0 || update.Z != 0 {
		t.Errorf("the patch = %dx%d at (%d, %d), want the whole face 128x128 at (0, 0)",
			update.Columns, update.Rows, update.X, update.Z)
	}
	if !bytes.Equal(update.Colours, colours) {
		t.Errorf("the patch = %d bytes, want the file's %d, starting %v...",
			len(update.Colours), len(colours), colours[:8])
	}
}

// frameShowsMap hangs a map of the named item and map id 0 in a frame and
// checks the watcher beside it is sent the map's data.
func frameShowsMap(t *testing.T, item string) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	colours := mapColours()
	// Locked, so the copy the actor still holds in creative is not
	// redrawn under the pixels the watcher is sent.
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 2, true, colours)

	srv, connect := servertest.Start(t, cfg)
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)

	// The frame hangs on the wall's north face, the painting tests' own
	// spot, and the watcher hears all of it.
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	// The map goes into the frame from the actor's hand; the frame keeps
	// one of the stack, and the watcher — holding nothing — is sent the
	// map's pixels.
	mapStack := servertest.ItemStack(t, item, 1)
	mapStack.SetMapID(0)
	actor.SetCreativeSlot(player.HotbarSlot, mapStack)
	actor.UseOn(hung.EntityID)
	if got := servertest.FrameItemSlot(t, watcher, hung.EntityID); got.ItemID != mapStack.ItemID || got.Count != 1 {
		t.Fatalf("the frame holds %+v after the use, want the map it was handed", got)
	} else if id, ok := got.MapIDOf(); !ok || id != 0 {
		t.Fatalf("the framed map's id = %d, %v; want map_id 0", id, ok)
	}

	update := watcher.ExpectMapData(t, 0)
	if update.Scale != 2 {
		t.Errorf("the map's scale = %d, want the file's 2", update.Scale)
	}
	if !update.Locked {
		t.Error("the map is unlocked, want the file's locked flag")
	}
	// The frame marker: the frame hangs in the cell (4, 64, 4) facing
	// north, 15 pixels west and north of the centre (64, 64) at scale 2;
	// the placement pins both to -29 and turns the marker to 8.
	// The actor still carries the map, so its player marker rides along.
	var frames []servertest.MapIcon
	for _, icon := range update.Icons {
		if icon.TypeID == 1 {
			frames = append(frames, icon)
		}
	}
	if !update.HasIcons || len(frames) != 1 {
		t.Fatalf("the map carries %d frame markers (present %v), want the frame's own",
			len(frames), update.HasIcons)
	}
	if icon := frames[0]; icon.TypeID != 1 || int8(icon.X) != -29 || int8(icon.Y) != -29 || int8(icon.Rot) != 8 {
		t.Errorf("the frame's marker = type %d at (%d, %d) rot %d, want the frame marker at (-29, -29) rot 8",
			icon.TypeID, int8(icon.X), int8(icon.Y), int8(icon.Rot))
	}
	if update.Columns != servertest.MapSide || update.Rows != servertest.MapSide || update.X != 0 || update.Z != 0 {
		t.Errorf("the patch = %dx%d at (%d, %d), want the whole face 128x128 at (0, 0)",
			update.Columns, update.Rows, update.X, update.Z)
	}
	if !bytes.Equal(update.Colours, colours) {
		t.Errorf("the patch = %d bytes, want the file's %d, starting %v...",
			len(update.Colours), len(colours), colours[:8])
	}
}

// TestAHeldMapMarkerFollowsTheHolder is the tick half of the block: a map
// sent once keeps its marker on the move. The holder turns east and the
// marker is sent again, without the pixels, at its new pixel and direction.
// The map is locked, so only the marker moves: an unlocked one would also
// redraw the terrain under the holder into the same re-send.
func TestAHeldMapMarkerFollowsTheHolder(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	const name = "Cartographer"
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 1, true, mapColours())
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, name), nbt.Compound{
		"Inventory": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
			nbt.Compound{
				"Slot":  nbt.Byte(0),
				"id":    nbt.String("minecraft:filled_map"),
				"count": nbt.Int(1),
				"components": nbt.Compound{
					"minecraft:map_id": nbt.Int(0),
				},
			},
		}},
		"SelectedItemSlot": nbt.Int(0),
	})

	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login(name)
	c.Configure()
	_, passed := c.JoinWindow(t)
	if len(passed) == 0 {
		data, ok := servertest.ReadUntil(t, c, servertest.JoinTimeout, protocol.IDPlayMapData)
		if !ok {
			t.Fatalf("no first map item data within %s", servertest.JoinTimeout)
		}
		passed = append(passed, data)
	}
	first := servertest.ParseMapData(t, passed[0])
	c.MarkLoaded()
	if !first.HasIcons || len(first.Icons) != 1 || int8(first.Icons[0].Rot) != 0 {
		t.Fatalf("the first send's markers = %+v, want the holder's rot 0", first.Icons)
	}

	// Walk to the map's centre and turn east: the marker moves to the
	// centre pixel and points 90 degrees round, and the client orders the
	// marker list again with no colour patch behind it.
	c.MoveTo(64.5, 64, 64.5, 90, 0)
	update := c.AwaitMarkerAt(t, 0, func(icon servertest.MapIcon) bool {
		return icon.TypeID == 0 && int8(icon.X) == 1 && int8(icon.Y) == 1 && int8(icon.Rot) == 4
	})
	if update.Columns != 0 {
		t.Errorf("the update's patch = %d columns, want none", update.Columns)
	}

	// The holder stands still now, so the list is unchanged and no more
	// data is sent.
	servertest.ExpectNoPacket(t, srv, c, 40, protocol.IDPlayMapData)
}

// awaitMapColour reads until a colour patch for the id carries a pixel of the
// want colour index, answering the update; it is how a test waits for the
// terrain a sweep picked up rather than the stripes still loading around it.
func awaitMapColour(c *servertest.Client, t *testing.T, id int32, want byte) servertest.MapDataUpdate {
	t.Helper()
	for packetID, data := range c.Packets(servertest.ExpectTimeout) {
		if packetID != protocol.IDPlayMapData {
			continue
		}
		update := servertest.ParseMapData(t, data)
		if update.ID() != id {
			continue
		}
		for _, colour := range update.Colours {
			if colour>>2 == want {
				return update
			}
		}
	}
	t.Fatalf("no colour patch for map %d carried colour %d within %s", id, want, servertest.ExpectTimeout)
	return servertest.MapDataUpdate{}
}

// holdersOfMapZero starts a server where Cartographer and Bystander both
// carry locked map 0, Bystander also with the given extra inventory entries,
// and joins them in that order.
func holdersOfMapZero(t *testing.T, bystanderExtra ...nbt.Tag) (srv *server.Server, cartographer, bystander *servertest.Client) {
	t.Helper()
	return holdersOfMapZeroIn(t, world.DimensionName, bystanderExtra...)
}

// holdersOfMapZeroIn is holdersOfMapZero with Cartographer standing in the
// given dimension.
func holdersOfMapZeroIn(t *testing.T, cartographerDimension string, bystanderExtra ...nbt.Tag) (srv *server.Server, cartographer, bystander *servertest.Client) {
	t.Helper()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 1, true, mapColours())
	mapStack := nbt.Compound{
		"Slot":  nbt.Byte(0),
		"id":    nbt.String("minecraft:filled_map"),
		"count": nbt.Int(1),
		"components": nbt.Compound{
			"minecraft:map_id": nbt.Int(0),
		},
	}
	dimensions := map[string]string{"Cartographer": cartographerDimension, "Bystander": world.DimensionName}
	for name, extra := range map[string][]nbt.Tag{"Cartographer": nil, "Bystander": bystanderExtra} {
		items := append([]nbt.Tag{mapStack}, extra...)
		servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, name), nbt.Compound{
			"Inventory":        nbt.List{Elem: nbt.TypeCompound, Items: items},
			"SelectedItemSlot": nbt.Int(0),
			"Dimension":        nbt.String(dimensions[name]),
		})
	}
	var connect func() *servertest.Client
	srv, connect = servertest.Start(t, cfg)
	join := func(name string) *servertest.Client {
		c := connect()
		c.Login(name)
		c.Configure()
		if _, passed := c.JoinWindow(t); len(passed) == 0 {
			if _, ok := servertest.ReadUntil(t, c, servertest.JoinTimeout, protocol.IDPlayMapData); !ok {
				t.Fatalf("%s: no first map item data within %s", name, servertest.JoinTimeout)
			}
		}
		c.MarkLoaded()
		return c
	}
	cartographer = join("Cartographer")
	bystander = join("Bystander")
	// A step re-sends the marker lists, so the join's own packets, which
	// the helper consumed, do not hide the result.
	bystander.MoveTo(5.5, 64, 5.5, 0, 0)
	return srv, cartographer, bystander
}

// playerMarkers is how many player markers an update's list carries.
func playerMarkers(update servertest.MapDataUpdate) int {
	n := 0
	for _, icon := range update.Icons {
		if icon.TypeID == 0 {
			n++
		}
	}
	return n
}

// TestAFrameViewerSeesTheMapsHolders checks a player who sees the map only
// in an item frame is sent the markers of the players carrying it.
// vanilla: ServerEntity.sendChanges
func TestAFrameViewerSeesTheMapsHolders(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 2, true, mapColours())
	srv, connect := servertest.Start(t, cfg)
	actor, watcher, _ := servertest.PaintingWatchers(t, connect)
	servertest.BuildPaintingWall(srv, 4, 64, 65, 5, 5)
	actor.SetCreativeSlot(player.HotbarSlot, protocol.ItemStack{
		ItemID: servertest.FrameItemID(t, "minecraft:item_frame"), Count: 1})
	actor.MoveToGround(4.5, 64, 3.5, true)
	actor.Settle()
	actor.PlaceBlock(4, 64, 5, protocol.FaceNorth)
	hung := watcher.ExpectFrameSpawn(t, protocol.EntityTypeItemFrame, servertest.WallFrameX, servertest.WallFrameY, servertest.WallFrameZ, 180, 0, protocol.FaceNorth)
	actor.ExpectBlockAck()
	actor.ExpectUseEchoes(4, 64, 5, protocol.FaceNorth)

	mapStack := servertest.ItemStack(t, "minecraft:filled_map", 1)
	mapStack.SetMapID(0)
	actor.SetCreativeSlot(player.HotbarSlot, mapStack)
	actor.UseOn(hung.EntityID)
	for packetID, data := range watcher.Packets(servertest.ExpectTimeout) {
		if packetID == protocol.IDPlayMapData {
			if u := servertest.ParseMapData(t, data); u.ID() == 0 && playerMarkers(u) == 1 {
				return
			}
		}
	}
	t.Error("the frame viewer never saw the holder's marker")
}

// awaitBannerMarkers reads map 0's updates until one carries a marker list
// whose red banner markers number want.
func awaitBannerMarkers(t *testing.T, c *servertest.Client, want int) []servertest.MapIcon {
	t.Helper()
	const redBanner = 24
	for id, data := range c.Packets(servertest.ExpectTimeout) {
		if id != protocol.IDPlayMapData {
			continue
		}
		update := servertest.ParseMapData(t, data)
		if !update.HasIcons {
			continue
		}
		var banners []servertest.MapIcon
		for _, icon := range update.Icons {
			if icon.TypeID == redBanner {
				banners = append(banners, icon)
			}
		}
		if len(banners) == want {
			return banners
		}
	}
	t.Fatalf("no map update with %d red banner markers within %s", want, servertest.ExpectTimeout)
	return nil
}

// TestAFilledMapTogglesABannerMarker: using the held map on a banner inside
// its area adds the banner's marker, using it again removes it, and breaking
// a marked banner removes it too.
// vanilla: MapItem.useOn, MapItemSavedData.toggleBanner, checkBanners
func TestAFilledMapTogglesABannerMarker(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	const name = "Cartographer"
	servertest.WriteMapSavedData(t, cfg.LevelName, 0, 1, true, mapColours())
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, name), nbt.Compound{
		"Inventory": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
			nbt.Compound{
				"Slot": nbt.Byte(0), "id": nbt.String("minecraft:filled_map"), "count": nbt.Int(1),
				"components": nbt.Compound{"minecraft:map_id": nbt.Int(0)},
			},
		}},
		"SelectedItemSlot": nbt.Int(0),
	})
	srv, c := servertest.Join(t, cfg, name)
	c.Settle()
	srv.SetBlock(2, 64, 2, servertest.BlockState(t, "minecraft:red_banner"))
	srv.EnsureBlockEntityInDimension("minecraft:overworld", 2, 64, 2, world.KindBanner)
	srv.SetBlockEntityTagAt(2, 64, 2, "minecraft:banner", nbt.Compound{"CustomName": nbt.String("Home")})
	c.Settle()

	c.UseBlock(2, 64, 2)
	// The banner at (2, 64, 2) is 31 pixels west and north of the centre
	// (64, 64) at scale 1: x = (2.5 - 64) / 2 * 2 + 0.5 truncated.
	banners := awaitBannerMarkers(t, c, 1)
	if icon := banners[0]; int8(icon.X) != -61 || int8(icon.Y) != -61 {
		t.Errorf("the banner marker is at (%d, %d), want (-61, -61)", int8(icon.X), int8(icon.Y))
	}

	c.UseBlock(2, 64, 2)
	awaitBannerMarkers(t, c, 0)

	c.UseBlock(2, 64, 2)
	awaitBannerMarkers(t, c, 1)
	srv.SetBlock(2, 64, 2, 0)
	awaitBannerMarkers(t, c, 0)
}

// TestAnOldMapFileIsUpgradedOnLoad: map files from before 1.16 (numeric
// dimension) and before 1.20.5 (Pos/Color/Name keys) load with their colours,
// markers and dimension.
// vanilla: DataFixTypes.SAVED_DATA_MAP_DATA
func TestAnOldMapFileIsUpgradedOnLoad(t *testing.T) {
	t.Parallel()
	cfg := servertest.BlockTestConfig()
	cfg.LevelName = t.TempDir()
	const name = "Cartographer"
	colours := mapColours()
	base := func(dimension nbt.Tag) nbt.Compound {
		return nbt.Compound{
			"dimension": dimension, "xCenter": nbt.Int(64), "zCenter": nbt.Int(64),
			"scale": nbt.Byte(4), "locked": nbt.Byte(1), "colors": nbt.ByteArray(colours),
		}
	}
	one := base(nbt.String("minecraft:overworld"))
	one["banners"] = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{
		"Pos":   nbt.Compound{"X": nbt.Int(500), "Y": nbt.Int(64), "Z": nbt.Int(500)},
		"Color": nbt.String("red"), "Name": nbt.String(`{"text":"Base"}`),
	}}}
	one["frames"] = nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{nbt.Compound{
		"Pos":      nbt.Compound{"X": nbt.Int(1), "Y": nbt.Int(64), "Z": nbt.Int(1)},
		"Rotation": nbt.Int(0), "EntityId": nbt.Int(7),
	}}}
	servertest.WriteMapFile(t, cfg.LevelName, 1, 3700, one)
	servertest.WriteMapFile(t, cfg.LevelName, 2, 2230, base(nbt.Int(-1)))
	servertest.WriteMapFile(t, cfg.LevelName, 3, 2230, base(nbt.Int(0)))
	var items []nbt.Tag
	for id := int32(1); id <= 3; id++ {
		items = append(items, nbt.Compound{
			"Slot": nbt.Byte(id - 1), "id": nbt.String("minecraft:filled_map"), "count": nbt.Int(1),
			"components": nbt.Compound{"minecraft:map_id": nbt.Int(id)},
		})
	}
	servertest.WritePlayerFile(t, servertest.PlayerFile(cfg.LevelName, name), nbt.Compound{
		"Inventory":        nbt.List{Elem: nbt.TypeCompound, Items: items},
		"SelectedItemSlot": nbt.Int(0),
	})
	// checkBanners drops the marker of a banner missing from a loaded chunk, so
	// the banner stands in a chunk nobody has loaded, within a scale-4 map.
	srv, connect := servertest.Start(t, cfg)
	c := connect()
	c.Login(name)
	c.Configure()
	_, passed := c.JoinWindow(t)
	updates := map[int32]servertest.MapDataUpdate{}
	merge := func(data []byte) {
		u := servertest.ParseMapData(t, data)
		if prev, ok := updates[u.ID()]; ok {
			if len(u.Colours) == 0 {
				u.Colours = prev.Colours
			}
			if !u.HasIcons {
				u.HasIcons, u.Icons = prev.HasIcons, prev.Icons
			}
		}
		updates[u.ID()] = u
	}
	for _, data := range passed {
		merge(data)
	}
	if len(updates) < 3 || len(updates[1].Icons) <= 2 {
		servertest.HoldTicks(t, srv)
		c.ReadTicks(srv, 10, func(id int32, data []byte) bool {
			if id != protocol.IDPlayMapData {
				return false
			}
			merge(data)
			return len(updates) == 3 && len(updates[1].Icons) > 2
		})
	}
	for id := int32(1); id <= 3; id++ {
		if u, ok := updates[id]; !ok || !bytes.Equal(u.Colours, colours) {
			t.Fatalf("map %d: update %v has %d colour bytes, want the file's", id, ok, len(u.Colours))
		}
	}
	// Markers ride on a later update when the data was already sent; wait for
	// map 1's banner.
	var banners []servertest.MapIcon
	for _, icon := range updates[1].Icons {
		if icon.TypeID == 24 {
			banners = append(banners, icon)
		}
	}
	if len(banners) != 1 {
		t.Fatalf("map 1 has %d red banner markers, want 1; icons %+v", len(banners), updates[1].Icons)
	}
	if n, ok := banners[0].Name(); !ok || n != "Base" {
		t.Errorf("banner name = %q, %v; want Base", n, ok)
	}
	// The holder is in the overworld: map 3 shows the player marker, the
	// nether map 2 does not.
	if playerMarkers(updates[3]) != 1 {
		t.Errorf("map 3 has %d player markers, want 1", playerMarkers(updates[3]))
	}
	if playerMarkers(updates[2]) != 0 {
		t.Errorf("map 2 (nether) has %d player markers, want 0", playerMarkers(updates[2]))
	}
}

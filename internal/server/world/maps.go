package world

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const MapSide = 128

const (
	DecorationPlayer          = 0
	DecorationFrame           = 1
	DecorationPlayerOffMap    = 6
	DecorationPlayerOffLimits = 7
)

type Decoration struct {
	Type int32
	X, Y int8
	Rot  int8
	Name *protocol.Text
	key  string
}

type MapBanner struct {
	X, Y, Z int32
	Color   string
	Name    *protocol.Text
}

func (b MapBanner) key() string { return fmt.Sprintf("banner-%d,%d,%d", b.X, b.Y, b.Z) }

func (b MapBanner) equal(o MapBanner) bool {
	if b.X != o.X || b.Y != o.Y || b.Z != o.Z || b.Color != o.Color || (b.Name == nil) != (o.Name == nil) {
		return false
	}
	return b.Name == nil || b.Name.Plain() == o.Name.Plain()
}

var bannerColors = func() map[registry.Block]string {
	m := map[registry.Block]string{}
	for color := range bannerDecorations {
		for _, name := range []string{color + "_banner", color + "_wall_banner"} {
			if b, ok := registry.BlockByName("minecraft:" + name); ok {
				m[b] = color
			}
		}
	}
	return m
}()

func (w *World) BannerAt(x, y, z int32) (MapBanner, bool) {
	color, ok := bannerColors[registry.BlockOf(w.BlockAt(x, y, z))]
	if !ok {
		return MapBanner{}, false
	}
	be := w.BlockEntity(x, y, z)
	if be == nil || be.Kind != KindBanner {
		return MapBanner{}, false
	}
	return MapBanner{X: x, Y: y, Z: z, Color: color, Name: be.CustomName}, true
}

// MapData is one saved map: scale, whether a cartography table locked it, one
type MapData struct {
	Scale  int8
	Locked bool
	Colors [MapSide * MapSide]byte

	CenterX, CenterZ  int32
	Dimension         string
	TrackingPosition  bool
	UnlimitedTracking bool

	Decorations        []Decoration
	Banners            []MapBanner
	frames             nbt.List
	ItemDecorations    []Decoration
	itemDecorationKeys map[string]bool
}

const mapIDCounterFile = "data/minecraft/maps/last_id.dat"

type Maps struct {
	root         string
	mu           sync.RWMutex
	files        map[int32]*MapData
	lastID       int32
	counterRead  bool
	dirty        map[int32]bool
	counterDirty bool
}

func NewMaps(root string) *Maps {
	return &Maps{root: root, files: map[int32]*MapData{}, dirty: map[int32]bool{}}
}

func (m *Maps) Get(id int32) (*MapData, bool) {
	if id < 0 {
		return nil, false
	}
	m.mu.RLock()
	data, read := m.files[id]
	m.mu.RUnlock()
	if read {
		return data, data != nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Another reader may have loaded it while this call waited for the write lock.
	if data, read = m.files[id]; !read {
		data = m.read(id)
		m.files[id] = data
	}
	return data, data != nil
}

func (m *Maps) Create(dimension string, originX, originZ int32, scale int8) (int32, *MapData) {
	m.mu.Lock()
	defer m.mu.Unlock()
	size := int32(MapSide) << uint(scale)
	areaX := int32(math.Floor((float64(originX) + 64) / float64(size)))
	areaZ := int32(math.Floor((float64(originZ) + 64) / float64(size)))
	data := &MapData{
		Scale:            scale,
		CenterX:          areaX*size + size/2 - 64,
		CenterZ:          areaZ*size + size/2 - 64,
		Dimension:        dimension,
		TrackingPosition: true,
	}
	return m.store(data), data
}

// store saves data under the next id and returns it; m.mu is held.
func (m *Maps) store(data *MapData) int32 {
	if !m.counterRead {
		m.lastID = m.readCounter()
		m.counterRead = true
	}
	m.lastID++
	m.files[m.lastID] = data
	m.dirty[m.lastID] = true
	m.counterDirty = true
	return m.lastID
}

func (m *Maps) Scalable(id int32) bool {
	data, ok := m.Get(id)
	if !ok || data.Scale >= 4 {
		return false
	}
	for _, d := range m.Markers(data) {
		if registry.MapDecorationIsExploration(d.Type) {
			return false
		}
	}
	return true
}

// carried-item markers, taken under the lock: ToggleBanner, CheckBanners and
func (m *Maps) Markers(data *MapData) []Decoration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append(slices.Clone(data.Decorations), data.ItemDecorations...)
}

func (m *Maps) Scaled(id int32) (int32, bool) {
	data, ok := m.Get(id)
	if !ok {
		return 0, false
	}
	newID, scaled := m.Create(data.Dimension, data.CenterX, data.CenterZ, min(data.Scale+1, 4))
	scaled.TrackingPosition, scaled.UnlimitedTracking = data.TrackingPosition, data.UnlimitedTracking
	return newID, true
}

// Locked saves a locked copy of the map (centre, scale, tracking, markers
func (m *Maps) Locked(id int32) (int32, bool) {
	data, ok := m.Get(id)
	if !ok {
		return 0, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	locked := &MapData{
		Scale:              data.Scale,
		Locked:             true,
		Colors:             data.Colors,
		CenterX:            data.CenterX,
		CenterZ:            data.CenterZ,
		Dimension:          data.Dimension,
		TrackingPosition:   data.TrackingPosition,
		UnlimitedTracking:  data.UnlimitedTracking,
		Decorations:        slices.Clone(data.Decorations),
		Banners:            slices.Clone(data.Banners),
		ItemDecorations:    slices.Clone(data.ItemDecorations),
		itemDecorationKeys: maps.Clone(data.itemDecorationKeys),
	}
	return m.store(locked), true
}

// State is the map's scale and whether it is locked; ok is false for an id
func (m *Maps) State(id int32) (scale int8, locked, ok bool) {
	data, ok := m.Get(id)
	if !ok {
		return 0, false, false
	}
	return data.Scale, data.Locked, true
}

func (m *Maps) readCounter() int32 {
	data, err := readSavedData(m.root, mapIDCounterFile)
	if errors.Is(err, errNoSavedData) {
		return -1
	} else if err != nil {
		slog.Warn("could not read the map id counter", "error", err)
		return -1
	}
	if last, ok := nbt.IntValue(data["map"]); ok {
		return last
	}
	return -1
}

func (m *Maps) read(id int32) *MapData {
	data, version, err := readSavedDataVersion(m.root, fmt.Sprintf("data/minecraft/maps/%d.dat", id), MaxSavedData, false)
	if errors.Is(err, errNoSavedData) {
		return nil
	} else if err != nil {
		slog.Warn("could not read a map's saved data", "map", id, "error", err)
		return nil
	}
	upgradeMapData(data, version)
	dimension, ok := nbt.Get[nbt.String](data, "dimension")
	if !ok {
		return nil
	}
	xCenter, ok := nbt.IntValue(data["xCenter"])
	if !ok {
		return nil
	}
	zCenter, ok := nbt.IntValue(data["zCenter"])
	if !ok {
		return nil
	}
	saved := &MapData{
		CenterX:          xCenter,
		CenterZ:          zCenter,
		Dimension:        string(dimension),
		TrackingPosition: true,
	}
	if tracking, ok := nbt.IntValue(data["trackingPosition"]); ok {
		saved.TrackingPosition = tracking != 0
	}
	if unlimited, ok := nbt.IntValue(data["unlimitedTracking"]); ok {
		saved.UnlimitedTracking = unlimited != 0
	}
	if scale, ok := nbt.IntValue(data["scale"]); ok {
		saved.Scale = int8(min(max(scale, 0), 4))
	}
	if locked, ok := nbt.IntValue(data["locked"]); ok {
		saved.Locked = locked != 0
	}
	if colors, ok := nbt.Get[nbt.ByteArray](data, "colors"); ok && len(colors) == MapSide*MapSide {
		copy(saved.Colors[:], colors)
	}
	decorations, ok := saved.fileDecorations(data)
	if !ok {
		return nil
	}
	saved.Decorations = decorations
	saved.frames, _ = nbt.Get[nbt.List](data, "frames")
	return saved
}

func upgradeMapData(data nbt.Compound, version int32) {
	if version < 2537 {
		if n, ok := nbt.IntValue(data["dimension"]); ok {
			if _, isString := data["dimension"].(nbt.String); !isString {
				switch n {
				case -1:
					data["dimension"] = nbt.String("minecraft:the_nether")
				case 1:
					data["dimension"] = nbt.String("minecraft:the_end")
				default:
					data["dimension"] = nbt.String("minecraft:overworld")
				}
			}
		}
	}
	if version < 3813 {
		for _, key := range []string{"banners", "frames"} {
			list, ok := nbt.Get[nbt.List](data, key)
			if !ok {
				continue
			}
			for _, item := range list.Items {
				entry, ok := item.(nbt.Compound)
				if !ok {
					continue
				}
				fixBlockPosField(entry, "Pos", "pos")
				renameKey(entry, "Color", "color")
				renameKey(entry, "Name", "name")
				renameKey(entry, "Rotation", "rotation")
				renameKey(entry, "EntityId", "entity_id")
			}
		}
	}
	if version < 4290 {
		if list, ok := nbt.Get[nbt.List](data, "banners"); ok {
			for _, item := range list.Items {
				if entry, ok := item.(nbt.Compound); ok {
					unflattenText(entry, "name")
				}
			}
		}
	}
}

func renameKey(c nbt.Compound, from, to string) {
	if v, ok := takeKey(c, from); ok {
		c[to] = v
	}
}

func (m *Maps) Save() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := range m.dirty {
		data := m.files[id]
		if data == nil {
			delete(m.dirty, id)
			continue
		}
		if err := writeSavedData(m.root, fmt.Sprintf("data/minecraft/maps/%d.dat", id), data.encode()); err != nil {
			slog.Error("could not save a map", "map", id, "error", err)
			continue
		}
		delete(m.dirty, id)
	}
	if !m.counterDirty {
		return
	}
	if err := writeSavedData(m.root, mapIDCounterFile, nbt.Compound{"map": nbt.Int(m.lastID)}); err != nil {
		slog.Error("could not save the map id counter", "error", err)
		return
	}
	m.counterDirty = false
}

func (d *MapData) encode() nbt.Compound {
	data := nbt.Compound{
		"dimension": nbt.String(d.Dimension),
		"xCenter":   nbt.Int(d.CenterX),
		"zCenter":   nbt.Int(d.CenterZ),
		"colors":    nbt.ByteArray(d.Colors[:]),
	}
	if d.Scale != 0 {
		data["scale"] = nbt.Byte(d.Scale)
	}
	if !d.TrackingPosition {
		data["trackingPosition"] = nbt.Byte(0)
	}
	if d.UnlimitedTracking {
		data["unlimitedTracking"] = nbt.Byte(1)
	}
	if d.Locked {
		data["locked"] = nbt.Byte(1)
	}
	if len(d.Banners) > 0 {
		list := nbt.List{Elem: nbt.TypeCompound}
		for _, b := range d.Banners {
			entry := nbt.Compound{"pos": nbt.IntArray{b.X, b.Y, b.Z}, "color": nbt.String(b.Color)}
			if b.Name != nil {
				entry["name"] = protocol.TextTag(*b.Name)
			}
			list.Items = append(list.Items, entry)
		}
		data["banners"] = list
	}
	if len(d.frames.Items) > 0 {
		data["frames"] = d.frames
	}
	return data
}

var bannerDecorations = map[string]int32{
	"white":      10,
	"orange":     11,
	"magenta":    12,
	"light_blue": 13,
	"yellow":     14,
	"lime":       15,
	"pink":       16,
	"gray":       17,
	"light_gray": 18,
	"cyan":       19,
	"purple":     20,
	"blue":       21,
	"brown":      22,
	"green":      23,
	"red":        24,
	"black":      25,
}

func (d *MapData) fileDecorations(data nbt.Compound) ([]Decoration, bool) {
	var decorations []Decoration
	if banners, ok := nbt.Get[nbt.List](data, "banners"); ok {
		for _, item := range banners.Items {
			banner, ok := item.(nbt.Compound)
			if !ok {
				return nil, false
			}
			pos, ok := nbt.Get[nbt.IntArray](banner, "pos")
			if !ok || len(pos) != 3 {
				return nil, false
			}
			color := "white"
			if name, ok := nbt.Get[nbt.String](banner, "color"); ok {
				color = string(name)
			}
			typeID, ok := bannerDecorations[color]
			if !ok {
				return nil, false
			}
			mb := MapBanner{X: pos[0], Y: pos[1], Z: pos[2], Color: color}
			if name, ok := banner["name"]; ok {
				text, ok := protocol.StyledTextOf(name)
				if !ok {
					return nil, false
				}
				mb.Name = &text
			}
			d.Banners = append(d.Banners, mb)
			decoration, ok := d.PlaceDecoration(typeID, float64(pos[0]), float64(pos[2]), 180, 0, false)
			if !ok {
				continue
			}
			decoration.Name, decoration.key = mb.Name, mb.key()
			decorations = append(decorations, decoration)
		}
	}
	if frames, ok := nbt.Get[nbt.List](data, "frames"); ok {
		for _, item := range frames.Items {
			frame, ok := item.(nbt.Compound)
			if !ok {
				return nil, false
			}
			pos, ok := nbt.Get[nbt.IntArray](frame, "pos")
			if !ok || len(pos) != 3 {
				return nil, false
			}
			rotation, ok := nbt.IntValue(frame["rotation"])
			if !ok {
				return nil, false
			}
			decoration, ok := d.PlaceDecoration(DecorationFrame, float64(pos[0]), float64(pos[2]), float64(rotation), 0, false)
			if !ok {
				continue
			}
			decorations = append(decorations, decoration)
		}
	}
	return decorations, true
}

func (d *MapData) PlaceDecoration(typeID int32, x, z, yRot float64, gameTime int64, hasLevel bool) (Decoration, bool) {
	scaling := float64(int32(1) << uint(d.Scale))
	xDelta := (x - float64(d.CenterX)) / scaling
	zDelta := (z - float64(d.CenterZ)) / scaling
	if typeID == DecorationPlayer {
		if !insideMap(xDelta, zDelta) {
			if !(math.Abs(xDelta) < 320 && math.Abs(zDelta) < 320) {
				if !d.UnlimitedTracking {
					return Decoration{}, false
				}
				typeID = DecorationPlayerOffLimits
			} else {
				typeID = DecorationPlayerOffMap
			}
			return Decoration{Type: typeID, X: clampMapCoordinate(xDelta), Y: clampMapCoordinate(zDelta)}, true
		}
		return Decoration{Type: typeID, X: clampMapCoordinate(xDelta), Y: clampMapCoordinate(zDelta), Rot: d.rotation(yRot, gameTime, hasLevel)}, true
	}
	if !insideMap(xDelta, zDelta) && !d.UnlimitedTracking {
		return Decoration{}, false
	}
	return Decoration{Type: typeID, X: clampMapCoordinate(xDelta), Y: clampMapCoordinate(zDelta), Rot: d.rotation(yRot, gameTime, hasLevel)}, true
}

func (d *MapData) rotation(yRot float64, gameTime int64, hasLevel bool) int8 {
	if d.Dimension == NetherName && hasLevel {
		s := int32(gameTime / 10)
		return int8(((s*s*34187121 + s*121) >> 15) & 0xF)
	}
	adjusted := yRot + 8
	if yRot < 0 {
		adjusted = yRot - 8
	}
	return int8(adjusted*16/360) & 0xF
}

func insideMap(xDelta, zDelta float64) bool {
	return xDelta >= -63 && zDelta >= -63 && xDelta <= 63 && zDelta <= 63
}

func clampMapCoordinate(delta float64) int8 {
	if delta <= -63 {
		return -128
	}
	if delta >= 63 {
		return 127
	}
	return int8(delta*2 + 0.5)
}

func (m *Maps) AddItemDecorations(id int32, entries map[string]protocol.MapDecoration) {
	if len(entries) == 0 {
		return
	}
	data, ok := m.Get(id)
	if !ok {
		return
	}
	m.mu.RLock()
	unseen := false
	for key := range entries {
		if !data.itemDecorationKeys[key] {
			unseen = true
			break
		}
	}
	m.mu.RUnlock()
	if !unseen {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if data.itemDecorationKeys[key] {
			continue
		}
		entry := entries[key]
		typeID, _, ok := registry.MapDecorationType(entry.Type)
		if !ok {
			continue
		}
		marker, ok := data.PlaceDecoration(typeID, entry.X, entry.Z, float64(entry.Rotation), 0, false)
		if !ok {
			continue
		}
		if data.itemDecorationKeys == nil {
			data.itemDecorationKeys = map[string]bool{}
		}
		data.itemDecorationKeys[key] = true
		data.ItemDecorations = append(slices.Clone(data.ItemDecorations), marker)
	}
}

const maxTrackedDecorations = 256

// CheckBanners ranges over Banners after releasing the lock.
func (m *Maps) ToggleBanner(id int32, banner MapBanner) bool {
	data, ok := m.Get(id)
	if !ok {
		return false
	}
	scaling := float64(int32(1) << uint(data.Scale))
	if !insideMap((float64(banner.X)+0.5-float64(data.CenterX))/scaling, (float64(banner.Z)+0.5-float64(data.CenterZ))/scaling) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, have := range data.Banners {
		if have.key() == banner.key() && have.equal(banner) {
			data.removeBanner(i)
			m.dirty[id] = true
			return true
		}
	}
	if len(data.Decorations) >= maxTrackedDecorations {
		return false
	}
	if i := slices.IndexFunc(data.Banners, func(b MapBanner) bool { return b.key() == banner.key() }); i >= 0 {
		data.removeBanner(i)
	}
	data.Banners = append(slices.Clone(data.Banners), banner)
	if decoration, ok := data.PlaceDecoration(bannerDecorations[banner.Color], float64(banner.X)+0.5, float64(banner.Z)+0.5, 180, 0, false); ok {
		decoration.Name, decoration.key = banner.Name, banner.key()
		data.Decorations = append(slices.Clone(data.Decorations), decoration)
	}
	m.dirty[id] = true
	return true
}

func (d *MapData) removeBanner(i int) {
	key := d.Banners[i].key()
	d.Banners = slices.Delete(slices.Clone(d.Banners), i, i+1)
	d.Decorations = slices.DeleteFunc(slices.Clone(d.Decorations), func(x Decoration) bool { return x.key == key })
}

func (m *Maps) CheckBanners(id int32, w *World) {
	data, ok := m.Get(id)
	if !ok {
		return
	}
	m.mu.RLock()
	banners := data.Banners
	m.mu.RUnlock()
	for _, b := range banners {
		if !w.ChunkLoadedAt(b.X, b.Z) {
			continue
		}
		if now, ok := w.BannerAt(b.X, b.Y, b.Z); ok && now.equal(b) {
			continue
		}
		m.mu.Lock()
		if i := slices.IndexFunc(data.Banners, func(x MapBanner) bool { return x.equal(b) }); i >= 0 {
			data.removeBanner(i)
			m.dirty[id] = true
		}
		m.mu.Unlock()
	}
}

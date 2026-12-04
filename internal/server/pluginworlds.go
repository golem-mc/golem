package server

import (
	"errors"
	"fmt"
	"slices"

	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

var vanillaStemSettings = map[string][2]string{
	world.DimensionType:         {"minecraft:overworld", "overworld"},
	"minecraft:overworld_caves": {"minecraft:overworld", "overworld"},
	world.NetherType:            {"minecraft:nether", "nether"},
	world.EndType:               {"minecraft:end", "the_end"},
}

func vanillaStem(typeName string) (nbt.Compound, bool) {
	v, ok := vanillaStemSettings[typeName]
	if !ok {
		return nil, false
	}
	source := nbt.Compound{"type": nbt.String("minecraft:multi_noise"), "preset": nbt.String("minecraft:" + v[1])}
	if v[1] == "the_end" {
		source = nbt.Compound{"type": nbt.String("minecraft:the_end")}
	}
	return nbt.Compound{"type": nbt.String("minecraft:noise"), "settings": nbt.String(v[0]), "biome_source": source}, true
}

func pluginSeaLevel(shape world.DimensionShape) int32 {
	switch shape.Type() {
	case world.NetherType:
		return 32
	case world.EndType:
		return 0
	}
	return world.SeaLevel
}

func (h *pluginHost) CreateWorld(opts plugin.WorldOptions) (plugin.World, error) {
	s := h.srv
	name := opts.Key.String()
	if key, err := plugin.ParseKey(name); err != nil || key != opts.Key {
		return nil, fmt.Errorf("invalid world key %q", name)
	}
	if opts.Dimension == (plugin.Key{}) {
		opts.Dimension = plugin.Key{Namespace: "minecraft", Path: "overworld"}
	}
	typeName := opts.Dimension.String()
	vanilla := name == world.DimensionName || name == world.NetherName || name == world.EndName
	if d := s.findDimension(name); d != nil {
		w := pluginWorld{srv: s, dim: d, host: h}
		if vanilla && (opts.Generator != nil || w.Dimension() != opts.Dimension) {
			return nil, fmt.Errorf("world %s is a vanilla dimension and cannot be changed", name)
		}
		return w, nil
	}
	if vanilla {
		return nil, fmt.Errorf("world %s is not loaded", name)
	}
	types, _ := registry.Get("minecraft:dimension_type")
	typeID := types.ID(typeName)
	if typeID < 0 {
		return nil, fmt.Errorf("unknown dimension type %s", typeName)
	}
	shape, err := world.ShapeOfType(typeName, types.Data[typeName])
	if err != nil {
		return nil, err
	}

	root, folderDim := s.levelDir, name
	if opts.Folder != "" {
		root, folderDim = opts.Folder, world.FolderDimensionName(typeName)
		for _, other := range s.allDims() {
			if other.plugin && other.folder == root && other.folderDim == folderDim {
				return nil, fmt.Errorf("folder %s is already loaded as world %s", root, other.name)
			}
		}
		if err := world.MigrateLayout(root); err != nil {
			return nil, err
		}
		if err := world.MigrateLevelRecords(root); err != nil {
			return nil, err
		}
	}
	meta, existed := world.ReadPluginMeta(root, folderDim)
	if !existed && opts.Folder != "" {
		var err error
		if meta, existed, err = world.ReadFolderMeta(opts.Folder); err != nil {
			return nil, fmt.Errorf("reading %s: %w", opts.Folder, err)
		}
	}
	seed := meta.Seed
	if !existed {
		if seed = opts.Seed; seed == 0 {
			seed = s.world.SeedValue()
		}
	}
	spec := world.PluginGenSpec{Type: string(opts.Type), Settings: opts.GeneratorSettings, Biome: opts.Biome.String(), NoStructures: opts.NoStructures, BonusChest: opts.BonusChest}
	if opts.Biome == (plugin.Key{}) {
		spec.Biome = ""
	}
	if existed {
		spec = meta.Gen
	}
	var gen world.Generator
	if opts.Generator != nil {
		gen = &pluginGenerator{gen: opts.Generator, seed: seed, minY: int(shape.MinY()), height: int(shape.Height()), seaLevel: pluginSeaLevel(shape), dimensionN: name}
	} else {
		stem, ok := vanillaStem(typeName)
		if !ok && spec.Type != "flat" {
			return nil, fmt.Errorf("dimension type %s has no vanilla generator, give the world a Generator", typeName)
		}
		switch {
		case spec.Type == "flat" || (!spec.Plain() && typeName == world.DimensionType):
			gen, err = world.NewPluginOverworldGenerator(spec, shape, seed)
		case !spec.Plain():
			err = fmt.Errorf("world type, generator settings and biome only apply to flat worlds and the overworld type")
		default:
			gen, err = world.StemGenerator(stem, shape, seed, s.Config.GenerateStructures && !spec.NoStructures)
			if og, ok := gen.(*world.OverworldGenerator); ok && spec.NoStructures {
				og.DisableStructures()
			}
		}
		if err != nil {
			return nil, err
		}
	}
	d := &dimension{name: name, typeID: typeID, gen: gen, plugin: true, genSpec: spec}
	if opts.Folder != "" {
		d.folder, d.folderDim = root, folderDim
		d.w = world.NewFolderDimensionWorld(s.levelDir, root, folderDim, name, shape, gen)
	} else {
		d.w = world.NewCustomDimensionWorld(s.levelDir, name, shape, gen)
	}
	d.w.UseOwnRules(s.world)
	d.w.SetPluginGen(spec)
	spawn := meta.Spawn
	d.w.SetOwnSeedAndSpawn(seed, spawn)
	if err := s.initDimension(d, false); err != nil {
		return nil, err
	}
	d.w.HoldForcedChunks()
	if existed {
		d.w.RestoreLevel(meta)
	} else {
		d.w.SetDifficulty(s.world.Difficulty())
	}
	s.addDimension(d)
	handle := pluginWorld{srv: s, dim: d, host: h}
	if !existed {
		spawn = initialPluginSpawn(opts.Generator, gen, handle, d.w)
		d.w.SetOwnSeedAndSpawn(seed, spawn)
		if spec.BonusChest {
			d.w.PlaceBonusChest(s.levelRng)
		}
		d.w.SavePluginMeta()
	}
	s.fireWorldLoad(d)
	return handle, nil
}

func initialPluginSpawn(plug plugin.Generator, gen world.Generator, handle plugin.World, w *world.World) world.SpawnPos {
	if plug != nil {
		loc := plug.SpawnPoint(handle)
		return world.SpawnPos{X: int32(loc.Pos.Block().X), Y: int32(loc.Pos.Block().Y), Z: int32(loc.Pos.Block().Z), Yaw: world.WrapDegrees(loc.Yaw), Pitch: max(min(loc.Pitch, 90), -90)}
	}
	if og, ok := gen.(*world.OverworldGenerator); ok {
		return og.FindSpawn()
	}
	return w.FindSurfaceSpawn()
}

func (h *pluginHost) WorldFolder(key plugin.Key) string {
	name := key.String()
	if d := h.srv.findDimension(name); d != nil && d.folder != "" {
		return d.folder
	}
	if name == world.DimensionName {
		return h.srv.levelDir
	}
	return world.DimensionDir(h.srv.levelDir, name)
}

func (h *pluginHost) UnloadWorld(w plugin.World, save bool) error {
	s := h.srv
	pw, ok := w.(pluginWorld)
	if !ok || !slices.Contains(s.allDims(), pw.dim) {
		return errors.New("world is not loaded")
	}
	d := pw.dim
	if !d.plugin {
		return fmt.Errorf("world %s cannot be unloaded", d.name)
	}
	if r := s.plugins; r != nil && r.Has(pluginruntime.WorldUnload) {
		e := &plugin.WorldUnloadEvent{World: pluginWorld{srv: s, dim: d}}
		r.Fire(e)
		if e.Cancelled() {
			return errors.New("unload cancelled")
		}
	}
	if !s.savingMu.TryLock() {
		return errors.New("a save is running, try again")
	}
	defer s.savingMu.Unlock()

	to, spot := s.worldSpawn()
	if to == d {
		to, spot = s.allDims()[0], borderAdjustedSpawn(s.allDims()[0], s.world.Spawn())
	}
	for _, c := range s.playerClientsIn(d.name) {
		if err := c.enterDimension(to, command.Move{Pos: standingAt(spot)}, respawnNone, false); err != nil {
			c.log.Warn("moving a player out of an unloading world failed", "error", err)
		}
	}
	if len(s.playerClientsIn(d.name)) > 0 {
		return errors.New("players could not be moved out of the world")
	}

	// Keep chunks held until saveMobs has written the loaded entities.
	for _, pos := range d.w.LoadedChunkPositions() {
		d.w.HoldIfLoaded(pos)
	}
	if save {
		s.saveMobs()
		d.w.Save()
		d.w.SaveBorder(d.border)
		if d.raids.Dirty() {
			d.w.WriteRaids(d.raids.Encode())
		}
		s.saveDragonFight(d)
	}
	s.dropDragonFight(d)
	d.w.DrainSaves()
	s.dropEntitiesIn(d.w)
	if err := d.w.Close(); err != nil {
		h.Logger().Error("closing world", "world", d.name, "error", err)
	}
	s.removeDimension(d)
	h.dropTicketsIn(d)
	return nil
}

func (h *pluginHost) dropTicketsIn(d *dimension) {
	h.ticketMu.Lock()
	defer h.ticketMu.Unlock()
	for key := range h.held {
		if key.dim == d {
			delete(h.held, key)
		}
	}
}

func (s *Server) dropEntitiesIn(w *world.World) {
	for _, sweep := range entitySweeps {
		sweep(s, func(ew *world.World) bool { return ew != w })
	}
}

func (s *Server) fireWorldLoad(d *dimension) {
	if r := s.plugins; r != nil && r.Has(pluginruntime.WorldLoad) {
		r.Fire(&plugin.WorldLoadEvent{World: pluginWorld{srv: s, dim: d}})
	}
}

func (s *Server) fireWorldSaves(dims []*dimension) {
	if r := s.plugins; r != nil && r.Has(pluginruntime.WorldSave) {
		for _, d := range dims {
			r.Fire(&plugin.WorldSaveEvent{World: pluginWorld{srv: s, dim: d}})
		}
	}
}

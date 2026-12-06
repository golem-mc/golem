package server

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/inventory"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/raid"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	playerDataDir = "players/data"

	playerStatsDir = "players/stats"

	playerAdvancementsDir = "players/advancements"

	playerFileSuffix   = ".dat"
	playerBackupSuffix = ".dat_old"
	playerTempSuffix   = ".dat_tmp"

	dataVersion = 5023

	maxPlayerFile = 16 << 20
)

const (
	playerEquipmentVersion      = 4312
	inlineBlockPosFormatVersion = 4314
	playerRespawnDataFixVersion = 4548
)

type playerStore struct {
	dir             string
	statsDir        string
	advancementsDir string

	seq atomic.Uint64
	mu  sync.Mutex
	// mu guards written.
	written map[uuid.UUID]uint64
}

type playerWrite struct {
	id                  uuid.UUID
	seq                 uint64
	state               []byte
	stats, advancements []byte
}

func newPlayerStore(level string) *playerStore {
	return &playerStore{
		dir:             filepath.Join(level, playerDataDir),
		statsDir:        filepath.Join(level, playerStatsDir),
		advancementsDir: filepath.Join(level, playerAdvancementsDir),
		written:         map[uuid.UUID]uint64{},
	}
}

func (s *playerStore) statsPath(id uuid.UUID) string {
	return filepath.Join(s.statsDir, id.String()+".json")
}

func (s *playerStore) loadStats(id uuid.UUID) (*player.Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return player.LoadStats(s.statsPath(id))
}

func (s *playerStore) advancementsPath(id uuid.UUID) string {
	return filepath.Join(s.advancementsDir, id.String()+".json")
}

func (s *playerStore) loadAdvancements(id uuid.UUID) (*advancement.Progress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return advancement.Load(advancement.Current(), s.advancementsPath(id))
}

func (s *playerStore) path(id uuid.UUID, suffix string) string {
	return filepath.Join(s.dir, id.String()+suffix)
}

func (s *playerStore) list() ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		stem, ok := strings.CutSuffix(entry.Name(), playerFileSuffix)
		if !ok {
			continue
		}
		id, err := uuid.Parse(stem)
		if err != nil || id.String() != stem {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *playerStore) load(id uuid.UUID) (nbt.Compound, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	root, err := readPlayerFile(s.path(id, playerFileSuffix))
	if err == nil {
		return root, nil
	}

	if !errors.Is(err, fs.ErrNotExist) {
		if copyErr := copyCorruptPlayerFile(s.path(id, playerFileSuffix), s.path(id, corruptedPlayerSuffix())); copyErr != nil {
			slog.Warn("could not keep a copy of the damaged player file", "error", copyErr)
		}
	}

	backup, backupErr := readPlayerFile(s.path(id, playerBackupSuffix))
	switch {
	case backupErr == nil:
		return backup, fmt.Errorf("%w (fell back to %s)", err, playerBackupSuffix)
	case errors.Is(err, fs.ErrNotExist) && errors.Is(backupErr, fs.ErrNotExist):
		return nil, nil
	case errors.Is(backupErr, fs.ErrNotExist):
		return nil, err
	default:
		return nil, backupErr
	}
}

func corruptedPlayerSuffix() string {
	return "_corrupted_" + time.Now().Format("2006-01-02_15-04-05") + playerFileSuffix
}

func copyCorruptPlayerFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func readPlayerFile(path string) (nbt.Compound, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	gz, err := gzip.NewReader(file)
	if err != nil {
		return nil, fmt.Errorf("decompress %s: %w", path, err)
	}
	defer gz.Close()

	data, err := io.ReadAll(io.LimitReader(gz, maxPlayerFile+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxPlayerFile {
		return nil, fmt.Errorf("read %s: larger than %d bytes", path, maxPlayerFile)
	}

	_, tag, err := nbt.DecodeOrderedFields(data, "Inventory", "EnderItems", "equipment", "ShoulderEntityLeft", "ShoulderEntityRight")
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	root, ok := tag.(nbt.Compound)
	if !ok {
		return nil, fmt.Errorf("parse %s: root tag is a %s, want a compound", path, tag.Type())
	}
	return root, nil
}

func (s *playerStore) write(w playerWrite) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w.seq < s.written[w.id] {
		return nil
	}
	s.written[w.id] = w.seq
	var err error
	if w.state != nil {
		err = s.writePlayerFile(w.id, w.state)
	}
	if w.stats != nil {
		err = errors.Join(err, player.WriteStatsFile(s.statsPath(w.id), w.stats))
	}
	if w.advancements != nil {
		err = errors.Join(err, advancement.WriteFile(s.advancementsPath(w.id), w.advancements))
	}
	return err
}

func (s *playerStore) writePlayerFile(id uuid.UUID, data []byte) error {
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(data); err != nil {
		return fmt.Errorf("compress player data: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("compress player data: %w", err)
	}

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", s.dir, err)
	}

	final, backup, temp := s.path(id, playerFileSuffix), s.path(id, playerBackupSuffix), s.path(id, playerTempSuffix)
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("write %s: %w", temp, err)
	}
	if _, err := file.Write(compressed.Bytes()); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", temp, err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync %s: %w", temp, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write %s: %w", temp, err)
	}
	if err := os.Remove(backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", backup, err)
	}
	if err := os.Rename(final, backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("rename %s: %w", final, err)
	}
	if err := os.Rename(temp, final); err != nil {
		return fmt.Errorf("rename %s: %w", temp, err)
	}
	return nil
}

func playerState(loaded nbt.Compound, p *player.Player, flying bool, dimension string,
	xpSeed int32, spawn *respawnPos, vehicle nbt.Compound, pearls []nbt.Compound,
	book *inventory.RecipeBook, portalCooldown int32) nbt.Compound {
	items := make([]nbt.Tag, len(pearls))
	for i, pearl := range pearls {
		items[i] = pearl
	}
	return orderedPlayerState(loaded, p, flying, dimension, xpSeed, spawn, vehicle, items, book, portalCooldown, playerSaveExtras{}).Entries()
}

type playerSaveExtras struct {
	warden, raid, post nbt.Tag
	speeds             *pluginAbilities
}

func orderedPlayerState(loaded nbt.Compound, p *player.Player, flying bool, dimension string,
	xpSeed int32, spawn *respawnPos, vehicle nbt.Compound, pearls []nbt.Tag,
	book *inventory.RecipeBook, portalCooldown int32, extra playerSaveExtras) *nbt.OrderedCompound {
	state := nbt.NewOrderedCompound(48)
	kept := maps.Clone(loaded)
	put := func(key string, value nbt.Tag) {
		delete(kept, key)
		if value != nil {
			state.Set(key, value)
		}
	}
	pos, v := p.Position(), p.Vitals()
	writeEntityBaseTag(state, "", pos.X, pos.Y, pos.Z, 0, 0, 0, pos.Yaw, pos.Pitch, p.UUID, pos.OnGround, int(max(portalCooldown, 0)), v.FireTicks, 0, false)
	put("fall_distance", nbt.Double(v.FallDistance))
	put("Air", nbt.Short(clampToShort(v.AirSupply)))
	put("Invulnerable", boolTag(nbt.BoolField(loaded, "Invulnerable")))
	look := p.Appearance()
	put("CustomName", nil)
	put("CustomNameVisible", nil)
	customName{wire: look.Name, visible: look.NameVisible}.put(state)
	for _, f := range []struct {
		key string
		set bool
	}{{"Silent", look.Silent}, {"NoGravity", look.NoGravity}, {"Glowing", look.Glowing}} {
		put(f.key, nil)
		if f.set {
			put(f.key, boolTag(true))
		}
	}
	put("TicksFrozen", nil)
	if v.TicksFrozen > 0 {
		put("TicksFrozen", nbt.Int(int32(v.TicksFrozen)))
	}
	put("HasVisualFire", loaded["HasVisualFire"])
	putTags(state, p.Tags())
	delete(kept, "Tags")
	put("data", loaded["data"])
	put("Health", nbt.Float(v.Health))
	sleep := p.Sleep()
	delete(kept, "sleeping_pos")
	var sleepingPos nbt.IntArray
	if sleep.Lying {
		sleepingPos = nbt.IntArray{sleep.X, sleep.Y, sleep.Z}
	}
	living := entity.LivingState{HurtTime: v.HurtTime, DeathTime: int(v.DeathTime), AbsorptionAmount: float32(v.Absorption), ImpulseContextResetGraceTime: v.ImpulseGraceTicks, FallFlying: p.Appearance().FallFlying}
	living.SaveWithSleepingPos(state, func() {
		put("current_explosion_impact_pos", nil)
		if at := v.ImpulseImpact; at != nil {
			put("current_explosion_impact_pos", vec3Tag(at[0], at[1], at[2]))
		}
		p.Attributes(func(a *player.Attributes) {
			list, _ := nbt.Get[nbt.List](loaded, "attributes")
			put("attributes", *a.SavePlayer(&list))
		})
		put("active_effects", nil)
		if effects := effect.Encode(p.Effects()); effects != nil {
			put("active_effects", *effects)
		}
	}, sleepingPos)
	put("equipment", nil)
	p.Inventory(func(inv *player.Inventory) { inv.StoreEquipment(state) })
	put("locator_bar_icon", nil)
	if icon := p.LocatorIcon(); icon.HasData() {
		put("locator_bar_icon", icon.Tag())
	}
	claim := int32(dataVersion)
	if version, ok := nbt.Get[nbt.Int](loaded, "DataVersion"); ok && version != 0 {
		claim = int32(version)
	}
	put("DataVersion", nbt.Int(claim))
	p.Inventory(func(inv *player.Inventory) {
		inv.StoreSlots(state)
		put("SelectedItemSlot", nbt.Int(inv.Selected))
		if claim < playerEquipmentVersion {
			inv.StoreLegacyEquipment(state)
		}
	})
	put("SleepTimer", nbt.Short(clampToShort(sleep.Ticks)))
	put("XpP", nbt.Float(v.ExperienceProgress))
	put("XpLevel", nbt.Int(v.ExperienceLevel))
	put("XpTotal", nbt.Int(v.ExperienceTotal))
	put("XpSeed", nbt.Int(xpSeed))
	put("Score", nbt.Int(v.Score))
	put("foodLevel", nbt.Int(v.Food))
	put("foodTickTimer", nbt.Int(v.FoodTicks))
	put("foodSaturationLevel", nbt.Float(v.Saturation))
	put("foodExhaustionLevel", nbt.Float(v.Exhaustion))
	abilities := nbt.NewOrderedCompound(7)
	creative, spectator := v.GameMode == protocol.GameModeCreative, v.GameMode == protocol.GameModeSpectator
	abilities.Set("invulnerable", boolTag(creative || spectator))
	abilities.Set("flying", boolTag(spectator || creative && flying))
	abilities.Set("mayfly", boolTag(creative || spectator))
	abilities.Set("instabuild", boolTag(creative))
	abilities.Set("mayBuild", boolTag(creative || v.GameMode == protocol.GameModeSurvival))
	previous, _ := nbt.Get[nbt.Compound](loaded, "abilities")
	for _, speed := range []struct {
		key      string
		fallback nbt.Float
	}{{"flySpeed", 0.05}, {"walkSpeed", 0.1}} {
		value := previous[speed.key]
		if value == nil {
			value = speed.fallback
		}
		if extra.speeds != nil {
			value = nbt.Float(map[string]float32{"flySpeed": extra.speeds.flySpeed, "walkSpeed": extra.speeds.walkSpeed}[speed.key])
		}
		abilities.Set(speed.key, value)
	}
	for _, key := range nbt.HashOrderedKeys(previous) {
		if _, ok := abilities.Entries()[key]; !ok {
			abilities.Set(key, previous[key])
		}
	}
	put("abilities", abilities)
	p.Inventory(func(inv *player.Inventory) { inv.StoreEnder(state) })
	put("LastDeathLocation", nil)
	if d := v.LastDeath; d.Set {
		put("LastDeathLocation", nbt.Compound{"dimension": nbt.String(d.Dimension), "pos": nbt.IntArray{d.X, d.Y, d.Z}})
	}
	put("warden_spawn_tracker", extra.warden)
	put("playerGameType", nbt.Int(v.GameMode))
	put("previousPlayerGameType", nil)
	if v.HasPreviousGameMode {
		put("previousPlayerGameType", nbt.Int(v.PreviousGameMode))
	}
	put("seenCredits", boolTag(p.SeenCredits()))
	put("entered_nether_pos", nil)
	if at := v.EnteredNether; at != nil {
		put("entered_nether_pos", vec3Tag(at[0], at[1], at[2]))
	}
	put("RootVehicle", nil)
	if vehicle != nil {
		root := nbt.NewOrderedCompound(2)
		root.Set("Attach", vehicle["Attach"])
		root.Set("Entity", vehicle["Entity"])
		put("RootVehicle", root)
	}
	put("recipeBook", nil)
	if book != nil {
		put("recipeBook", book.OrderedTag(loaded))
	}
	put("Dimension", nbt.String(dimension))
	put("respawn", nil)
	if spawn != nil {
		spawn.store(state, claim)
		for _, key := range []string{"SpawnX", "SpawnY", "SpawnZ", "SpawnAngle", "SpawnDimension", "SpawnForced"} {
			delete(kept, key)
		}
	}
	put("spawn_extra_particles_on_fall", boolTag(v.SpawnExtraParticlesOnFall))
	put("raid_omen_position", extra.raid)
	put("ender_pearls", nil)
	if len(pearls) > 0 {
		put("ender_pearls", nbt.List{Elem: nbt.TypeCompound, Items: pearls})
	}
	put("post_effects", extra.post)
	sh := p.Shoulders()
	for _, shoulder := range []struct {
		key string
		tag nbt.CompoundTag
	}{{"ShoulderEntityLeft", sh.Left}, {"ShoulderEntityRight", sh.Right}} {
		put(shoulder.key, nil)
		if hasShoulder(shoulder.tag) {
			put(shoulder.key, shoulder.tag)
		}
	}
	for _, key := range nbt.HashOrderedKeys(kept) {
		if _, written := state.Entries()[key]; !written {
			state.Set(key, kept[key])
		}
	}
	return state
}

func storedVec3(root nbt.Compound, key string) ([3]float64, bool) {
	var xyz [3]float64
	list, ok := nbt.Get[nbt.List](root, key)
	if !ok || len(list.Items) != 3 {
		return xyz, false
	}
	for i, item := range list.Items {
		value, ok := item.(nbt.Double)
		if !ok {
			return xyz, false
		}
		xyz[i] = float64(value)
	}
	return xyz, true
}

func vec3Tag(x, y, z float64) nbt.List {
	return nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{nbt.Double(x), nbt.Double(y), nbt.Double(z)}}
}

func storedPosition(root nbt.Compound) (player.Position, bool) {
	xyz, ok := storedVec3(root, "Pos")
	if !ok || !inWorld(xyz[0], xyz[1], xyz[2]) {
		return player.Position{}, false
	}
	pos := player.Position{X: xyz[0], Y: xyz[1], Z: xyz[2]}

	// Clamp saved pitch during load. Vanilla clamps it when the client accepts the teleport.
	if rotation, ok := nbt.Get[nbt.List](root, "Rotation"); ok && len(rotation.Items) == 2 {
		yaw, yawOK := rotation.Items[0].(nbt.Float)
		pitch, pitchOK := rotation.Items[1].(nbt.Float)
		if yawOK && pitchOK && finite(float64(yaw), float64(pitch)) {
			pos.Yaw = float32(yaw)
			pos.Pitch = clampBodyPitch(float32(pitch))
		}
	}
	if onGround, ok := nbt.Get[nbt.Byte](root, "OnGround"); ok {
		pos.OnGround = onGround != 0
	}
	return pos, true
}

func (r respawnPos) compound() *nbt.OrderedCompound {
	out := nbt.NewOrderedCompound(5)
	out.Set("dimension", nbt.String(r.dim))
	out.Set("pos", nbt.IntArray{r.pos.X, r.pos.Y, r.pos.Z})
	out.Set("yaw", nbt.Float(r.yaw))
	out.Set("pitch", nbt.Float(r.pitch))
	if r.forced {
		out.Set("forced", nbt.Byte(1))
	}
	return out
}

func (r respawnPos) store(root nbt.CompoundTag, version int32) {
	for _, key := range []string{
		"respawn", "SpawnX", "SpawnY", "SpawnZ", "SpawnAngle", "SpawnDimension", "SpawnForced",
	} {
		root.Delete(key)
	}
	if version < inlineBlockPosFormatVersion {
		root.Set("SpawnX", nbt.Int(r.pos.X))
		root.Set("SpawnY", nbt.Int(r.pos.Y))
		root.Set("SpawnZ", nbt.Int(r.pos.Z))
		root.Set("SpawnAngle", nbt.Float(r.yaw))
		root.Set("SpawnDimension", nbt.String(r.dim))
		if r.forced {
			root.Set("SpawnForced", nbt.Byte(1))
		}
		return
	}
	if version < playerRespawnDataFixVersion {
		respawn := nbt.Compound{
			"pos":       nbt.IntArray{r.pos.X, r.pos.Y, r.pos.Z},
			"dimension": nbt.String(r.dim),
			"angle":     nbt.Float(r.yaw),
		}
		if r.forced {
			respawn["forced"] = nbt.Byte(1)
		}
		root.Set("respawn", respawn)
		return
	}
	root.Set("respawn", r.compound())
}

func fixPlayerRespawn(root nbt.Compound) {
	version, _ := nbt.Get[nbt.Int](root, "DataVersion")
	if int(version) >= dataVersion {
		return
	}
	if int(version) < inlineBlockPosFormatVersion {
		migrateSpawnFields(root)
		migrateEnteredNether(root)
	}
	if int(version) < playerRespawnDataFixVersion {
		migrateRespawnAngle(root)
	}
}

func migrateSpawnFields(root nbt.Compound) {
	x, xok := nbt.Get[nbt.Int](root, "SpawnX")
	y, yok := nbt.Get[nbt.Int](root, "SpawnY")
	z, zok := nbt.Get[nbt.Int](root, "SpawnZ")
	if !xok || !yok || !zok {
		return
	}
	respawn := nbt.Compound{"pos": nbt.IntArray{int32(x), int32(y), int32(z)}}
	if angle, ok := nbt.Get[nbt.Float](root, "SpawnAngle"); ok {
		respawn["angle"] = nbt.Float(angle)
	}
	if dimension, ok := nbt.Get[nbt.String](root, "SpawnDimension"); ok {
		respawn["dimension"] = nbt.String(dimension)
	}
	if forced, ok := nbt.Get[nbt.Byte](root, "SpawnForced"); ok {
		respawn["forced"] = nbt.Byte(forced)
	}
	for _, key := range []string{"SpawnX", "SpawnY", "SpawnZ", "SpawnAngle", "SpawnDimension", "SpawnForced"} {
		delete(root, key)
	}
	root["respawn"] = respawn
}

func migrateEnteredNether(root nbt.Compound) {
	old, ok := nbt.Get[nbt.Compound](root, "enteredNetherPosition")
	if !ok {
		return
	}
	delete(root, "enteredNetherPosition")
	root["entered_nether_pos"] = nbt.ListOf([]nbt.Tag{
		nbt.Double(nbt.DoubleFieldOr(old, "x", 0)),
		nbt.Double(nbt.DoubleFieldOr(old, "y", 0)),
		nbt.Double(nbt.DoubleFieldOr(old, "z", 0)),
	})
}

func migrateRespawnAngle(root nbt.Compound) {
	respawn, ok := nbt.Get[nbt.Compound](root, "respawn")
	if !ok {
		return
	}
	respawn = maps.Clone(respawn)
	if _, ok := nbt.Get[nbt.String](respawn, "dimension"); !ok {
		respawn["dimension"] = nbt.String(world.DimensionName)
	}
	if _, ok := nbt.Get[nbt.Float](respawn, "yaw"); !ok {
		angle, _ := nbt.Get[nbt.Float](respawn, "angle")
		respawn["yaw"] = nbt.Float(angle)
		respawn["pitch"] = nbt.Float(0)
		delete(respawn, "angle")
	}
	root["respawn"] = respawn
}

func storedRespawn(root nbt.Compound) (respawnPos, bool) {
	compound, ok := nbt.Get[nbt.Compound](root, "respawn")
	if !ok {
		return respawnPos{}, false
	}
	name, ok := nbt.Get[nbt.String](compound, "dimension")
	if !ok {
		return respawnPos{}, false
	}
	pos, ok := nbt.Get[nbt.IntArray](compound, "pos")
	if !ok || len(pos) != 3 {
		return respawnPos{}, false
	}
	yaw, ok := nbt.Get[nbt.Float](compound, "yaw")
	if !ok {
		return respawnPos{}, false
	}
	pitch, ok := nbt.Get[nbt.Float](compound, "pitch")
	if !ok {
		return respawnPos{}, false
	}
	forced, _ := nbt.Get[nbt.Byte](compound, "forced")
	return respawnPos{
		pos:    world.SpawnPos{X: pos[0], Y: pos[1], Z: pos[2]},
		dim:    string(name),
		yaw:    float32(yaw),
		pitch:  float32(pitch),
		forced: forced != 0,
	}, true
}

func boolTag(v bool) nbt.Byte {
	if v {
		return 1
	}
	return 0
}

// Restore under the player-list lock before the connection becomes visible.
func (c *client) restore() {
	stats, err := c.srv.players.loadStats(c.player.UUID)
	if err != nil {
		c.log.Warn("could not load player statistics", "error", err)
	}
	stats.MarkAllDirty()
	c.stats.Store(stats)

	progress, err := c.srv.players.loadAdvancements(c.player.UUID)
	if err != nil {
		c.log.Warn("could not load player advancements", "error", err)
	}
	progress.SetVeto(c.pluginCriterionVeto)
	progress.SetPlayerContext(c.advancementContext)
	c.advancements.Store(progress)

	root, err := c.srv.players.load(c.player.UUID)
	if err != nil {
		c.log.Warn("could not load player data", "error", err)
	}
	if c.srv.plugins != nil {
		c.pluginFirstPlayed, _ = c.srv.pluginPlayedTimes(c.player.UUID, root)
		if c.pluginFirstPlayed.IsZero() {
			c.pluginFirstPlayed = time.Now()
		}
	}
	c.recipeBook.Store(inventory.RecipeBookOf(root))
	if root == nil {
		return
	}
	c.saved = root
	c.loadPostEffects(root)
	tracker, _ := nbt.Get[nbt.Compound](root, "warden_spawn_tracker")
	c.srv.wardenMu.Lock()
	c.wardenTracker = rules.WardenSpawnTrackerFromTag(tracker)
	c.srv.wardenMu.Unlock()
	fixPlayerRespawn(root)
	world.UpgradePlayerData(root)

	loaded := player.LoadInventory(root)
	c.player.Inventory(func(inv *player.Inventory) { *inv = loaded })
	c.resetEquipSent()

	if name, ok := nbt.Get[nbt.String](root, "Dimension"); ok {
		c.dim.Store(c.srv.dimensionByName(string(name)))
	}

	if abilities, ok := nbt.Get[nbt.Compound](root, "abilities"); ok {
		saved := c.abilityState()
		fly, hasFly := nbt.Get[nbt.Float](abilities, "flySpeed")
		walk, hasWalk := nbt.Get[nbt.Float](abilities, "walkSpeed")
		if hasFly {
			saved.flySpeed = float32(fly)
		}
		if hasWalk {
			saved.walkSpeed = float32(walk)
		}
		if hasFly || hasWalk {
			c.abilities.Store(&saved)
		}
		if flying, ok := nbt.Get[nbt.Byte](abilities, "flying"); ok {
			c.flying.Store(flying != 0)
		}
	}

	if spawn, ok := storedRespawn(root); ok {
		c.spawnPoint.Store(&spawn)
	}

	if saved, ok := nbt.Get[nbt.Compound](root, "RootVehicle"); ok {
		c.vehicleOnJoin.Store(&saved)
	}

	if pearls := storedPearlTags(root); pearls != nil {
		c.pearlsOnJoin.Store(&pearls)
	}

	v := c.player.Vitals()
	if mode, ok := nbt.Get[nbt.Int](root, "playerGameType"); ok && mode >= 0 && mode <= 3 {
		v.GameMode = int32(mode)
	}
	if mode, ok := nbt.Get[nbt.Int](root, "previousPlayerGameType"); ok && mode >= 0 && mode <= 3 {
		v.PreviousGameMode, v.HasPreviousGameMode = int32(mode), true
	}
	if loc, ok := nbt.Get[nbt.Compound](root, "LastDeathLocation"); ok {
		dim, okDim := nbt.Get[nbt.String](loc, "dimension")
		pos, okPos := nbt.Get[nbt.IntArray](loc, "pos")
		if okDim && okPos && len(pos) == 3 {
			v.LastDeath = player.DeathLocation{Set: true, Dimension: string(dim), X: pos[0], Y: pos[1], Z: pos[2]}
		}
	}
	if pos, ok := nbt.Get[nbt.IntArray](root, "raid_omen_position"); ok && len(pos) == 3 {
		c.srv.setRaidOmenPosition(c.player.UUID, raid.Pos{X: int(pos[0]), Y: int(pos[1]), Z: int(pos[2])})
	}
	if c.srv.forceGameMode.Load() {
		v.GameMode = c.srv.defaultGameMode.Load()
	}
	if health, ok := nbt.Get[nbt.Float](root, "Health"); ok {
		v.Health = math.Max(float64(health), 0)
	}
	v.Dead = v.Health <= 0
	if food, ok := nbt.Get[nbt.Int](root, "foodLevel"); ok {
		v.Food = int32(math.Min(math.Max(float64(food), 0), rules.MaxFood))
	}
	if sat, ok := nbt.Get[nbt.Float](root, "foodSaturationLevel"); ok {
		v.Saturation = math.Min(math.Max(float64(sat), 0), rules.MaxFood)
	}
	if exhausted, ok := nbt.Get[nbt.Float](root, "foodExhaustionLevel"); ok {
		v.Exhaustion = math.Max(float64(exhausted), 0)
	}
	if timer, ok := nbt.IntField(root, "foodTickTimer"); ok {
		v.FoodTicks = int(timer)
	}
	if air, ok := nbt.IntField(root, "Air"); ok {
		v.AirSupply = int(air)
	}
	if fire, ok := nbt.ShortField(root, "Fire"); ok {
		v.FireTicks = int(fire)
	}
	if cooldown, ok := nbt.IntField(root, "PortalCooldown"); ok {
		c.portalCooldown.Store(max(cooldown, 0))
	}
	v.FallDistance = max(0, nbt.DoubleFieldOr(root, "fall_distance",
		nbt.DoubleFieldOr(root, "FallDistance", 0)))
	if entered, ok := storedVec3(root, "entered_nether_pos"); ok {
		v.EnteredNether = &entered
	}
	var living entity.LivingState
	living.LoadFrom(root)
	v.HurtTime = living.HurtTime
	v.ImpulseGraceTicks = living.ImpulseContextResetGraceTime
	v.DeathTime = int32(living.DeathTime)
	look := c.player.Appearance()
	look.FallFlying = living.FallFlying
	name := customNameOfTag(root)
	look.Name, look.NameVisible = name.wire, name.visible
	look.Silent, look.NoGravity, look.Glowing = nbt.BoolField(root, "Silent"), nbt.BoolField(root, "NoGravity"), nbt.BoolField(root, "Glowing")
	c.fallFlying.Store(living.FallFlying)
	c.player.SetAppearance(look)
	if frozen, ok := nbt.IntField(root, "TicksFrozen"); ok {
		v.TicksFrozen = int(frozen)
	}
	if impact, ok := storedVec3(root, "current_explosion_impact_pos"); ok {
		v.ImpulseImpact = &impact
	}
	v.SpawnExtraParticlesOnFall = nbt.BoolField(root, "spawn_extra_particles_on_fall")
	if progress, ok := nbt.Get[nbt.Float](root, "XpP"); ok && progress > 0 {
		v.ExperienceProgress = float32(progress)
	}
	if level, ok := nbt.Get[nbt.Int](root, "XpLevel"); ok {
		v.ExperienceLevel = int(level)
	}
	if total, ok := nbt.Get[nbt.Int](root, "XpTotal"); ok {
		v.ExperienceTotal = int(total)
	}
	if score, ok := nbt.Get[nbt.Int](root, "Score"); ok {
		v.Score = int32(score)
	}
	seed, _ := nbt.Get[nbt.Int](root, "XpSeed")
	if seed == 0 {
		seed = nbt.Int(int32(c.srv.levelRng.Uint32()))
	}
	c.xpSeed.Store(int32(seed))
	if absorption, ok := nbt.Get[nbt.Float](root, "AbsorptionAmount"); ok {
		v.Absorption = math.Max(float64(absorption), 0)
	}
	c.player.SetTags(tagsOfTag(root))
	if icon, ok := nbt.Get[nbt.Compound](root, "locator_bar_icon"); ok {
		c.player.SetLocatorIcon(player.LocatorIconFromTag(icon))
	}
	if seen, ok := nbt.Get[nbt.Byte](root, "seenCredits"); ok {
		c.player.SetSeenCredits(seen != 0)
	}
	c.player.SetShoulders(shouldersFromTag(root))
	if timer, ok := nbt.ShortField(root, "SleepTimer"); ok {
		c.player.SetSleep(player.Sleep{Ticks: int(timer)})
	}
	if deadOnArrival := v.Dead; deadOnArrival {
		hurtTime, frozen, deathTime := v.HurtTime, v.TicksFrozen, v.DeathTime
		keepInv := c.theWorld().BoolRule(world.RuleKeepInventory)
		v, _ = rules.RespawnVitalsKeeping(v, keepInv, keepInv)
		v.HurtTime, v.TicksFrozen, v.DeathTime = hurtTime, frozen, deathTime
		v.Health = 0
		v.Dead = true
		c.player.SetVitals(v)
	} else {
		c.player.SetVitals(v)
		c.player.UpdateBody(func(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
			if list, ok := nbt.Get[nbt.List](root, "active_effects"); ok {
				*effects = effect.Decode(list)
			}
			if list, ok := nbt.Get[nbt.List](root, "attributes"); ok {
				a.Load(list)
			}
			if st := c.abilities.Load(); st != nil {
				a.SetBase(registry.AttributeMovementSpeed, float64(st.walkSpeed))
			}
			rules.ClampHealth(v, effects, a)
		})
	}

	pos, ok := storedPosition(root)
	if !ok {
		return
	}
	c.player.SetPosition(pos)
	c.log.Debug("restored player", "x", pos.X, "y", pos.Y, "z", pos.Z)
}

func (c *client) savePlayerData(vehicle nbt.Compound, pearls []nbt.Tag) {
	w, ok := c.snapshotPlayerData(vehicle, pearls)
	if !ok {
		return
	}
	if err := c.srv.players.write(w); err != nil {
		c.log.Error("could not save player data", "error", err)
	}
}

func (c *client) snapshotPlayerData(vehicle nbt.Compound, pearls []nbt.Tag) (playerWrite, bool) {
	if c.player == nil {
		return playerWrite{}, false
	}
	state := c.playerSaveState(vehicle, pearls)
	if c.srv.plugins != nil {
		state.Set("golem:first_played", nbt.Long(c.pluginFirstPlayed.UnixMilli()))
		state.Set("golem:last_seen", nbt.Long(c.pluginSeenTime().UnixMilli()))
	}
	w := playerWrite{id: c.player.UUID, seq: c.srv.players.seq.Add(1)}
	var err error
	if w.state, err = nbt.Encode("", state); err != nil {
		c.log.Error("could not save player data", "error", err)
	}
	if stats := c.stats.Load(); stats != nil {
		if w.stats, err = stats.Encode(dataVersion); err != nil {
			c.log.Error("could not save player statistics", "error", err)
		}
	}
	if progress := c.advancements.Load(); progress != nil {
		if w.advancements, err = progress.Encode(dataVersion); err != nil {
			c.log.Error("could not save player advancements", "error", err)
		}
	}
	return w, true
}

func (c *client) savePlayer(vehicle nbt.Compound, pearls []nbt.Tag) {
	if c.player == nil {
		return
	}
	if err := c.closeWindows(false, true, true); err != nil {
		c.log.Debug("closing the window of a departing player failed", "error", err)
	}
	c.awardStat(player.Custom(registry.CustomStatLeaveGame), 1)
	c.savePlayerData(vehicle, pearls)
}

package world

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
	"time"

	"github.com/golem-mc/golem/nbt"
)

const (
	levelDatFile            = "level.dat"
	levelDatBackupFile      = "level.dat_old"
	levelDatTempFile        = "level.dat_tmp"
	levelDatCorruptedPrefix = "level.dat_corrupted_"
)

const (
	DifficultyPeaceful uint8 = 0
	DifficultyEasy     uint8 = 1
	DifficultyNormal   uint8 = 2
	DifficultyHard     uint8 = 3
)

const (
	generatorDefault     = 0
	generatorFlat        = 1
	generatorLargeBiomes = 2
)

type SpawnPos struct {
	X, Y, Z    int32
	Yaw, Pitch float32
}

func (s SpawnPos) normalized() SpawnPos {
	s.Yaw = WrapDegrees(s.Yaw)
	s.Pitch = clampPitch(s.Pitch)
	return s
}

func WrapDegrees(v float32) float32 {
	w := math.Mod(float64(v), 360)
	switch {
	case w >= 180:
		w -= 360
	case w < -180:
		w += 360
	}
	return float32(w)
}

func clampPitch(v float32) float32 {
	return min(max(v, -90), 90)
}

type LevelData struct {
	Spawn      SpawnPos
	SpawnDim   string
	WorldAge   int64
	DayTime    int64
	Rate       float32
	Paused     bool
	Difficulty uint8
	// menu's lock button changes it.
	DifficultyLocked bool
	Hardcore         bool
	Raining          bool
	RainTime         int32
	Thundering       bool
	ThunderTime      int32
	ClearWeatherTime int32
	Seed             int64
	HasSeed          bool
	raw              nbt.Compound
	existed          bool
}

func defaultLevel(name string) *LevelData {
	data := nbt.Compound{
		"SpawnX":           nbt.Int(0),
		"SpawnY":           nbt.Int(GroundLevel),
		"SpawnZ":           nbt.Int(0),
		"GameType":         nbt.Int(1), // creative until the server sets server.properties' gamemode
		"Generator":        nbt.Int(generatorFlat),
		"RandomSeed":       nbt.Long(0),
		"MapFeatures":      nbt.Byte(0),
		"LevelName":        nbt.String(name),
		"Difficulty":       nbt.Byte(DifficultyEasy),
		"DifficultyLocked": nbt.Byte(0),
		"allowCommands":    nbt.Byte(1),
		"initialized":      nbt.Byte(1),
		"DataPacks": nbt.Compound{
			"Enabled": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String("vanilla")}},
			"Disabled": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{
				nbt.String("minecart_improvements"), nbt.String("redstone_experiments"), nbt.String("trade_rebalance"),
			}},
		},
		"Time":                       nbt.Long(0),
		"GameRules":                  nbt.Compound{},
		"WanderingTraderSpawnChance": nbt.Int(25),
		"WanderingTraderSpawnDelay":  nbt.Int(24000),
		"WanderingTraderId":          nbt.IntArray{0, 0, 0, 0},
	}
	return &LevelData{
		Spawn:      SpawnPos{X: 0, Y: GroundLevel, Z: 0},
		raw:        data,
		existed:    false,
		WorldAge:   0,
		DayTime:    0,
		Rate:       1,
		Paused:     false,
		Difficulty: DifficultyEasy,
	}
}

func readLevelFile(dir, name string) (nbt.Compound, error) {
	path := filepath.Join(dir, name)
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
	data, err := io.ReadAll(io.LimitReader(gz, maxLevelDat+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxLevelDat {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxLevelDat)
	}

	_, tag, err := nbt.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	root, ok := tag.(nbt.Compound)
	if !ok {
		return nil, fmt.Errorf("%s root is a %s, want a compound", path, tag.Type())
	}
	dataTag, ok := nbt.Get[nbt.Compound](root, "Data")
	if !ok {
		return nil, fmt.Errorf("%s has no Data compound", path)
	}
	return dataTag, nil
}

func corruptedLevelDatName(now time.Time) string {
	return levelDatCorruptedPrefix + now.Format("2006-01-02_15-04-05")
}

func restoreLevelDatFromBackup(dir string) error {
	data := filepath.Join(dir, levelDatFile)
	backup := filepath.Join(dir, levelDatBackupFile)
	corrupted := filepath.Join(dir, corruptedLevelDatName(time.Now()))
	moved := true
	if err := os.Rename(data, corrupted); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("move broken %s aside: %w", levelDatFile, err)
		}
		moved = false
	}
	if err := os.Rename(backup, data); err != nil {
		if moved {
			if restoreErr := os.Rename(corrupted, data); restoreErr != nil {
				return fmt.Errorf("restore %s: %w (moving the broken file back: %v)", levelDatFile, err, restoreErr)
			}
		}
		return fmt.Errorf("restore %s: %w", levelDatFile, err)
	}
	return nil
}

func LoadLevel(dir string) (*LevelData, error) {
	dataTag, err := readLevelFile(dir, levelDatFile)
	if err != nil {
		backup, backupErr := readLevelFile(dir, levelDatBackupFile)
		switch {
		case backupErr == nil:
			if !errors.Is(err, fs.ErrNotExist) {
				slog.Warn("level.dat is unreadable, reading the backup", "error", err)
			}
			if restoreErr := restoreLevelDatFromBackup(dir); restoreErr != nil {
				slog.Warn("could not restore level.dat from the backup", "error", restoreErr)
			}
			dataTag = backup
		case errors.Is(err, fs.ErrNotExist) && errors.Is(backupErr, fs.ErrNotExist):
			return defaultLevel(""), nil
		case errors.Is(backupErr, fs.ErrNotExist):
			return nil, err
		default:
			return nil, backupErr
		}
	}

	level := &LevelData{raw: dataTag, existed: true,
		Spawn: SpawnPos{X: 0, Y: GroundLevel, Z: 0}}
	if spawn, ok := nbt.Get[nbt.Compound](dataTag, "spawn"); ok {
		if pos, ok := nbt.Get[nbt.IntArray](spawn, "pos"); ok && len(pos) == 3 {
			level.Spawn = SpawnPos{X: pos[0], Y: pos[1], Z: pos[2]}
		}
		if yaw, ok := nbt.Get[nbt.Float](spawn, "yaw"); ok {
			level.Spawn.Yaw = float32(yaw)
		}
		if pitch, ok := nbt.Get[nbt.Float](spawn, "pitch"); ok {
			level.Spawn.Pitch = float32(pitch)
		}
		level.Spawn = level.Spawn.normalized()
		if dim, ok := nbt.Get[nbt.String](spawn, "dimension"); ok {
			level.SpawnDim = string(dim)
		}
	}
	if x, ok := nbt.Get[nbt.Int](dataTag, "SpawnX"); ok {
		level.Spawn.X = int32(x)
	}
	if y, ok := nbt.Get[nbt.Int](dataTag, "SpawnY"); ok {
		level.Spawn.Y = int32(y)
	}
	if z, ok := nbt.Get[nbt.Int](dataTag, "SpawnZ"); ok {
		level.Spawn.Z = int32(z)
	}
	if t, ok := nbt.Get[nbt.Long](dataTag, "Time"); ok {
		level.WorldAge = int64(t)
	}
	if t, ok := nbt.Get[nbt.Long](dataTag, "DayTime"); ok {
		level.DayTime = int64(t)
	}
	level.Rate = 1
	if r, ok := nbt.Get[nbt.Float](dataTag, "ClockRate"); ok {
		level.Rate = float32(r)
	}
	if p, ok := nbt.Get[nbt.Byte](dataTag, "ClockPaused"); ok {
		level.Paused = p != 0
	}
	if seed, err := readWorldGen(dir); err == nil {
		level.Seed, level.HasSeed = seed, true
	} else if seed, ok := worldSeed(dataTag); ok {
		level.Seed, level.HasSeed = seed, true
	}
	// none, so easy stands in. The level.dat keeps difficulty and lock in
	level.Difficulty = DifficultyEasy
	if settings, ok := nbt.Get[nbt.Compound](dataTag, "difficulty_settings"); ok {
		if name, ok := nbt.Get[nbt.String](settings, "difficulty"); ok {
			if d, ok := difficultyByName[string(name)]; ok {
				level.Difficulty = d
			}
		}
		if l, ok := nbt.Get[nbt.Byte](settings, "locked"); ok {
			level.DifficultyLocked = l != 0
		}
		if h, ok := nbt.Get[nbt.Byte](settings, "hardcore"); ok {
			level.Hardcore = h != 0
		}
	}
	if d, ok := nbt.Get[nbt.Byte](dataTag, "Difficulty"); ok && d <= nbt.Byte(DifficultyHard) {
		level.Difficulty = uint8(d)
	}
	if l, ok := nbt.Get[nbt.Byte](dataTag, "DifficultyLocked"); ok {
		level.DifficultyLocked = l != 0
	}
	if h, ok := nbt.Get[nbt.Byte](dataTag, "hardcore"); ok {
		level.Hardcore = h != 0
	}
	if level.Hardcore {
		level.Difficulty = DifficultyHard
	}
	if r, ok := nbt.Get[nbt.Byte](dataTag, "raining"); ok {
		level.Raining = r != 0
	}
	if t, ok := nbt.Get[nbt.Int](dataTag, "rainTime"); ok {
		level.RainTime = int32(t)
	}
	if t, ok := nbt.Get[nbt.Byte](dataTag, "thundering"); ok {
		level.Thundering = t != 0
	}
	if t, ok := nbt.Get[nbt.Int](dataTag, "thunderTime"); ok {
		level.ThunderTime = int32(t)
	}
	if t, ok := nbt.Get[nbt.Int](dataTag, "clearWeatherTime"); ok {
		level.ClearWeatherTime = int32(t)
	}
	level.Spawn.Y = min(max(level.Spawn.Y, worldMinY), worldMinY+worldHeight-1)
	return level, nil
}

func worldSeed(data nbt.Compound) (int64, bool) {
	if settings, ok := nbt.Get[nbt.Compound](data, "WorldGenSettings"); ok {
		if seed, ok := nbt.Get[nbt.Long](settings, "seed"); ok && seed != 0 {
			return int64(seed), true
		}
	}
	if seed, ok := nbt.Get[nbt.Long](data, "RandomSeed"); ok && seed != 0 {
		return int64(seed), true
	}
	return 0, false
}

func (level *LevelData) putSeed(seed int64) {
	if level.raw == nil {
		return
	}
	level.Seed, level.HasSeed = seed, true
	level.raw["RandomSeed"] = nbt.Long(seed)
	settings, ok := nbt.Get[nbt.Compound](level.raw, "WorldGenSettings")
	if !ok {
		settings = nbt.Compound{}
		level.raw["WorldGenSettings"] = settings
	}
	settings["seed"] = nbt.Long(seed)
}

func SaveLevel(dir string, level *LevelData) error {
	if level.raw == nil {
		return fmt.Errorf("level data has no compound to write")
	}
	return writeLevelCompound(dir, level.stamped())
}

func writeLevelCompound(dir string, compound nbt.Compound) error {
	data, err := nbt.Encode("", nbt.Compound{"Data": compound})
	if err != nil {
		return fmt.Errorf("encode level.dat: %w", err)
	}

	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(data); err != nil {
		return fmt.Errorf("compress level.dat: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("compress level.dat: %w", err)
	}

	path := filepath.Join(dir, levelDatFile)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	tmp := filepath.Join(dir, levelDatTempFile)
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if _, err := file.Write(compressed.Bytes()); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync %s: %w", tmp, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	backup := filepath.Join(dir, levelDatBackupFile)
	if err := os.Remove(backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", backup, err)
	}
	if err := os.Rename(path, backup); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		if restoreErr := os.Rename(backup, path); restoreErr != nil {
			return fmt.Errorf("rename %s: %w (restoring %s: %v)", tmp, err, levelDatBackupFile, restoreErr)
		}
		return fmt.Errorf("rename %s: %w", tmp, err)
	}
	return nil
}

const levelStorageVersion = 19133

var difficultyByName = map[string]uint8{
	"peaceful": DifficultyPeaceful, "easy": DifficultyEasy,
	"normal": DifficultyNormal, "hard": DifficultyHard,
}

// an older build of this server wrote it, not vanilla.
func (level *LevelData) olderVersion() bool {
	v, ok := nbt.Get[nbt.Int](level.raw, "DataVersion")
	return ok && v != 0 && v < dataVersion
}

func (level *LevelData) keepsRulesInLevel() bool {
	v, ok := nbt.Get[nbt.Int](level.raw, "DataVersion")
	return ok && v != 0 && v < gameRulesFileVersion
}

func (level *LevelData) stamped() nbt.Compound {
	out := maps.Clone(level.raw)
	out["LastPlayed"] = nbt.Long(time.Now().UnixMilli())
	if old, ok := nbt.Get[nbt.Compound](level.raw, "spawn"); ok {
		spawn := maps.Clone(old)
		spawn["pos"] = nbt.IntArray{level.Spawn.X, level.Spawn.Y, level.Spawn.Z}
		spawn["yaw"] = nbt.Float(level.Spawn.Yaw)
		spawn["pitch"] = nbt.Float(level.Spawn.Pitch)
		if level.SpawnDim != "" {
			spawn["dimension"] = nbt.String(level.SpawnDim)
		}
		out["spawn"] = spawn
	}
	if level.olderVersion() {
		return out
	}
	out["DataVersion"] = nbt.Int(dataVersion)
	out["version"] = nbt.Int(levelStorageVersion)
	out["Version"] = nbt.Compound{
		"Id":       nbt.Int(dataVersion),
		"Name":     nbt.String("26.3"),
		"Series":   nbt.String("main"),
		"Snapshot": nbt.Byte(0),
	}

	if _, ok := out["spawn"]; !ok {
		out["spawn"] = nbt.Compound{
			"dimension": nbt.String(level.spawnDimension()),
			"pos":       nbt.IntArray{level.Spawn.X, level.Spawn.Y, level.Spawn.Z},
			"yaw":       nbt.Float(level.Spawn.Yaw),
			"pitch":     nbt.Float(level.Spawn.Pitch),
		}
	}

	settings := nbt.Compound{}
	if old, ok := nbt.Get[nbt.Compound](level.raw, "difficulty_settings"); ok {
		settings = maps.Clone(old)
	}
	settings["hardcore"] = nbt.Byte(boolByte(level.Hardcore))
	for name, d := range difficultyByName {
		if d == level.Difficulty {
			settings["difficulty"] = nbt.String(name)
		}
	}
	settings["locked"] = nbt.Byte(boolByte(level.DifficultyLocked))
	out["difficulty_settings"] = settings
	return out
}

const maxLevelDat = 1 << 20

func (w *World) Difficulty() uint8 {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return t.level.Difficulty
}

// lock).
func (w *World) DifficultyLocked() bool {
	t := w.timeWorld()
	t.timeMu.Lock()
	defer t.timeMu.Unlock()
	return t.level.DifficultyLocked
}

// ChangeDifficulty is SetDifficulty for the options menu, refused while locked
func (w *World) ChangeDifficulty(d uint8) bool {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if w.level.DifficultyLocked {
		return false
	}
	w.applyDifficulty(d)
	return true
}

func (w *World) SetDifficultyLocked(locked bool) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.DifficultyLocked = locked
}

func (w *World) SetDifficulty(d uint8) {
	w = w.timeWorld()
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.applyDifficulty(d)
}

func (w *World) applyDifficulty(d uint8) {
	if d > DifficultyHard || w.level.Hardcore {
		d = DifficultyHard
	}
	w.level.Difficulty = d
	w.refreshSpawnEnemies()
}

func (w *World) SetDefaultDifficulty(d uint8) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if w.level.existed || w.level.DifficultyLocked {
		return
	}
	if d > DifficultyHard || w.level.Hardcore {
		d = DifficultyHard
	}
	w.level.Difficulty = d
}

// locked, no weather advance, noon. The caller sets the spectator default
func (w *World) SetupDebugLevel() {
	w.timeMu.Lock()
	w.level.Difficulty = DifficultyPeaceful
	w.level.DifficultyLocked = true
	w.refreshSpawnEnemies()
	w.timeMu.Unlock()
	w.SetBoolRule(RuleAdvanceWeather, false)
	w.MoveClockToMarker(OverworldClock, 6000, 24000)
}

func (w *World) SetGameType(mode int32) { w.setRaw("GameType", nbt.Int(mode)) }

func (w *World) SetLevelName(name string) { w.setRaw("LevelName", nbt.String(name)) }

func (w *World) setRaw(key string, v nbt.Tag) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if w.level.raw == nil {
		w.level.raw = nbt.Compound{}
	}
	w.level.raw[key] = v
}

func (w *World) Hardcore() bool {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.Hardcore
}

func (w *World) SetDefaultHardcore(h bool) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if w.level.existed {
		return
	}
	w.level.Hardcore = h
	if h {
		w.level.Difficulty = DifficultyHard
	}
}

func (w *World) HasSeed() bool {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.HasSeed
}

func (w *World) SeedValue() int64 {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.Seed
}

func (w *World) SetSpawn(pos SpawnPos) { w.SetSpawnIn(pos, DimensionName) }

func (w *World) SetSpawnIn(pos SpawnPos, dimension string) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	w.level.Spawn = pos
	w.level.SpawnDim = dimension
	if w.level.raw != nil {
		w.level.raw["SpawnX"] = nbt.Int(pos.X)
		w.level.raw["SpawnY"] = nbt.Int(pos.Y)
		w.level.raw["SpawnZ"] = nbt.Int(pos.Z)
		w.level.raw["SpawnAngle"] = nbt.Float(pos.Yaw)
	}
}

func (w *World) SpawnIn() (SpawnPos, string) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	return w.level.Spawn, w.level.spawnDimension()
}

func (w *World) RainingAt(x, y, z int32) bool {
	return w.precipitationOn(x, y, z) == precipRain
}

func (w *World) PrecipitatesAt(x, y, z int32) bool {
	return w.precipitationOn(x, y, z) != precipNone
}

func (w *World) precipitationOn(x, y, z int32) precipitation {
	if !w.IsRaining() || w.SkyLightAt(x, y, z) != 15 || w.motionBlockingHeight(x, z) >= y {
		return precipNone
	}
	return w.precipitationAt(x, y, z)
}

func (w *World) MotionBlockingHeight(x, z int32) int32 { return w.motionBlockingHeight(x, z) }

func (w *World) motionBlockingHeight(x, z int32) int32 {
	empty := w.dim.minY - 1
	pos := ChunkPos{X: ChunkOf(float64(x)), Z: ChunkOf(float64(z))}
	lx, lz := x&15, z&15

	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok || loaded.motion == nil {
		return empty
	}
	return loaded.motion[lx][lz]
}

func (w *World) motionHeight(c *Chunk, lx, lz int32) int32 {
	return w.motionHeightFrom(c, lx, lz, worldMinY+worldHeight-1)
}

func (w *World) motionHeightFrom(c *Chunk, lx, lz, from int32) int32 {
	for y := from; y >= worldMinY; {
		s := &c.sections[(y-worldMinY)/sectionSize]
		if s.isUniform(airState) {
			y = worldMinY + (y-worldMinY)/sectionSize*sectionSize - 1
			continue
		}
		if motionBlockingByState[c.BlockAt(lx, y, lz)] {
			return y
		}
		y--
	}
	return w.dim.minY - 1
}

func (w *World) primeMotion(c *Chunk) *[16][16]int32 {
	motion := new([16][16]int32)
	for lx := range int32(16) {
		for lz := range int32(16) {
			motion[lx][lz] = w.motionHeight(c, lx, lz)
		}
	}
	return motion
}

var motionBlockingByState = func() [65536]bool {
	var m [65536]bool
	for state := range m {
		m[state] = blocksMotionInHeightmap(uint16(state))
	}
	return m
}()

func blocksMotionInHeightmap(state uint16) bool {
	return fluidHolding(state).kind != fluidNone || heightmapSolid(state)
}

func (w *World) MonstersBurn(x, y, z float64) bool {
	if l := &w.tickEnvironment[envMonstersBurn]; l.hasBiome {
		return w.envValueAt(l, x, y, z) != 0
	}
	return w.envCached().monstersBurn
}

func (w *World) PiglinsZombify(x, y, z float64) bool {
	if l := &w.tickEnvironment[envPiglinsZombify]; l.hasBiome {
		return w.envValueAt(l, x, y, z) != 0
	}
	return w.envCached().piglinsZombify
}

func (w *World) SkyDarken() int {
	return w.envCached().skyDarken
}

func (w *World) skyDarkenNow() int {
	return int(float32(15) - w.envValue(&w.skyLight, ""))
}

func (w *World) HasSkyLight() bool {
	return w.dim.skyLight
}

func (w *World) BrightOutside() bool {
	return !w.dim.fixedTime && w.SkyDarken() < 4
}

func (w *World) DarkOutside() bool {
	return !w.dim.fixedTime && !w.BrightOutside()
}

func (w *World) MaxLocalRawLightAt(x, y, z int32) uint8 {
	return w.rawBrightnessAt(x, y, z, w.SkyDarken())
}

func (w *World) MoonPhase() int {
	w.timeMu.Lock()
	dayTime := w.clock(OverworldClock).total
	w.timeMu.Unlock()
	return int(dayTime / ticksPerDay % 8)
}

func (w *World) AmbientLight() float32 {
	return w.dim.ambientLight
}

func (w *World) WakeUpFromSleep(clock string) {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	overworld := w.clock(clock)
	overworld.total += ticksPerDay - overworld.total%ticksPerDay
	overworld.fractional = 0
	w.timeWorld().envSeq.Add(1)
}

// lock. Clocks and weather go to world_clocks.dat and weather.dat.
func (w *World) syncLevelData() nbt.Compound {
	w.timeMu.Lock()
	defer w.timeMu.Unlock()
	if w.level.raw == nil {
		return nil
	}
	w.level.raw["Time"] = nbt.Long(w.level.WorldAge)
	w.level.raw["Difficulty"] = nbt.Byte(w.level.Difficulty)
	w.level.raw["DifficultyLocked"] = nbt.Byte(boolByte(w.level.DifficultyLocked))
	for _, key := range [...]string{"raining", "rainTime", "thundering", "thunderTime", "clearWeatherTime"} {
		delete(w.level.raw, key)
	}
	if w.rules != nil && w.level.keepsRulesInLevel() {
		rulesToLevel(w.rules, w.level.raw)
	}
	return w.level.stamped()
}

func (w *World) SnowGolemMelts(x, y, z int32) bool {
	return w.envValue(w.tickEnvLayers(envSnowGolemMelts), w.NoiseBiome(x, y, z).Name()) != 0
}

func (w *World) SnowLayerSurvives(x, y, z int32) bool {
	return w.Survives(x, y, z, snowByLayers[1])
}

func (w *World) IsAirAt(x, y, z int32) bool {
	return IsKnownAirState(w.BlockAt(x, y, z))
}

func (w *World) AirIn(box [6]float64) bool {
	cell := func(lo, hi float64) (int32, int32) {
		return int32(math.Floor(lo)), int32(math.Floor(hi))
	}
	x0, x1 := cell(box[0], box[3])
	y0, y1 := cell(box[1], box[4])
	z0, z1 := cell(box[2], box[5])
	for _, s := range w.BlocksIn(x0, y0, z0, x1, y1, z1, nil) {
		if !IsKnownAirState(s) {
			return false
		}
	}
	return true
}

func (w *World) MobGriefing() bool { return w.BoolRule(RuleMobGriefing) }

func (w *World) MaxEntityCramming() int32 { return w.IntRule(RuleMaxCramming) }

func (level *LevelData) spawnDimension() string {
	if level.SpawnDim == "" {
		return DimensionName
	}
	return level.SpawnDim
}

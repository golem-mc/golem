package server

import (
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

const (
	movementOnGround = 0x01

	movementHorizontalCollision = 0x02
)

var errSwitchToConfig = errors.New("switch to configuration")

func (c *client) play() (bool, error) {
	c.conn.State = protocol.StatePlay
	c.waitingForSwitchToConfig.Store(false)
	c.leaving.Store(false)
	c.announced.Store(false)
	c.chunkFillSent.Store(false)
	c.awaitingRespawn.Store(false)
	c.bodyGone.Store(false)
	c.deadHealthPending.Store(false)
	c.holdsDropped.Store(false)
	c.wonGame.Store(false)
	c.pendingAck.Store(-1)
	c.chatDecoder = nil
	c.chatMu.Lock()
	c.nextChatIndex = 0
	c.chatAcks = chatsecurity.Validator{}
	c.chatMu.Unlock()
	c.chunkMu.Lock()
	c.chunkClosed = false
	c.chunkMu.Unlock()

	if !c.srv.beginJoin() {
		return false, c.disconnect(errShutdownRefusal, errShutdownRefusal.reason)
	}
	endJoin := sync.OnceFunc(c.srv.endJoin)
	defer endJoin()

	spawnDim, spawnPos := c.srv.worldSpawn()
	c.dim.Store(spawnDim)
	spawn := c.srv.adjustSpawnLocation(spawnDim.w, spawnPos)
	c.player = &player.Player{
		Profile:  c.profile,
		EntityID: c.srv.nextEntity(),
	}
	c.permLevel.Store(int32(c.srv.ops.Level(c.profile.UUID)))
	c.player.SetVitals(rules.FreshVitals(c.srv.defaultGameMode.Load()))
	c.trackMu.Lock()
	c.sentFire = false
	c.sentAir = rules.MaxAirSupply
	c.sentFrozen = 0
	c.sentArrows = 0
	c.sentStingers = 0
	c.sentScore = 0
	c.trackMu.Unlock()
	c.xpSeed.Store(0)
	c.loadTicks.Store(clientLoadTicks)
	c.player.SetPosition(player.Position{
		X: float64(spawn.X) + 0.5,
		Y: float64(spawn.Y),
		Z: float64(spawn.Z) + 0.5,
	})
	c.player.SetAppearance(player.Appearance{SkinParts: c.skinParts, LeftHanded: c.leftHanded})
	c.out = c.startMailbox()
	defer c.out.stop()

	c.keepAlive = &keepAliveTicker{}
	c.resetLastAction()

	others, err := c.srv.addPlayer(c)
	endJoin()
	if err != nil {
		c.player = nil
		message := protocol.Text{Translate: "multiplayer.disconnect.server_full"}
		if refusal, ok := errors.AsType[*joinRefusal](err); ok {
			message = refusal.reason
		}
		return false, c.disconnect(err, message)
	}
	c.worldLeaveMu.Lock()
	c.inWorld = true
	c.worldLeaveMu.Unlock()
	c.pluginReady.Store(true)

	if c.srv.plugins != nil {
		c.setPluginConnectionPhase(protocol.StatePlay, false)
	}
	oldName, cached := c.srv.usercache.nameOf(c.profile.UUID)
	if !cached {
		oldName = c.profile.Name
	}
	c.srv.usercache.add(c.profile)

	if err := c.join(others); err != nil {
		return false, err
	}

	c.out.release()
	c.sendPluginChannels()
	c.keepAlive.start(c.srv.keepAliveClock())

	c.log.Info(c.joinLine())
	c.log.Debug("player joined", "entityId", c.player.EntityID, "players", c.srv.PlayerCount())
	c.announced.Store(true)
	if !c.pluginJoin(oldName) {
		if strings.EqualFold(c.profile.Name, oldName) {
			c.log.Info(announcementText(joinedMessage, c.player.Name))
			c.srv.broadcastExcept(c, protocol.IDPlaySystemChat, announcementPayload(joinedMessage, c.DisplayName()))
		} else {
			c.log.Info(announcementText(joinedRenamedMessage, c.player.Name, oldName))
			c.srv.broadcastExcept(c, protocol.IDPlaySystemChat, announcementPayload(joinedRenamedMessage, c.DisplayName(), oldName))
		}
	}
	c.srv.mgmt.PlayerJoined(c.player.Profile)
	c.srv.updateSleepingPlayerList()

	if err := c.writePacket(protocol.IDPlayGameEvent, "game event", gameEventStartWaitingPayload()); err != nil {
		return false, err
	}

	if err := c.sendTickingState(); err != nil {
		return false, err
	}
	if err := c.sendTickingStep(); err != nil {
		return false, err
	}

	if err := c.sendBossBars(); err != nil {
		return false, err
	}

	if err := c.writePacket(protocol.IDPlayContainerContent, "container content", c.playerInventoryPayload()); err != nil {
		return false, err
	}
	if c.player.Vitals().Dead {
		c.deadHealthPending.Store(true)
	} else if err := c.writeHealth(); err != nil {
		return false, err
	}

	c.startChunkSender()
	defer c.closeChunkSender()
	c.sendChunksAsync() // the initial fill

	err = c.readLoop(c.keepAlive)
	if errors.Is(err, errSwitchToConfig) {
		c.player = nil
		return true, nil
	}
	return false, err
}

func (c *client) leave() {
	c.removePlayerFromWorld(true)
}

func (c *client) removePlayerFromWorld(disconnecting bool) {
	c.worldLeaveMu.Lock()
	defer c.worldLeaveMu.Unlock()
	if !c.inWorld || c.player == nil {
		return
	}
	c.inWorld = false
	announced := c.announced.Swap(false)
	var quitMessage *protocol.Text
	var quitHandled bool
	if announced {
		quitMessage, quitHandled = c.pluginQuit()
	}
	c.pluginReady.Store(false)
	if disconnecting {
		c.log.Info(c.player.Name + " lost connection: " + c.disconnectText())
	}
	// Hold leaveMu across departure so shutdown cannot close the worlds during the save.
	c.srv.leaveMu.RLock()
	defer c.srv.leaveMu.RUnlock()
	if c.srv.worldsClosed {
		c.log.Warn("not saving a player who left after the worlds closed", "player", c.player.Name)
		return
	}
	c.stopSleeping(true, false)
	// Mark leaving before taking entities so a concurrent save cannot overwrite the departure.
	if c.srv.plugins != nil {
		c.pluginQuitAt.Store(time.Now().UnixMilli())
		c.pluginMu.Lock()
		clear(c.pluginCookies)
		clear(c.pluginPacks)
		c.pluginMu.Unlock()
		c.clearPluginAttachments()
	}
	c.leaving.Store(true)
	c.srv.chatOrderMu.Lock()
	c.chatSession = nil
	c.chatReady = false
	c.srv.chatOrderMu.Unlock()
	c.saveMu.Lock()
	vehicle := c.savedVehicle(true)
	pearls := c.srv.takePearlsForLeave(c)
	c.savePlayer(vehicle, pearls)
	c.saveMu.Unlock()
	c.dismountBoat(false)
	c.dismountMob(false)
	c.dismountMinecart(false)
	c.dismountCushion(false)
	c.clearDigStage()
	c.srv.removePlayer(c)
	c.srv.updateSleepingPlayerList()
	c.srv.forgetObserver(c)
	c.srv.forgetWaypoints(c, c.theWorld())
	c.log.Debug("player left", "players", c.srv.PlayerCount())
	if announced {
		if !quitHandled {
			c.announce(leftMessage)
		} else if quitMessage != nil {
			c.srv.broadcast(protocol.IDPlaySystemChat, systemChatPayload(*quitMessage, false))
		}
		c.srv.mgmt.PlayerLeft(c.player.Profile)
	}
	if !quitHandled {
		c.log.Info(announcementText(leftMessage, c.player.Name))
	} else if quitMessage != nil {
		c.log.Info(systemChatLogPrefix + quitMessage.Plain())
	}
	if c.srv.leaveWaitSeam != nil {
		c.srv.leaveWaitSeam()
	}
	var saves sync.WaitGroup
	c.forgetChunks(&saves)
	saves.Wait()
}

func (c *client) switchToConfig() bool {
	if !c.joined() || !c.waitingForSwitchToConfig.CompareAndSwap(false, true) {
		return false
	}
	c.closeChunkSender()
	c.removePlayerFromWorld(false)
	if m := c.out; m != nil {
		m.stop()
		m.writing.Lock()
		m.mu.Lock()
		clear(m.queue)
		m.queue = nil
		m.queued = 0
		m.mu.Unlock()
		err := c.conn.WritePacket(protocol.IDPlayStartConfiguration, nil)
		m.writing.Unlock()
		if err != nil {
			c.conn.Close()
			return false
		}
	}
	return true
}

func (s *Server) loggableAddr(a net.Addr) string {
	if a == nil {
		return "local"
	}
	if !s.Config.LogIPs {
		return "IP hidden"
	}
	return "/" + a.String()
}

func (c *client) joinLine() string {
	addr := c.srv.loggableAddr(c.conn.RemoteAddr())
	pos := c.player.Position()
	return fmt.Sprintf("%s[%s] logged in with entity id %d at (%s, %s, %s)",
		c.player.Name, addr, c.player.EntityID,
		javaDouble(pos.X), javaDouble(pos.Y), javaDouble(pos.Z))
}

func (c *client) disconnectText() string {
	if reason := c.disconnectReason.Load(); reason != nil {
		return reason.Plain()
	}
	return protocol.Text{Translate: "multiplayer.disconnect.generic"}.Plain()
}

func javaDouble(f float64) string {
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s
}

// Preserve the client's join packet order.
func (c *client) join(others []*client) error {
	if err := c.sendLoginPlay(); err != nil {
		return err
	}
	if err := c.sendDifficulty(); err != nil {
		return err
	}
	if err := c.sendAbilities(); err != nil {
		return err
	}
	if err := c.sendHeldItem(); err != nil {
		return err
	}
	if err := c.sendExperience(); err != nil {
		return err
	}
	if err := c.sendUpdateRecipes(); err != nil {
		return err
	}
	if err := c.sendOpLevel(); err != nil {
		return err
	}
	if err := c.sendJoiningCommands(); err != nil {
		return err
	}
	if err := c.sendRecipeBookSettings(); err != nil {
		return err
	}
	if err := c.sendRecipeBookAdd(); err != nil {
		return err
	}
	if err := c.sendScoreboard(); err != nil {
		return err
	}
	if err := c.syncPosition(); err != nil {
		return err
	}
	if !c.transferred {
		if err := c.sendServerData(); err != nil {
			return err
		}
	}
	if err := c.sendPlayerInfo(others); err != nil {
		return err
	}
	if err := c.sendWorldEntities(true); err != nil {
		return err
	}
	if err := c.sendInitializeBorder(); err != nil {
		return err
	}
	if err := c.sendUpdateTime(); err != nil {
		return err
	}
	if err := c.sendSpawnPosition(); err != nil {
		return err
	}
	if err := c.sendWeather(c.dimension().w); err != nil {
		return err
	}
	if err := c.sendActiveEffects(); err != nil {
		return err
	}
	if err := c.sendPostEffects(); err != nil {
		return err
	}
	return nil
}

func (c *client) playerInventoryPayload() []byte {
	var payload []byte
	c.player.Inventory(func(inv *player.Inventory) {
		inv.CanCraftRecipe = c.canCraftRecipe
		inv.MapScalable = c.srv.maps.Scalable
		inv.ScaleMap = c.srv.maps.Scaled
		inv.MapState = c.srv.maps.State
		inv.LockMap = c.srv.maps.Locked
		payload = inv.ContainerContent()
	})
	return payload
}

func (c *client) sendLoginPlay() error {
	dim := c.dimension()
	return c.write(protocol.IDPlayLogin, "login (play)", func(b *protocol.Buffer) {
		b.PutI32(c.player.EntityID)
		b.PutBool(c.srv.world.Hardcore())
		c.srv.dimensionPayloads(b)
		b.PutVarInt(c.srv.maxPlayers.Load())
		b.PutVarInt(c.srv.viewDistance.Load())
		b.PutVarInt(c.srv.simulationDistance.Load())
		b.PutBool(c.theWorld().BoolRule(world.RuleReducedDebug))
		b.PutBool(!c.theWorld().BoolRule(world.RuleImmediateRespawn))
		b.PutBool(c.theWorld().BoolRule(world.RuleLimitedCrafting))
		b.PutVarInt(dim.typeID)
		b.PutString(dim.name)
		putSpawnInfo(b, c.srv.world, c.player.Vitals())
		b.PutVarInt(0) // portal cooldown
		b.PutVarInt(dim.w.SeaLevel())
		b.PutBool(c.srv.Config.OnlineMode)
		b.PutBool(c.srv.Config.AdvertisesSecureChat())
	})
}

func (c *client) sendUpdateTime() error {
	if s := c.sky.Load(); s != nil && s.time != nil {
		return c.writePacket(protocol.IDPlayUpdateTime, "update time", c.playerTimePayload(*s.time))
	}
	return c.writePacket(protocol.IDPlayUpdateTime, "update time",
		updateTimePayload(c.theWorld(), c.theWorld().Clocks()...))
}

func (c *client) sendDifficulty() error {
	return c.writePacket(protocol.IDPlayDifficulty, "change difficulty",
		difficultyPayload(c.theWorld().Difficulty(), c.theWorld().DifficultyLocked()))
}

func (c *client) sendOpLevel() error {
	return c.writePacket(protocol.IDPlayEntityEvent, "entity event",
		entityEventPayload(c.player.EntityID, uint8(protocol.EntityStatusOpLevelBase+c.PermLevel())))
}

func (c *client) sendAbilities() error {
	return c.writePacket(protocol.IDPlayAbilities, "player abilities", c.abilitiesPayload())
}

func (c *client) sendSpawnPosition() error {
	if t := c.compassTarget.Load(); t != nil {
		return c.writePacket(protocol.IDPlaySpawnPosition, "set default spawn position", spawnPayload(t.dim, t.pos))
	}
	return c.writePacket(protocol.IDPlaySpawnPosition, "set default spawn position",
		c.srv.spawnPositionPayload())
}

func (s *Server) spawnPositionPayload() []byte {
	dim, spawn := s.worldSpawn()
	return spawnPayload(dim.name, spawn)
}

func spawnPayload(dim string, spawn world.SpawnPos) []byte {
	var b protocol.Buffer
	b.PutString(dim)
	b.PutPosition(spawn.X, spawn.Y, spawn.Z)
	b.PutF32(spawn.Yaw)
	b.PutF32(spawn.Pitch)
	return b.Bytes()
}

func (s *Server) broadcastSpawnPosition() {
	s.broadcast(protocol.IDPlaySpawnPosition, s.spawnPositionPayload())
}

func (c *client) syncPosition() error {
	return c.writePacket(protocol.IDPlaySyncPosition, "synchronize player position",
		c.placeAt(c.player.Position()))
}

const (
	teleportRelativeX           = 0x01
	teleportRelativeY           = 0x02
	teleportRelativeZ           = 0x04
	teleportRelativeYaw         = 0x08
	teleportRelativePitch       = 0x10
	teleportRelativeDeltaX      = 0x20
	teleportRelativeDeltaY      = 0x40
	teleportRelativeDeltaZ      = 0x80
	teleportRelativeRotateDelta = 0x100
)

func syncPositionMovePayload(move command.Move, teleportID int32) []byte {
	flags := teleportFlags(move)
	var b protocol.Buffer
	b.PutVarInt(teleportID)
	b.PutF64(moveAxis(move.RelX, move.Offset.X, move.Pos.X))
	b.PutF64(moveAxis(move.RelY, move.Offset.Y, move.Pos.Y))
	b.PutF64(moveAxis(move.RelZ, move.Offset.Z, move.Pos.Z))
	b.PutF64(0) // velocity
	b.PutF64(0)
	b.PutF64(0)
	b.PutF32(moveAxis(move.RelYaw, move.Offset.Yaw, move.Pos.Yaw))
	b.PutF32(moveAxis(move.RelPitch, move.Offset.Pitch, move.Pos.Pitch))
	b.PutI32(flags)
	return b.Bytes()
}

func teleportFlags(move command.Move) int32 {
	var flags int32
	if move.RelX {
		flags |= teleportRelativeX
	}
	if move.RelY {
		flags |= teleportRelativeY
	}
	if move.RelZ {
		flags |= teleportRelativeZ
	}
	if move.DeltaX {
		flags |= teleportRelativeDeltaX
	}
	if move.DeltaY {
		flags |= teleportRelativeDeltaY
	}
	if move.DeltaZ {
		flags |= teleportRelativeDeltaZ
	}
	if move.RotateDelta {
		flags |= teleportRelativeRotateDelta
	}
	if move.RelYaw {
		flags |= teleportRelativeYaw
	}
	if move.RelPitch {
		flags |= teleportRelativePitch
	}
	return flags
}

func playerLookAtPayload(fromEyes bool, x, y, z float64) []byte {
	var b protocol.Buffer
	putLookAtHead(&b, fromEyes, x, y, z, false)
	return b.Bytes()
}

func playerLookAtEntityPayload(fromEyes bool, x, y, z float64, id int32, toEyes bool) []byte {
	var b protocol.Buffer
	putLookAtHead(&b, fromEyes, x, y, z, true)
	b.PutVarInt(id)
	b.PutVarInt(lookAtAnchor(toEyes)) // the entity's own anchor
	return b.Bytes()
}

func putLookAtHead(b *protocol.Buffer, fromEyes bool, x, y, z float64, entity bool) {
	b.PutVarInt(lookAtAnchor(fromEyes))
	b.PutF64(x)
	b.PutF64(y)
	b.PutF64(z)
	b.PutBool(entity)
}

func lookAtAnchor(eyes bool) int32 {
	if eyes {
		return 1
	}
	return 0
}

func moveAxis[T float32 | float64](relative bool, offset, absolute T) T {
	if relative {
		return offset
	}
	return absolute
}

func finite(values ...float64) bool {
	for _, v := range values {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

const (
	maxPositionXZ = 30_000_000
	maxPositionY  = 20_000_000
)

func containsInvalidValues(x, y, z float64, yaw, pitch float32) bool {
	return math.IsNaN(x) || math.IsNaN(y) || math.IsNaN(z) ||
		!finite(float64(yaw), float64(pitch))
}

func clampHorizontal(v float64) float64 {
	return math.Max(-maxPositionXZ, math.Min(maxPositionXZ, v))
}

func clampVertical(v float64) float64 {
	return math.Max(-maxPositionY, math.Min(maxPositionY, v))
}

func (c *client) invalidPlayerMovement() error {
	return c.disconnect(
		fmt.Errorf("invalid player movement from %s", c.player.Name),
		protocol.Text{Translate: "multiplayer.disconnect.invalid_player_movement"})
}

func inWorld(x, y, z float64) bool {
	return finite(x, y, z) &&
		math.Abs(x) <= maxPositionXZ &&
		math.Abs(y) <= maxPositionY &&
		math.Abs(z) <= maxPositionXZ
}

func (c *client) readLoop(keepAlive *keepAliveTicker) error {
	for {
		if err := c.srv.armReadDeadline(c); err != nil {
			return err
		}

		packetID, data, err := c.conn.ReadPacket()
		if err != nil {
			if reason := keepAlive.failure(); reason != nil {
				return reason
			}
			if err := c.readFailure(err); err != nil {
				return err
			}
			continue
		}
		if err := c.handlePlayPacket(packetID, data, keepAlive); err != nil {
			return err
		}
	}
}

func (c *client) handlePlayPacket(packetID int32, data []byte, keepAlive *keepAliveTicker) error {
	r := protocol.NewReader(data)
	if c.waitingForSwitchToConfig.Load() {
		if packetID != protocol.IDPlayAckConfiguration {
			return nil
		}
		if r.Remaining() != 0 {
			return c.disconnect(
				fmt.Errorf("packet 0x%02X carried %d bytes past its fields", packetID, r.Remaining()),
				playExtraBytes(packetID, r.Remaining()))
		}
		return errSwitchToConfig
	}
	dispatch := func() error { return c.dispatchPlayPacket(packetID, r, keepAlive) }
	var err error
	switch packetID {
	case protocol.IDPlayClientCommandIn, protocol.IDPlayTeleportToEntity, protocol.IDPlaySpectatorAction:
		if runtime := c.srv.plugins; runtime != nil && (c.srv.pluginCommands.active.Load() || runtime.Has(pluginruntime.PlayerCommandSend)) {
			if !runtime.Call(func() { err = dispatch() }) {
				return errors.New("server stopping")
			}
		} else {
			err = dispatch()
		}
	default:
		err = dispatch()
	}
	if err != nil {
		return err
	}
	if r.Err() == nil && r.Remaining() != 0 {
		return c.disconnect(
			fmt.Errorf("packet 0x%02X carried %d bytes past its fields", packetID, r.Remaining()),
			playExtraBytes(packetID, r.Remaining()))
	}
	return nil
}

func (c *client) dispatchPlayPacket(packetID int32, r *protocol.Reader, keepAlive *keepAliveTicker) error {
	if c.isIdleResetPacket(packetID) {
		c.resetLastAction()
	}
	switch packetID {
	case protocol.IDPlayKeepAliveIn:
		return c.handleKeepAliveAnswer(keepAlive, r)

	case protocol.IDPlayPosition:
		return c.handlePosition(r)

	case protocol.IDPlayPositionAndRotation:
		return c.handlePositionAndRotation(r)

	case protocol.IDPlayRotation:
		return c.handleRotation(r)

	case protocol.IDPlayMovementFlags:
		return c.handleMovementFlags(r)

	case protocol.IDPlayMoveVehicleIn:
		return c.handleMoveVehicle(r)

	case protocol.IDPlayPaddleBoatIn:
		return c.handlePaddleBoat(r)

	case protocol.IDPlayAttackIn:
		return c.handleAttack(r)

	case protocol.IDPlayBundleItemSelected:
		return c.handleBundleItemSelected(r)

	case protocol.IDPlayBlockEntityTagQuery:
		return c.handleBlockEntityTagQuery(r)

	case protocol.IDPlayEntityTagQuery:
		return c.handleEntityTagQuery(r)

	case protocol.IDPlayInteractIn:
		return c.handleInteract(r)

	case protocol.IDPlayClientCommandIn:
		return c.handleClientCommand(r)

	case protocol.IDPlayChangeDifficultyIn:
		return c.handleChangeDifficulty(r)

	case protocol.IDPlayLockDifficulty:
		return c.handleLockDifficulty(r)

	case protocol.IDPlayChangeGameMode:
		return c.handleChangeGameMode(r)

	case protocol.IDPlayCreativeSlot:
		return c.handleCreativeSlot(r)

	case protocol.IDPlayEditBook:
		return c.handleEditBook(r)

	case protocol.IDPlayContainerButtonClickIn:
		return c.handleContainerButtonClick(r)

	case protocol.IDPlayClickContainer:
		return c.handleClickContainer(r)

	case protocol.IDPlayCloseContainerIn:
		return c.handleCloseContainer(r)

	case protocol.IDPlayContainerSlotStateChanged:
		return c.handleContainerSlotStateChanged(r)

	case protocol.IDPlayRenameItemIn:
		return c.handleRenameItem(r)

	case protocol.IDPlaySelectTradeIn:
		return c.handleSelectTrade(r)

	case protocol.IDPlaySetBeaconIn:
		return c.handleSetBeaconEffect(r)

	case protocol.IDPlaySetCommandBlockIn:
		return c.handleSetCommandBlock(r)
	case protocol.IDPlaySetCommandMinecartIn:
		return c.handleSetCommandMinecart(r)

	case protocol.IDPlayJigsawGenerateIn:
		return c.handleJigsawGenerate(r)
	case protocol.IDPlaySetJigsawBlockIn:
		return c.handleSetJigsawBlock(r)
	case protocol.IDPlaySetStructureBlockIn:
		return c.handleSetStructureBlock(r)
	case protocol.IDPlaySetTestBlockIn:
		return c.handleSetTestBlock(r)
	case protocol.IDPlayTestInstanceBlockActionIn:
		return c.handleTestInstanceBlockAction(r)

	case protocol.IDPlaySetGameRuleIn:
		return c.handleSetGameRule(r)

	case protocol.IDPlaySignUpdateIn:
		return c.handleSignUpdate(r)

	case protocol.IDPlayPlaceRecipe:
		return c.handlePlaceRecipe(r)

	case protocol.IDPlayRecipeBookChangeSettings:
		return c.handleRecipeBookChangeSettings(r)

	case protocol.IDPlayRecipeBookSeenRecipe:
		return c.handleRecipeBookSeenRecipe(r)

	case protocol.IDPlaySeenAdvancements:
		return c.handleSeenAdvancements(r)

	case protocol.IDPlayUseItem:
		return c.handleUseItem(r)

	case protocol.IDPlayUseItemOn:
		return c.handleUseItemOn(r)

	case protocol.IDPlayPickItemFromBlock:
		return c.handlePickItemFromBlock(r)

	case protocol.IDPlayPickItemFromEntity:
		return c.handlePickItemFromEntity(r)

	case protocol.IDPlayPlayerAction:
		return c.handlePlayerAction(r)

	case protocol.IDPlayHeldItemIn:
		return c.handleHeldItemChange(r)

	case protocol.IDPlayPunch:
		return c.handleSwingArm(r)

	case protocol.IDPlaySpectatorAction:
		return c.handleSpectatorAction(r)

	case protocol.IDPlayTeleportToEntity:
		return c.handleTeleportToEntity(r)

	case protocol.IDPlayPlayerInput:
		return c.handlePlayerInput(r)

	case protocol.IDPlayPlayerAbilitiesIn:
		return c.handlePlayerAbilities(r)

	case protocol.IDPlayPlayerCommand:
		return c.handlePlayerCommand(r)

	case protocol.IDPlayChatCommand:
		return c.handleChatCommand(r, false, "chat_command")

	case protocol.IDPlaySignedChatCommand:
		return c.handleChatCommand(r, true, "chat_command_signed")

	case protocol.IDPlayChatMessage:
		return c.handleChat(r)

	case protocol.IDPlayCommandSuggestion:
		return c.handleCommandSuggestion(r)

	case protocol.IDPlayPingRequest:
		timestamp := r.ReadI64()
		if err := r.Err(); err != nil {
			return c.decodeFailure("ping_request", err)
		}
		var b protocol.Buffer
		b.PutI64(timestamp)
		c.sendImmediate(protocol.IDPlayPingResponse, b.Bytes())

	case protocol.IDPlayClientInformation:
		if err := c.handleClientInformation(r); err != nil {
			return err
		}
		// Let the chunk sender update its sets under chunkMu.
		c.sendChunksAsync()

	case protocol.IDPlayCustomClickAction:
		return c.handleCustomClick(r)
	case protocol.IDPlayPluginMessageIn:
		return c.logPluginMessage(r)

	case protocol.IDPlayDebugSubscriptionRequest:
		return c.handleDebugSubscriptionRequest(r)

	case protocol.IDPlayCookieResponse:
		return c.handlePluginCookie(r)

	case protocol.IDPlayLoaded:
		c.log.Debug("client finished loading the world")
		c.loadTicks.Store(0)

	case protocol.IDPlayClientTickEnd:
		c.player.EndMovementTick()

	case protocol.IDPlayConfirmTeleport:
		return c.handleAcceptTeleport(r)

	case protocol.IDPlayChunkBatchReceived:
		return c.handleChunkBatchReceived(r)

	case protocol.IDPlayResourcePackIn:
		return c.handleResourcePackResponse(r)

	case protocol.IDPlayPong:
		r.ReadI32()
		if err := r.Err(); err != nil {
			return c.decodeFailure("pong", err)
		}

	case protocol.IDPlayChatAck:
		return c.handleChatAck(r)

	case protocol.IDPlayPlayerSession:
		return c.handleChatSession(r)

	case protocol.IDPlayAckConfiguration:
		if r.Remaining() != 0 {
			return c.disconnect(
				fmt.Errorf("packet 0x%02X carried %d bytes past its fields", packetID, r.Remaining()),
				playExtraBytes(packetID, r.Remaining()))
		}
		return c.disconnect(
			fmt.Errorf("client acknowledged config, but none was requested"),
			protocol.Text{
				Translate: "disconnect.genericReason",
				With:      []protocol.Text{{Text: "Internal Exception: java.lang.IllegalStateException: Client acknowledged config, but none was requested"}},
			})

	default:
		return c.handleUnhandledPlay(packetID, r)
	}
	return nil
}

const maxServerboundPlayID = protocol.IDPlayCustomClickAction

func (c *client) handleUnhandledPlay(packetID int32, r *protocol.Reader) error {
	if packetID < 0 || packetID > maxServerboundPlayID {
		return c.disconnect(
			fmt.Errorf("play packet id 0x%02X is not a serverbound play packet", packetID),
			badPacketID(packetID))
	}
	c.log.Debug("ignoring play packet", "id", packetID)
	r.Rest()
	return nil
}

func badPacketID(id int32) protocol.Text {
	return protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: fmt.Sprintf(
			"Internal Exception: io.netty.handler.codec.DecoderException: Received unknown packet id %d", id)}},
	}
}

func extraBytes(state, packet, class string, extra int) protocol.Text {
	return protocol.Text{
		Translate: "disconnect.genericReason",
		With: []protocol.Text{{Text: fmt.Sprintf(
			"Internal Exception: io.netty.handler.codec.DecoderException: java.io.IOException: Packet %s/serverbound/minecraft:%s (%s) was larger than I expected, found %d bytes extra whilst reading packet serverbound/minecraft:%s",
			state, packet, class, extra, packet)}},
	}
}

func playExtraBytes(id int32, extra int) protocol.Text {
	p := playPackets[id]
	return extraBytes("play", p.name, p.class, extra)
}

var playPackets = map[int32]struct{ name, class string }{
	protocol.IDPlayConfirmTeleport:           {"accept_teleportation", "ServerboundAcceptTeleportationPacket"},
	protocol.IDPlayAttackIn:                  {"attack", "ServerboundAttackPacket"},
	protocol.IDPlayBundleItemSelected:        {"bundle_item_selected", "ServerboundSelectBundleItemPacket"},
	protocol.IDPlayBlockEntityTagQuery:       {"block_entity_tag_query", "ServerboundBlockEntityTagQueryPacket"},
	protocol.IDPlayEntityTagQuery:            {"entity_tag_query", "ServerboundEntityTagQueryPacket"},
	protocol.IDPlayChatAck:                   {"chat_ack", "ServerboundChatAckPacket"},
	protocol.IDPlayChatCommand:               {"chat_command", "ServerboundChatCommandPacket"},
	protocol.IDPlaySignedChatCommand:         {"chat_command_signed", "ServerboundChatCommandSignedPacket"},
	protocol.IDPlayChatMessage:               {"chat", "ServerboundChatPacket"},
	protocol.IDPlayPlayerSession:             {"chat_session_update", "ServerboundChatSessionUpdatePacket"},
	protocol.IDPlayChunkBatchReceived:        {"chunk_batch_received", "ServerboundChunkBatchReceivedPacket"},
	protocol.IDPlayClientCommandIn:           {"client_command", "ServerboundClientCommandPacket"},
	protocol.IDPlayClientTickEnd:             {"client_tick_end", "ServerboundClientTickEndPacket"},
	protocol.IDPlayClientInformation:         {"client_information", "ServerboundClientInformationPacket"},
	protocol.IDPlayCommandSuggestion:         {"command_suggestion", "ServerboundCommandSuggestionPacket"},
	protocol.IDPlayAckConfiguration:          {"configuration_acknowledged", "ServerboundConfigurationAcknowledgedPacket"},
	protocol.IDPlayContainerButtonClickIn:    {"container_button_click", "ServerboundContainerButtonClickPacket"},
	protocol.IDPlayClickContainer:            {"container_click", "ServerboundContainerClickPacket"},
	protocol.IDPlayCloseContainerIn:          {"container_close", "ServerboundContainerClosePacket"},
	protocol.IDPlayContainerSlotStateChanged: {"container_slot_state_changed", "ServerboundContainerSlotStateChangedPacket"},
	protocol.IDPlayCookieResponse:            {"cookie_response", "ServerboundCookieResponsePacket"},
	protocol.IDPlayCustomClickAction:         {"custom_click_action", "ServerboundCustomClickActionPacket"},
	protocol.IDPlayPluginMessageIn:           {"custom_payload", "ServerboundCustomPayloadPacket"},
	protocol.IDPlayDebugSubscriptionRequest:  {"debug_subscription_request", "ServerboundDebugSubscriptionRequestPacket"},
	protocol.IDPlayEditBook:                  {"edit_book", "ServerboundEditBookPacket"},
	protocol.IDPlayInteractIn:                {"interact", "ServerboundInteractPacket"},
	protocol.IDPlayKeepAliveIn:               {"keep_alive", "ServerboundKeepAlivePacket"},
	protocol.IDPlayPosition:                  {"move_player_pos", "Pos"},
	protocol.IDPlayPositionAndRotation:       {"move_player_pos_rot", "PosRot"},
	protocol.IDPlayRotation:                  {"move_player_rot", "Rot"},
	protocol.IDPlayMovementFlags:             {"move_player_status_only", "StatusOnly"},
	protocol.IDPlayMoveVehicleIn:             {"move_vehicle", "ServerboundMoveVehiclePacket"},
	protocol.IDPlayPaddleBoatIn:              {"paddle_boat", "ServerboundPaddleBoatPacket"},
	protocol.IDPlayPickItemFromBlock:         {"pick_item_from_block", "ServerboundPickItemFromBlockPacket"},
	protocol.IDPlayPickItemFromEntity:        {"pick_item_from_entity", "ServerboundPickItemFromEntityPacket"},
	protocol.IDPlayPingRequest:               {"ping_request", "ServerboundPingRequestPacket"},
	protocol.IDPlayPlaceRecipe:               {"place_recipe", "ServerboundPlaceRecipePacket"},
	protocol.IDPlayPlayerAbilitiesIn:         {"player_abilities", "ServerboundPlayerAbilitiesPacket"},
	protocol.IDPlayPlayerAction:              {"player_action", "ServerboundPlayerActionPacket"},
	protocol.IDPlayPlayerCommand:             {"player_command", "ServerboundPlayerCommandPacket"},
	protocol.IDPlayPlayerInput:               {"player_input", "ServerboundPlayerInputPacket"},
	protocol.IDPlayLoaded:                    {"player_loaded", "ServerboundPlayerLoadedPacket"},
	protocol.IDPlayResourcePackIn:            {"resource_pack", "ServerboundResourcePackPacket"},
	protocol.IDPlayPong:                      {"pong", "ServerboundPongPacket"},
	protocol.IDPlayRenameItemIn:              {"rename_item", "ServerboundRenameItemPacket"},
	protocol.IDPlayRecipeBookChangeSettings:  {"recipe_book_change_settings", "ServerboundRecipeBookChangeSettingsPacket"},
	protocol.IDPlayRecipeBookSeenRecipe:      {"recipe_book_seen_recipe", "ServerboundRecipeBookSeenRecipePacket"},
	protocol.IDPlaySeenAdvancements:          {"seen_advancements", "ServerboundSeenAdvancementsPacket"},
	protocol.IDPlaySelectTradeIn:             {"select_trade", "ServerboundSelectTradePacket"},
	protocol.IDPlaySetBeaconIn:               {"set_beacon", "ServerboundSetBeaconPacket"},
	protocol.IDPlaySetCommandBlockIn:         {"set_command_block", "ServerboundSetCommandBlockPacket"},
	protocol.IDPlaySetCommandMinecartIn:      {"set_command_minecart", "ServerboundSetCommandMinecartPacket"},
	protocol.IDPlayJigsawGenerateIn:          {"jigsaw_generate", "ServerboundJigsawGeneratePacket"},
	protocol.IDPlaySetJigsawBlockIn:          {"set_jigsaw_block", "ServerboundSetJigsawBlockPacket"},
	protocol.IDPlaySetStructureBlockIn:       {"set_structure_block", "ServerboundSetStructureBlockPacket"},
	protocol.IDPlaySetTestBlockIn:            {"set_test_block", "ServerboundSetTestBlockPacket"},
	protocol.IDPlaySetGameRuleIn:             {"set_game_rule", "ServerboundSetGameRulePacket"},
	protocol.IDPlayHeldItemIn:                {"set_carried_item", "ServerboundSetCarriedItemPacket"},
	protocol.IDPlayCreativeSlot:              {"set_creative_mode_slot", "ServerboundSetCreativeModeSlotPacket"},
	protocol.IDPlaySignUpdateIn:              {"sign_update", "ServerboundSignUpdatePacket"},
	protocol.IDPlaySpectatorAction:           {"spectator_action", "ServerboundSpectatorActionPacket"},
	protocol.IDPlayTestInstanceBlockActionIn: {"test_instance_block_action", "ServerboundTestInstanceBlockActionPacket"},
	protocol.IDPlayTeleportToEntity:          {"teleport_to_entity", "ServerboundTeleportToEntityPacket"},
	protocol.IDPlayPunch:                     {"punch", "ServerboundPunchPacket"},
	protocol.IDPlayUseItemOn:                 {"use_item_on", "ServerboundUseItemOnPacket"},
	protocol.IDPlayUseItem:                   {"use_item", "ServerboundUseItemPacket"},
}

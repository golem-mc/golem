package server

import (
	"log/slog"
	"net"
	"reflect"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/chatsecurity"
	"github.com/golem-mc/golem/internal/server/command"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
	"github.com/google/uuid"
)

func (c *client) enqueueChatRelay(fn func()) {
	done := make(chan struct{})
	c.chatRelayDone = done
	c.srv.plugins.Enqueue(func() { defer close(done); fn() })
}

// awaitChatRelay waits without holding locks needed by listeners or renderers.
func (c *client) awaitChatRelay() error {
	if c.chatRelayDone == nil {
		return nil
	}
	select {
	case <-c.chatRelayDone:
		c.chatRelayDone = nil
		return nil
	case <-c.srv.stopping:
		return net.ErrClosed
	}
}

func (s *Server) pluginChat(sender *client, content string, signed *chatsecurity.Message) {
	p := pluginPlayer{c: sender}
	if !p.IsValid() || sender.kicked.Load() {
		return
	}
	event := &plugin.PlayerChatEvent{Player: p, Message: content}
	for _, c := range s.chatRecipients() {
		event.Recipients = append(event.Recipients, pluginPlayer{c: c})
	}
	s.plugins.Fire(event)
	if !event.Cancelled() {
		name := sender.DisplayName()
		changed := signed == nil || event.Message != content || event.Format != nil
		if event.Format != nil {
			fallback := protocol.Text{Translate: chatDecorations[chatType], With: []protocol.Text{name, {Text: event.Message}}}
			line := renderPluginChat(event.Format, event.Player, plugin.Plain(event.Message), event.Player, fallback)
			slog.Info(line.Plain(), protocol.LogComponentKey, line)
		} else {
			s.logChatMessage(chatType, name, protocol.Text{Text: event.Message}, !changed && signed.Signature() != nil)
		}
		type delivery struct {
			c    *client
			text protocol.Text
		}
		var deliveries []delivery
		seen := make(map[*client]bool, len(event.Recipients))
		for _, recipient := range event.Recipients {
			viewer, ok := recipient.(pluginPlayer)
			if !ok || viewer.c.srv != s || !viewer.IsValid() || !viewer.c.acceptsChatMessages() || seen[viewer.c] {
				continue
			}
			seen[viewer.c] = true
			text := protocol.Text{Translate: chatDecorations[chatType], With: []protocol.Text{name, {Text: event.Message}}}
			if event.Format != nil {
				text = renderPluginChat(event.Format, event.Player, plugin.Plain(event.Message), viewer, text)
			}
			deliveries = append(deliveries, delivery{viewer.c, text})
		}
		s.chatOrderMu.Lock()
		for _, d := range deliveries {
			if changed {
				if d.c.sendOutboundIn(nil, outbound{id: protocol.IDPlaySystemChat, data: systemChatPayload(d.text, false), playerChat: true}) {
					d.c.out.signal()
				}
			} else {
				d.c.sendVerifiedChat(chatType, name, *signed, protocol.Text{Text: event.Message}, nil)
			}
		}
		s.chatOrderMu.Unlock()
	}
	if signed != nil {
		sender.detectChatRateSpam()
	}
}

func (s *Server) pluginBroadcast(text *protocol.Text) bool {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.BroadcastMessage) {
		return true
	}
	msg, _ := pluginText(*text)
	event := &plugin.BroadcastMessageEvent{Message: pluginruntime.CloneText(msg)}
	s.plugins.Fire(event)
	if event.Cancelled() {
		return false
	}
	if !reflect.DeepEqual(msg, event.Message) {
		*text = pluginProtocolText(event.Message)
	}
	return true
}

func (s *Server) pluginSay(kind string, sender, resolved protocol.Text, message *chatsecurity.Message, enqueue func(func())) bool {
	if kind != "minecraft:say_command" || s.plugins == nil || !s.plugins.Has(pluginruntime.BroadcastMessage) {
		return false
	}
	enqueue(func() {
		original := protocol.Text{Translate: chatDecorations[kind], With: []protocol.Text{sender, resolved}}
		text := original
		if !s.pluginBroadcast(&text) {
			return
		}
		if reflect.DeepEqual(original, text) {
			s.relayCommandChat(kind, sender, message, resolved)
			return
		}
		slog.Info(text.Plain(), protocol.LogComponentKey, text)
		payload := systemChatPayload(text, false)
		for _, c := range s.chatRecipients() {
			if c.sendOutboundIn(nil, outbound{id: protocol.IDPlaySystemChat, data: payload, playerChat: true}) {
				c.out.signal()
			}
		}
	})
	return true
}

func bindPluginEvent(event plugin.Event, api plugin.Server) func() {
	host := api.(*pluginHost)
	bind := func(w *plugin.World) { *w = bindHandle(*w, host) }
	switch e := event.(type) {
	case *plugin.PlayerCommandEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerCommandSendEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerChatEvent:
		e.Player = bindHandle(e.Player, host)
		for i, recipient := range e.Recipients {
			e.Recipients[i] = bindHandle(recipient, host)
		}
		return func() {
			if format := e.Format; format != nil {
				e.Format = func(sender plugin.Player, message plugin.Text, viewer plugin.Player) plugin.Text {
					return format(bindHandle(sender, host), message, bindHandle(viewer, host))
				}
			}
		}
	case *plugin.WorldLoadEvent:
		bind(&e.World)
	case *plugin.WorldUnloadEvent:
		bind(&e.World)
	case *plugin.WorldSaveEvent:
		bind(&e.World)
	case *plugin.SpawnChangeEvent:
		bind(&e.World)
		bind(&e.Previous.World)
	case *plugin.TimeSkipEvent:
		bind(&e.World)
	case *plugin.ChunkLoadEvent:
		e.Chunk = bindHandle(e.Chunk, host)
	case *plugin.ChunkUnloadEvent:
		e.Chunk = bindHandle(e.Chunk, host)
	case *plugin.ChunkPopulateEvent:
		e.Chunk = bindHandle(e.Chunk, host)
	case *plugin.LootGenerateEvent:
		bind(&e.World)
	case *plugin.PortalCreateEvent:
		bind(&e.World)
	case *plugin.WeatherChangeEvent:
		bind(&e.World)
	case *plugin.LightningStrikeEvent:
		bind(&e.World)
		e.Lightning = bindHandle(e.Lightning, host)
	case *plugin.EntityDamageEvent:
		e.Entity = bindHandle(e.Entity, host)
		bindPluginSource(&e.Source, host)
	case *plugin.ItemDespawnEvent:
		e.Item = bindHandle(e.Item, host)
	case *plugin.EntityDropItemEvent:
		e.Entity, e.Item = bindHandle(e.Entity, host), bindHandle(e.Item, host)
	case *plugin.EntityRemoveEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.ExplosionPrimeEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityExplodeEvent:
		e.Entity = bindHandle(e.Entity, host)
		for i := range e.Blocks {
			bind(&e.Blocks[i].World)
		}
	case *plugin.EntityBreedEvent:
		e.Mother, e.Father, e.Breeder = bindHandle(e.Mother, host), bindHandle(e.Father, host), bindHandle(e.Breeder, host)
	case *plugin.PiglinBarterEvent:
		e.Piglin = bindHandle(e.Piglin, host)
	case *plugin.HangingPlaceEvent:
		e.Entity, e.Player = bindHandle(e.Entity, host), bindHandle(e.Player, host)
		bind(&e.Block.World)
	case *plugin.EntityTransformEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityChangeBlockEvent:
		e.Entity = bindHandle(e.Entity, host)
		bind(&e.Block.World)
	case *plugin.EntityBreakDoorEvent:
		e.Entity = bindHandle(e.Entity, host)
		bind(&e.Block.World)
	case *plugin.PlayerPickupArrowEvent:
		e.Player, e.Arrow = bindHandle(e.Player, host), bindHandle(e.Arrow, host)
	case *plugin.EntityCombustEvent:
		e.Entity, e.ByEntity = bindHandle(e.Entity, host), bindHandle(e.ByEntity, host)
		if e.ByBlock != nil {
			bind(&e.ByBlock.World)
		}
	case *plugin.HangingBreakEvent:
		e.Entity, e.Remover = bindHandle(e.Entity, host), bindHandle(e.Remover, host)
	case *plugin.VillagerCareerChangeEvent:
		e.Villager = bindHandle(e.Villager, host)
	case *plugin.VillagerAcquireTradeEvent:
		e.Villager = bindHandle(e.Villager, host)
	case *plugin.PlayerTradeEvent:
		e.Player, e.Merchant = bindHandle(e.Player, host), bindHandle(e.Merchant, host)
	case *plugin.RaidEvent:
		bind(&e.World)
		e.Player = bindHandle(e.Player, host)
		for i := range e.Winners {
			e.Winners[i] = bindHandle(e.Winners[i], host)
		}
	case *plugin.ItemMergeEvent:
		e.Item, e.Target = bindHandle(e.Item, host), bindHandle(e.Target, host)
	case *plugin.FoodLevelChangeEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.EntityRegainHealthEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityResurrectEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityDeathEvent:
		e.Entity = bindHandle(e.Entity, host)
		bindPluginSource(&e.Source, host)
	case *plugin.PlayerDeathEvent:
		e.Player = bindHandle(e.Player, host)
		e.Entity = e.Player
		bindPluginSource(&e.Source, host)
	case *plugin.SheepDyeWoolEvent:
		e.Sheep, e.Player = bindHandle(e.Sheep, host), bindHandle(e.Player, host)
	case *plugin.ProjectileLaunchEvent:
		e.Projectile = bindHandle(e.Projectile, host)
	case *plugin.EntityPotionEffectEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.PotionSplashEvent:
		e.Potion = bindHandle(e.Potion, host)
	case *plugin.LingeringPotionSplashEvent:
		e.Potion = bindHandle(e.Potion, host)
	case *plugin.EntityKnockbackEvent:
		e.Entity, e.Pusher = bindHandle(e.Entity, host), bindHandle(e.Pusher, host)
	case *plugin.PlayerLeashEntityEvent:
		e.Player, e.Entity, e.Holder = bindHandle(e.Player, host), bindHandle(e.Entity, host), bindHandle(e.Holder, host)
	case *plugin.EntityInteractEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntitySpawnEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityTargetEvent:
		e.Entity, e.Target = bindHandle(e.Entity, host), bindHandle(e.Target, host)
	case *plugin.ProjectileHitEvent:
		e.Projectile, e.Hit.Entity = bindHandle(e.Projectile, host), bindHandle(e.Hit.Entity, host)
	case *plugin.PlayerEggThrowEvent:
		e.Player, e.Egg = bindHandle(e.Player, host), bindHandle(e.Egg, host)
	case *plugin.ExpBottleEvent:
		e.Bottle = bindHandle(e.Bottle, host)
	case *plugin.VehicleEvent:
		e.Vehicle, e.Entity = bindHandle(e.Vehicle, host), bindHandle(e.Entity, host)
	case *plugin.VehicleMoveEvent:
		e.Vehicle = bindHandle(e.Vehicle, host)
	case *plugin.EntityMoveEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityMountEvent:
		e.Entity, e.Vehicle = bindHandle(e.Entity, host), bindHandle(e.Vehicle, host)
	case *plugin.EntityDismountEvent:
		e.Entity, e.Vehicle = bindHandle(e.Entity, host), bindHandle(e.Vehicle, host)
	case *plugin.CreeperPowerEvent:
		e.Creeper = bindHandle(e.Creeper, host)
	case *plugin.SlimeSplitEvent:
		if m, ok := e.Slime.(pluginMobEntity); ok {
			base := pluginEntity{host: host, id: m.id}
			e.Slime = pluginMobEntity{pluginEntity: base, livingOps: livingOps{base}, mobOps: mobOps{base}}
		}
	case *plugin.EntityTameEvent:
		e.Entity, e.Owner = bindHandle(e.Entity, host), bindHandle(e.Owner, host)
	case *plugin.EntityToggleGlideEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityEnterLoveModeEvent:
		e.Entity, e.Player = bindHandle(e.Entity, host), bindHandle(e.Player, host)
	case *plugin.EntityAirChangeEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.EntityShootBowEvent:
		e.Entity = bindHandle(e.Entity, host)
	case *plugin.PlayerJoinEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerQuitEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerKickEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerLoginEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerConfigureEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerClientSettingsEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerResourcePackStatusEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.PlayerCustomClickEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.InventoryOpenEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.InventoryCloseEvent:
		e.Player = bindHandle(e.Player, host)
	case *plugin.InventoryClickEvent:
		e.Player = bindHandle(e.Player, host)
	}
	return nil
}

func bindHandle[T any](v T, host *pluginHost) T {
	var bound any
	liveOr := func(id uuid.UUID, rebound any) any {
		if body, ok := host.entityByUUID(id, ""); ok {
			return host.pluginEntityOf(body)
		}
		return rebound
	}
	switch h := any(v).(type) {
	case pluginConnectionPlayer:
		h.host = host
		bound = h
	case pluginPlayer:
		h.host = host
		bound = h
	case pluginWorld:
		h.host = host
		bound = h
	case pluginChunk:
		h.world.host = host
		bound = h
	case pluginPotion:
		h.host = host
		bound = h
	case pluginItemEntity:
		h.host = host
		bound = h
	case pluginLivingEntity:
		id := h.id
		h.host, h.e.host = host, host
		bound = h
		if list := (worldScope{srv: host.srv}).Entities(command.EntityQuery{UUID: &id, IncludeDead: true}); len(list) > 0 {
			bound = host.pluginEntityOf(list[0])
		}
	case pluginRemoved:
		h.host = host
		bound = liveOr(h.id, h)
	case pluginEntity:
		h.host = host
		bound = liveOr(h.id, h)
	case interface{ hostless() pluginEntity }:
		bound = liveOr(h.hostless().id, nil)
	}
	if t, ok := bound.(T); ok {
		return t
	}
	return v
}

func renderPluginChat(format func(plugin.Player, plugin.Text, plugin.Player) plugin.Text, sender plugin.Player, message plugin.Text, viewer plugin.Player, fallback protocol.Text) (text protocol.Text) {
	text = fallback
	defer func() {
		if failure := recover(); failure != nil {
			slog.Error("Error in chat renderer", "error", failure)
		}
	}()
	return pluginProtocolText(format(sender, message, viewer))
}

func (h *pluginHost) enqueueBroadcast(msg plugin.Text) {
	text := pluginProtocolText(msg)
	h.srv.plugins.Enqueue(func() {
		if h.srv.pluginBroadcast(&text) {
			h.srv.broadcastSystemMessage(text)
		}
	})
}

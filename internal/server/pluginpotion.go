package server

import (
	"github.com/google/uuid"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/entity"
	"github.com/golem-mc/golem/internal/server/pluginruntime"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

type pendingSplash struct {
	mob   int32
	id    uuid.UUID
	c     *client
	scale float64
	src   instantSource
}

func (p pendingSplash) pluginHandle(s *Server) plugin.LivingEntity {
	if p.c != nil {
		return pluginPlayer{host: s.pluginAdapter, c: p.c}
	}
	if body, ok := s.pluginAdapter.entityByUUID(p.id, ""); ok {
		l, _ := s.pluginAdapter.pluginEntityOf(body).(plugin.LivingEntity)
		return l
	}
	return nil
}

// Call with all server locks released.
func (s *Server) resolveSplash(br thrownBreak) {
	shl := br.potion
	if !shl.splash || s.plugins == nil || !s.plugins.Has(pluginruntime.PotionSplash) {
		return
	}
	pending := shl.pending
	shl.pending = nil
	handles := make([]plugin.LivingEntity, len(pending))
	affected := make(map[plugin.LivingEntity]float64, len(pending))
	for i, p := range pending {
		if handles[i] = p.pluginHandle(s); handles[i] != nil {
			affected[handles[i]] = p.scale
		}
	}
	e := &plugin.PotionSplashEvent{Potion: potionHandle(br), Item: pluginStack(shl.stack), Affected: affected}
	s.firePluginEvent(e)
	if e.Cancelled() {
		return
	}
	dim := s.dimensionOfWorld(br.w)
	for i, p := range pending {
		scale, ok := e.Affected[handles[i]]
		if handles[i] == nil || !ok || scale <= 0 {
			continue
		}
		landing := splashLanding(shl.brewed, scale, shl.durationScale)
		if len(landing) == 0 {
			continue
		}
		if p.c != nil {
			if !p.c.player.Vitals().Dead {
				shl.players = append(shl.players, splashPlayerTell{c: p.c, effects: landing, scale: scale, src: p.src})
			}
			continue
		}
		s.mobsMu.Lock()
		if m := dim.mobs.byUUID[p.id]; m != nil && m.Alive() {
			hits, changes := landMobEffects(dim, br.w, m, landing, scale, br.x, br.z, p.src)
			shl.instantHurts = append(shl.instantHurts, hits...)
			if tell, ok := mobEffectTell(dim, m, changes); ok {
				shl.mobs = append(shl.mobs, tell)
			}
		}
		shl.protection = append(shl.protection, s.takeMobProtection()...)
		s.mobsMu.Unlock()
	}
}

func (s *Server) lingeringAllowed(br thrownBreak) bool {
	if s.plugins == nil || !s.plugins.Has(pluginruntime.LingeringPotionSplash) {
		return true
	}
	e := &plugin.LingeringPotionSplashEvent{Potion: potionHandle(br), Item: pluginStack(br.potion.stack)}
	s.firePluginEvent(e)
	return !e.Cancelled()
}

type pluginPotion struct {
	pluginRemoved
	owner uuid.UUID
}

func potionHandle(br thrownBreak) pluginPotion {
	typ := registry.EntityTypeSplashPotion
	if br.kind == entity.ThrownLingeringPotion {
		typ = registry.EntityTypeLingeringPotion
	}
	return pluginPotion{id: br.uuid, typ: typ, owner: br.owner}
}

func (p pluginPotion) Shooter() (plugin.Entity, bool) {
	if p.owner == uuid.Nil || p.host == nil {
		return nil, false
	}
	body, ok := p.host.entityByUUID(p.owner, "")
	if !ok {
		return nil, false
	}
	return p.host.pluginEntityOf(body), true
}

func (p pluginPotion) SetShooter(plugin.Entity) {}

type heldCloudApply struct {
	it      *cloudEntity
	dim     *dimension
	wt      *cloudWorldTargets
	reached []entity.CloudTarget
	ids     []uuid.UUID
}

// The caller holds the mob lock.
func (s *Server) holdCloudApply(it *cloudEntity, dim *dimension, wt *cloudWorldTargets, reached []entity.CloudTarget) heldCloudApply {
	h := heldCloudApply{it: it, dim: dim, wt: wt, reached: reached, ids: make([]uuid.UUID, len(reached))}
	for i, t := range reached {
		if m := wt.mobsByID[t.EntityID]; m != nil {
			if ent := dim.mobs.book[m]; ent != nil {
				h.ids[i] = ent.uuid
			}
		}
	}
	return h
}

// Call with all server locks released.
func (s *Server) applyHeldClouds(held []heldCloudApply, lnd *cloudLanding) {
	for _, h := range held {
		var affected []plugin.LivingEntity
		handles := make([]plugin.LivingEntity, len(h.reached))
		for i, t := range h.reached {
			if c := h.wt.clientsByID[t.EntityID]; c != nil {
				handles[i] = pluginPlayer{host: s.pluginAdapter, c: c}
			} else if h.ids[i] != uuid.Nil {
				if body, ok := s.pluginAdapter.entityByUUID(h.ids[i], ""); ok {
					handles[i], _ = s.pluginAdapter.pluginEntityOf(body).(plugin.LivingEntity)
				}
			}
			if handles[i] != nil {
				affected = append(affected, handles[i])
			}
		}
		e := &plugin.AreaEffectCloudApplyEvent{Cloud: pluginEntity{host: s.pluginAdapter, id: h.it.uuid}, Affected: affected}
		for _, in := range h.it.cloud.Effects {
			e.Effects = append(e.Effects, *pluginEffectPtr(&in))
		}
		if h.it.ownerUUID != uuid.Nil {
			e.Source = pluginEntity{host: s.pluginAdapter, id: h.it.ownerUUID}
		}
		s.firePluginEvent(e)
		left := make(map[plugin.LivingEntity]bool, len(e.Affected))
		if !e.Cancelled() {
			for _, l := range e.Affected {
				left[l] = true
			}
		}
		s.lockTick(&s.mobsMu)
		var kept []entity.CloudTarget
		for i, t := range h.reached {
			switch {
			case t.Type == protocol.EntityTypeMannequin, handles[i] != nil && left[handles[i]]:
				if m := h.wt.mobsByID[t.EntityID]; m == nil || m.Alive() {
					kept = append(kept, t)
				}
			}
		}
		lnd.land(h.it, h.dim, h.wt, kept)
		lnd.protection = append(lnd.protection, s.takeMobProtection()...)
		s.unlockTick(&s.mobsMu)
	}
}

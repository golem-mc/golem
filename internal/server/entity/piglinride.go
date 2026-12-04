package entity

const (
	piglinRideStartMin = 200
	piglinRideStartMax = 800
	piglinRideMin      = 200
	piglinRideMax      = 600
	piglinRideReach    = 8.0
	piglinMountReach   = 1.0
	piglinMountSpeed   = 0.8
)

type rideState struct {
	rideIn   int
	ride     int32
	rideLeft int
}

func (m *Mob) rideStep(t *tickView) {
	r := &m.barter.rideState
	if r.rideLeft > 0 {
		r.rideLeft--
		if r.rideLeft == 0 {
			r.ride = 0
		}
	}
	if !m.IsBaby() {
		return
	}
	if r.ride == 0 && m.ridesBaby() {
		m.getOffMount(t)
	}
	idle := m.TargetID == 0 && m.barter.retreat == 0 && m.barter.admiring == 0 && !m.celebrating()
	if !idle || r.ride != 0 {
		return
	}
	if r.rideIn == 0 {
		r.rideIn = piglinRideStartMin + m.Rand.Intn(piglinRideStartMax-piglinRideStartMin+1) - 1
		return
	}
	if r.rideIn--; r.rideIn != 0 {
		return
	}
	var best *Mob
	bd := 0.0
	for _, o := range t.others {
		if o.Type != TypeHoglin || !o.IsBaby() || !o.Alive() || !m.sees(t, o) {
			continue
		}
		if d := Dist2(m.X, m.Y, m.Z, o.X, o.Y, o.Z); best == nil || d < bd {
			best, bd = o, d
		}
	}
	if best != nil {
		r.ride = best.ID
		r.rideLeft = piglinRideMin + m.Rand.Intn(piglinRideMax-piglinRideMin+1)
	}
}

func (m *Mob) ridesBaby() bool {
	v := m.Vehicle
	return m.IsBaby() && v != nil && (v.Type == TypeHoglin || v.Type == TypePiglin) && v.IsBaby()
}

func (m *Mob) getOffMount(t *tickView) {
	v := m.Vehicle
	if v == nil || !Dismount(v, m) {
		return
	}
	t.events = append(t.events, mountEvent(m, v, MobDismounted), MobEvent{Mob: v, Kind: MobSeated})
}

type rideGoal struct{ m *Mob }

func (g *rideGoal) Priority() int           { return priorityCelebrate }
func (g *rideGoal) Flags() GoalFlags        { return GoalMove }
func (g *rideGoal) Start(*tickView)         {}
func (g *rideGoal) RequiresEveryTick() bool { return true }
func (g *rideGoal) Stop(*tickView)          { g.m.stopSeeking() }

func (g *rideGoal) CanStart(*tickView) bool {
	m := g.m
	return m.barter.ride != 0 && m.TargetID == 0 && m.barter.retreat == 0 && m.barter.admiring == 0 && !m.celebrating()
}

func (g *rideGoal) ShouldContinue(t *tickView) bool { return g.CanStart(t) }

func (g *rideGoal) Tick(t *tickView) {
	m := g.m
	r := &m.barter.rideState
	veh := m.Vehicle
	if veh == nil {
		veh = t.mobByID(r.ride)
	}
	if veh == nil || !veh.Alive() || !veh.IsBaby() || Dist2(m.X, m.Y, m.Z, veh.X, veh.Y, veh.Z) >= piglinRideReach*piglinRideReach ||
		m.lastDamageSource() != 0 || veh.lastDamageSource() != 0 {
		m.getOffMount(t)
		r.ride, r.rideLeft = 0, 0
		return
	}
	if m.Vehicle != nil {
		return
	}
	if Dist2(m.X, m.Y, m.Z, veh.X, veh.Y, veh.Z) < piglinMountReach*piglinMountReach {
		for range 2 {
			if len(veh.Passengers) == 0 {
				break
			}
			veh = veh.Passengers[0]
		}
		if len(veh.Passengers) != 0 {
			return
		}
		Ride(veh, m)
		m.stopSeeking()
		t.events = append(t.events, mountEvent(m, veh, MobMounted), MobEvent{Mob: veh, Kind: MobSeated})
		return
	}
	m.seekTo(t.w, veh.X, veh.Y, veh.Z, piglinMountSpeed, 0)
}

func (m *Mob) SetRideTarget(id int32) {
	m.barter.ride, m.barter.rideLeft = id, piglinRideMax
}

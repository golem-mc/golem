package protocol

type LodestoneTarget struct {
	Dimension string
	X, Y, Z   int32
}

type LodestoneTracker struct {
	Target  *LodestoneTarget
	Tracked bool
}

func (s ItemStack) LodestoneTrackerOf() (LodestoneTracker, bool) {
	r, ok := s.rawReader(DataComponentLodestoneTracker)
	if !ok {
		return LodestoneTracker{}, false
	}
	return lodestoneTrackerValue(r)
}

func (s *ItemStack) SetLodestoneTracker(tracker LodestoneTracker) {
	s.setRaw(DataComponentLodestoneTracker, func(value *Buffer) {
		value.PutBool(tracker.Target != nil)
		if tracker.Target != nil {
			value.PutString(tracker.Target.Dimension)
			value.PutPosition(tracker.Target.X, tracker.Target.Y, tracker.Target.Z)
		}
		value.PutBool(tracker.Tracked)
	})
}

func readLodestoneTracker(r *Reader) bool {
	_, ok := lodestoneTrackerValue(r)
	return ok
}

func lodestoneTrackerValue(r *Reader) (LodestoneTracker, bool) {
	var tracker LodestoneTracker
	if !r.ReadBool() {
		tracker.Tracked = r.ReadBool()
		return tracker, r.Err() == nil
	}
	dimension := r.ReadString(32767)
	if r.Err() != nil || !ValidIdentifier(dimension) {
		return LodestoneTracker{}, false
	}
	x, y, z := r.ReadPosition()
	if r.Err() != nil {
		return LodestoneTracker{}, false
	}
	tracker.Target = &LodestoneTarget{Dimension: dimension, X: x, Y: y, Z: z}
	tracker.Tracked = r.ReadBool()
	return tracker, r.Err() == nil
}

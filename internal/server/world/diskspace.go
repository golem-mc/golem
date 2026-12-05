package world

const lowDiskSpaceBytes = 64 << 20

func (w *World) SetSaveFailureHook(hook func()) { w.onLowDiskSpace = hook }

func (w *World) SetFreeSpace(probe func(dir string) (uint64, error)) { w.freeSpace = probe }

func (w *World) reportSaveFailure() {
	if w.onLowDiskSpace == nil {
		return
	}
	probe := w.freeSpace
	if probe == nil {
		probe = usableSpace
	}
	if free, err := probe(w.dir); err == nil && free < lowDiskSpaceBytes {
		w.onLowDiskSpace()
	}
}

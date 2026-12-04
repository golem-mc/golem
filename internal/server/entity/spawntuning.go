package entity

import (
	"sync/atomic"

	"github.com/golem-mc/golem/registry"
)

type SpawnTuning struct {
	limits [registry.MobCategoryCount]atomic.Int32
	ticks  [registry.MobCategoryCount]atomic.Int32
}

func (t *SpawnTuning) Limit(c registry.MobCategory) int {
	if c >= registry.MobCategoryCount {
		return -1
	}
	return int(t.limits[c].Load()) - 1
}

func (t *SpawnTuning) SetLimit(c registry.MobCategory, n int) {
	if c >= registry.MobCategoryCount {
		return
	}
	t.limits[c].Store(int32(max(n, -1)) + 1)
}

func (t *SpawnTuning) Ticks(c registry.MobCategory) int {
	if c >= registry.MobCategoryCount {
		return -1
	}
	return int(t.ticks[c].Load()) - 1
}

func (t *SpawnTuning) SetTicks(c registry.MobCategory, n int) {
	if c >= registry.MobCategoryCount {
		return
	}
	t.ticks[c].Store(int32(max(n, -1)) + 1)
}

func (t *SpawnTuning) Runs(c registry.MobCategory, worldAge int64, persistent bool) bool {
	switch n := t.Ticks(c); {
	case n == 0:
		return false
	case n > 0:
		return worldAge%int64(n) == 0
	case persistent:
		return worldAge%400 == 0
	}
	return true
}

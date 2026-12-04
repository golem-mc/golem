package entity

func (m *Mob) mayConvert(into MobType) bool {
	if m.Convert == nil || m.Convert(m, into) {
		return true
	}
	switch {
	case m.convertsInWater():
		m.InWaterTime = -1
		m.SetMetadataDrownedConverting(false)
	case m.Type == TypeSkeleton:
		m.inPowderSnowTime = strayNotConvertingTime
		m.SetMetadataStrayConverting(false)
	case m.Type == TypeZombieVillager:
		m.resetCure()
	case m.Type == TypeHoglin:
		m.hoglin.inOverworld = 0
	case m.isPiglin():
		m.barter.inOverworld = 0
	case m.Type == TypeTadpole:
		m.gone = false
		m.tadpole.age = 0
	}
	return false
}

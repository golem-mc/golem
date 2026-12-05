package effect

type Cause uint8

const (
	CauseOther Cause = iota
	CausePotion
	CauseSplashPotion
	CauseAreaCloud
	CauseArrow
	CauseFood
	CauseMilk
	CauseBeacon
	CauseConduit
	CauseAttack
	CauseCommand
	CauseExpired
	CauseTotem
	CausePlugin
)

package rules

import "time"

var moonBrightness = [8]float32{1.0, 0.75, 0.5, 0.25, 0.0, 0.25, 0.5, 0.75}

func MoonBrightness(phase int) float32 { return moonBrightness[phase&7] }

func EffectiveDifficulty(difficulty uint8, clockTime, inhabitedTime int64, moon float32) float32 {
	if difficulty == DifficultyPeaceful {
		return 0
	}
	scale := float32(0.75)
	global := clamp32((float32(clockTime)-72000)/1440000, 0, 1) * 0.25
	scale += global
	localShare := float32(0.75)
	if difficulty == DifficultyHard {
		localShare = 1
	}
	local := clamp32(float32(inhabitedTime)/3600000, 0, 1) * localShare
	local += clamp32(moon*0.25, 0, global)
	if difficulty == DifficultyEasy {
		local *= 0.5
	}
	return float32(difficulty) * (scale + local)
}

func SpecialMultiplier(effective float32) float32 {
	return clamp32((effective-2)/2, 0, 1)
}

type LocalDifficulty struct {
	Special float32
	Hard    bool

	Halloween bool

	Moon float32
}

func IsHalloween(t time.Time) bool {
	return t.Month() == time.October && t.Day() == 31
}

func NewLocalDifficulty(level uint8, effective float32) LocalDifficulty {
	return LocalDifficulty{Special: SpecialMultiplier(effective), Hard: level == DifficultyHard}
}

func clamp32(v, lo, hi float32) float32 {
	return min(max(v, lo), hi)
}

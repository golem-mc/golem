package levelgen

func NewXoroshiroNamedRandom(seed int64, name string) PositionalRandomFactory {
	return NewXoroshiroRandom(seed).ForkPositional().FromHashOf(name).ForkPositional()
}

func NewLegacyNamedRandom(seed int64, name string) PositionalRandomFactory {
	return NewLegacyRandom(seed).ForkPositional().FromHashOf(name).ForkPositional()
}

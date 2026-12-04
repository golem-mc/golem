package registry

// Size returns the type's builder data from EntityTypes, or the zero value
// out of range.
func (t EntityType) Size() EntityTypeSize {
	if t < 0 || int(t) >= len(entityTypeSizes) {
		return EntityTypeSize{}
	}
	return entityTypeSizes[t]
}

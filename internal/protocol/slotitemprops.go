package protocol

func readPositiveVarInt(r *Reader) bool {
	n := r.ReadVarInt()
	return r.Err() == nil && n >= 1
}

func readRegistryRef(r *Reader, registry string) bool {
	id := r.ReadVarInt()
	return r.Err() == nil && id >= 0 && id < registrySize(registry, 1<<20)
}

func readHolderSet(r *Reader, registry string) bool {
	n := r.ReadVarInt()
	if r.Err() != nil || n < 0 {
		return false
	}
	if n == 0 {
		return readIdentifier(r)
	}
	for range n - 1 {
		if !readRegistryRef(r, registry) {
			return false
		}
	}
	return r.Err() == nil
}

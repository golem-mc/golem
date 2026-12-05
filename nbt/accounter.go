package nbt

import "errors"

// NetworkQuota is the quota a packet's NBT is read under, in Java's
// estimated memory cost (a string is 36 + 2 per UTF-16 unit).
// vanilla: NbtAccounter.create(2097152L) (ByteBufCodecs.TAG, FriendlyByteBuf.readNbt)
const NetworkQuota = 2097152

// ErrOverQuota is what DecodeNetworkQuota wraps when a tag passes its quota.
var ErrOverQuota = errors.New("nbt: tag too big for its quota")

// DecodeNetworkQuota is DecodeNetwork that charges tags as they are read and
// refuses one passing quota before any of its tree is built.
// vanilla: NbtAccounter.accountBytes
func DecodeNetworkQuota(data []byte, quota int64) (tag Tag, n int, err error) {
	return DecodeNetworkLimits(data, quota, maxDepth)
}

// DecodeNetworkOrderedQuota checks the quota and retains compound insertion history.
func DecodeNetworkOrderedQuota(data []byte, quota int64) (tag Tag, n int, err error) {
	return decodeNetwork(data, true, quota, maxDepth)
}

// DecodeNetworkLimits enforces quota and container depth before decoding or unwrapping lists.
// vanilla: NbtAccounter.pushDepth, ListTag.TYPE.load, CompoundTag.TYPE.load
func DecodeNetworkLimits(data []byte, quota int64, depthLimit int) (tag Tag, n int, err error) {
	return decodeNetwork(data, false, quota, depthLimit)
}

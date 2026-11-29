// Package bitfield provides typed uint64 bitfield helpers and Discord flag types
// for Permissions, Intents, MessageFlags, UserFlags, ChannelFlags, and GuildSystemChannelFlags.
package bitfield

// Has reports whether all bits in bit are set in bf.
func Has[T ~uint64](bf, bit T) bool {
	return (bf & bit) == bit
}

// Any reports whether at least one bit in bits is set in bf.
func Any[T ~uint64](bf, bits T) bool {
	return (bf & bits) != 0
}

// Add returns bf with all provided bits set.
func Add[T ~uint64](bf T, bits ...T) T {
	for _, b := range bits {
		bf |= b
	}
	return bf
}

// Remove returns bf with all provided bits cleared.
func Remove[T ~uint64](bf T, bits ...T) T {
	for _, b := range bits {
		bf &^= b
	}
	return bf
}

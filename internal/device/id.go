package device

import "strconv"

// IDHex formats a device (GSF) ID the way upstream sends it: lowercase hex
// of the ID's 64 bits.
func IDHex(id int64) string { return strconv.FormatUint(uint64(id), 16) } //nolint:gosec // reinterpret the ID's 64 bits on purpose

package database

import "math"

// PageInt32 clamps a page size or offset to what an int4 parameter holds. A
// negative value is 0 and a huge one is MaxInt32, so a silly page number finds
// nothing instead of wrapping round to another page.
func PageInt32(n int) int32 {
	if n < 0 {
		return 0
	}
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(n)
}

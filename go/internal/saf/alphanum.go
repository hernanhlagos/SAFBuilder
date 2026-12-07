package saf

// alphanumLess orders strings so that embedded numbers compare numerically:
// "item_2" < "item_10". Port of David Koelle's Alphanum algorithm.
func alphanumLess(a, b string) bool { return alphanumCompare(a, b) < 0 }

func alphanumCompare(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca := chunk(a, i)
		i += len(ca)
		cb := chunk(b, j)
		j += len(cb)

		var r int
		if isDigit(ca[0]) && isDigit(cb[0]) {
			r = len(ca) - len(cb)
			if r == 0 {
				for k := 0; k < len(ca); k++ {
					if d := int(ca[k]) - int(cb[k]); d != 0 {
						return d
					}
				}
			}
		} else {
			r = compareStrings(ca, cb)
		}
		if r != 0 {
			return r
		}
	}
	return len(a) - len(b)
}

func chunk(s string, start int) string {
	end := start + 1
	digit := isDigit(s[start])
	for end < len(s) && isDigit(s[end]) == digit {
		end++
	}
	return s[start:end]
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func compareStrings(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

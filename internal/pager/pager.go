// Package pager decides which page numbers a pagination shows.
package pager

// Gap is the item meaning "pages are missing here".
const Gap = -1

// Each calls fn for every item a pagination shows, in order, without
// allocating. Up to seven pages are all shown; beyond that the first, last and
// current page with one neighbour each side are, with a Gap where numbers jump.
func Each(pages, page int, fn func(int)) {
	if pages <= 0 {
		return
	}
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	if pages <= 7 {
		for i := 0; i < pages; i++ {
			fn(i)
		}
		return
	}
	var vals [5]int
	n := 0
	add := func(v int) {
		if v < 0 || v >= pages {
			return
		}
		for i := 0; i < n; i++ {
			if vals[i] == v {
				return
			}
		}
		vals[n] = v
		n++
	}
	add(0)
	add(pages - 1)
	add(page - 1)
	add(page)
	add(page + 1)
	// Sort the at most five values.
	for i := 1; i < n; i++ {
		for j := i; j > 0 && vals[j] < vals[j-1]; j-- {
			vals[j], vals[j-1] = vals[j-1], vals[j]
		}
	}
	for i := 0; i < n; i++ {
		if i > 0 && vals[i]-vals[i-1] > 1 {
			fn(Gap)
		}
		fn(vals[i])
	}
}

// Items returns the page indices a pagination shows for a page count and the
// current page. The result is at most seven items.
func Items(pages, page int) []int {
	var out []int
	Each(pages, page, func(v int) { out = append(out, v) })
	return out
}

// Count is how many controls a pagination shows: the items plus the previous
// and next arrows.
func Count(pages, page int) int {
	n := 0
	Each(pages, page, func(int) { n++ })
	return n + 2
}

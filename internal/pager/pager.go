// Package pager decides which page numbers a pagination shows.
package pager

import "sort"

// Gap is the item meaning "pages are missing here".
const Gap = -1

// Items returns the page indices a pagination shows for a page count and the
// current page. Up to seven pages are all shown; beyond that the first, the
// last and the current page with one neighbour on each side are, with a Gap
// where the numbers jump. The result is at most seven items.
func Items(pages, page int) []int {
	if pages <= 0 {
		return nil
	}
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	if pages <= 7 {
		out := make([]int, pages)
		for i := range out {
			out[i] = i
		}
		return out
	}
	set := map[int]bool{0: true, pages - 1: true}
	for _, i := range []int{page - 1, page, page + 1} {
		if i > 0 && i < pages-1 {
			set[i] = true
		}
	}
	index := make([]int, 0, len(set))
	for i := range set {
		index = append(index, i)
	}
	sort.Ints(index)
	out := make([]int, 0, len(index)+2)
	for i, v := range index {
		if i > 0 && v-index[i-1] > 1 {
			out = append(out, Gap)
		}
		out = append(out, v)
	}
	return out
}

// Count is how many controls a pagination shows: the items plus the previous
// and next arrows.
func Count(pages, page int) int { return len(Items(pages, page)) + 2 }

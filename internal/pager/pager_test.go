package pager

import (
	"slices"
	"testing"
)

func TestItems(t *testing.T) {
	tests := []struct {
		pages, page int
		want        []int
	}{
		{1, 0, []int{0}},
		{5, 3, []int{0, 1, 2, 3, 4}},
		{100, 0, []int{0, 1, Gap, 99}},
		{100, 50, []int{0, Gap, 49, 50, 51, Gap, 99}},
		{100, 99, []int{0, Gap, 98, 99}},
		{8, 4, []int{0, Gap, 3, 4, 5, Gap, 7}},
		{8, 0, []int{0, 1, Gap, 7}},
		{0, 0, nil},
	}
	for _, tc := range tests {
		got := Items(tc.pages, tc.page)
		if !slices.Equal(got, tc.want) {
			t.Errorf("Items(%d, %d) = %v, want %v", tc.pages, tc.page, got, tc.want)
		}
		if len(got) > 7 {
			t.Errorf("Items(%d, %d) has %d items, more than 7", tc.pages, tc.page, len(got))
		}
		if Count(tc.pages, tc.page) != len(got)+2 {
			t.Errorf("Count(%d, %d) != items + 2", tc.pages, tc.page)
		}
	}
}

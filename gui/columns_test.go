package gui

import (
	"slices"
	"testing"
)

func TestColumnWidthsStayWithinLimits(t *testing.T) {
	for _, c := range []struct {
		name     string
		in, want []int
	}{
		{"none set", []int{0, 0, 0}, nil},
		{"nothing sent", nil, nil},
		{"kept as sent", []int{0, 180, 0, 90}, []int{0, 180, 0, 90}},
		{"too narrow and too wide", []int{3, -8, 99999}, []int{minColumnWidth, minColumnWidth, maxColumnWidth}},
		{"too many", slices.Repeat([]int{50}, maxColumns+5), slices.Repeat([]int{50}, maxColumns)},
	} {
		if got := (Layout{Columns: c.in}).tidy().Columns; !slices.Equal(got, c.want) {
			t.Errorf("%s: %v became %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestEveryModeHasItsOwnKey(t *testing.T) {
	var ids, keys []string
	for _, mode := range ModesByKey() {
		ids, keys = append(ids, mode.ID), append(keys, mode.Key)
	}
	if want := []string{"recipe", "classic"}; !slices.Equal(ids, want) {
		t.Errorf("the menu lists %v, want %v", ids, want)
	}
	if want := []string{"1", "2"}; !slices.Equal(keys, want) {
		t.Errorf("the keys are %v, want %v", keys, want)
	}
	if Modes[0].ID != "classic" {
		t.Errorf("the default mode is %s, want classic", Modes[0].ID)
	}
}

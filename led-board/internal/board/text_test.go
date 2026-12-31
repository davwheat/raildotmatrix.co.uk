package board

import (
	"reflect"
	"testing"
)

func TestPortionLabels(t *testing.T) {
	for _, tt := range []struct {
		name      string
		positions []string
		own       string
		portions  []string
	}{
		{"nothing says", []string{""}, "Front", []string{"Rear"}},
		{"nothing says of two portions", []string{"", ""}, "Front", []string{"Middle", "Rear"}},
		{"the portion is at the rear", []string{"rear"}, "Front", []string{"Rear"}},
		{"the portion is at the front", []string{"front"}, "Rear", []string{"Front"}},
		{"the portion is in the middle", []string{"middle"}, "Front", []string{"Middle"}},
		{"portions at both ends", []string{"front", "rear"}, "Middle", []string{"Front", "Rear"}},
		{"two portions leave from the rear", []string{"rear", "rear"}, "Front", []string{"Rear", "Middle"}},
		{"two portions leave from the front", []string{"front", "front"}, "Rear", []string{"Front", "Middle"}},
		{"three portions leave from the rear", []string{"rear", "rear", "rear"}, "Front", []string{"Rear", "Middle", "Middle"}},
		{"two portions at each end", []string{"front", "rear", "front", "rear"}, "Middle", []string{"Front", "Rear", "Middle", "Middle"}},
		{"a portion at the rear and one that nothing places", []string{"rear", ""}, "Front", []string{"Rear", "Middle"}},
		{"a portion at the front and one that nothing places", []string{"front", ""}, "Rear", []string{"Front", "Middle"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			own, portions := PortionLabels(tt.positions)
			if own != tt.own || !reflect.DeepEqual(portions, tt.portions) {
				t.Fatalf("got %s and %v, want %s and %v", own, portions, tt.own, tt.portions)
			}
		})
	}
}

func TestPortionOrder(t *testing.T) {
	for _, tt := range []struct {
		name      string
		positions []string
		// want is the train's own part as 0, and each portion as its place in positions, counted from 1.
		want []int
	}{
		{"nothing says of two portions", []string{"", ""}, []int{0, 1, 2}},
		{"the portion is at the front", []string{"front"}, []int{1, 0}},
		{"portions at both ends", []string{"rear", "front"}, []int{2, 0, 1}},
		{"two portions leave from the rear", []string{"rear", "rear"}, []int{0, 2, 1}},
		{"three portions leave from the rear", []string{"rear", "rear", "rear"}, []int{0, 3, 2, 1}},
		{"two portions leave from the front", []string{"front", "front"}, []int{1, 2, 0}},
		{"two portions at each end", []string{"front", "rear", "front", "rear"}, []int{1, 3, 0, 4, 2}},
		{"a portion at the rear and one that nothing places", []string{"rear", ""}, []int{0, 2, 1}},
		{"a portion at the front and one that nothing places", []string{"front", ""}, []int{1, 2, 0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := PortionOrder(tt.positions); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

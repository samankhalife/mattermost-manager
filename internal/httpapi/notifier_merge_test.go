package httpapi

import (
	"reflect"
	"testing"
)

func TestNormalizeMergeIDs(t *testing.T) {
	t.Run("sorts lock order while preserving validation", func(t *testing.T) {
		got, err := normalizeMergeIDs(7, []int64{9, 2, 5})
		if err != nil {
			t.Fatal(err)
		}
		want := []int64{2, 5, 7, 9}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("ids=%v want=%v", got, want)
		}
	})

	for name, input := range map[string]struct {
		target  int64
		sources []int64
	}{
		"missing source":   {target: 7},
		"target repeated":  {target: 7, sources: []int64{7}},
		"duplicate source": {target: 7, sources: []int64{8, 8}},
		"invalid source":   {target: 7, sources: []int64{0}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := normalizeMergeIDs(input.target, input.sources); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

package ai_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
)

func TestSettingsHasExactlyTheTenNumbers(t *testing.T) {
	t.Parallel()
	want := []string{
		"LaterRoundDiscount", "SuitLedChance", "RuffVoid", "RuffSingleton", "SideLength",
		"FollowDiscount", "NoTrumpsChance", "BidPressure", "MinBidScale", "MaxBidScale",
	}
	typ := reflect.TypeFor[ai.Settings]()
	var got []string
	for field := range typ.Fields() {
		got = append(got, field.Name)
		if field.Type.Kind() != reflect.Float64 {
			t.Errorf("field %s has type %s, want float64", field.Name, field.Type)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("fields are %v, want %v", got, want)
	}
}

func TestDefaultSettingsValues(t *testing.T) {
	t.Parallel()
	want := map[string]float64{
		"LaterRoundDiscount": 0.6,
		"SuitLedChance":      0.25,
		"RuffVoid":           0.6,
		"RuffSingleton":      0.3,
		"SideLength":         0.3,
		"FollowDiscount":     0.85,
		"NoTrumpsChance":     0.1,
		"BidPressure":        0.5,
		"MinBidScale":        0.6,
		"MaxBidScale":        1.3,
	}
	v := reflect.ValueOf(ai.DefaultSettings())
	for name, w := range want {
		f := v.FieldByName(name)
		if !f.IsValid() {
			t.Errorf("Settings has no field %s", name)
			continue
		}
		if got := f.Float(); got != w {
			t.Errorf("DefaultSettings().%s = %v, want %v", name, got, w)
		}
	}
}

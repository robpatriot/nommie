package reckoner_test

import (
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
)

var wantKinds = map[string]reflect.Kind{
	"LaterRoundDiscount": reflect.Float64,
	"TrumpLaterDiscount": reflect.Float64,
	"SuitLedChance":      reflect.Float64,
	"RuffVoid":           reflect.Float64,
	"SideLength":         reflect.Float64,
	"FollowDiscount":     reflect.Float64,
	"NoTrumpsChance":     reflect.Float64,
	"BidPressure":        reflect.Float64,
	"MinBidScale":        reflect.Float64,
	"MaxBidScale":        reflect.Float64,
	"SampleDeals":        reflect.Int,
	"SampleWork":         reflect.Int,
	"SampleMargin":       reflect.Float64,
}

var wantSettings = map[string]float64{
	"LaterRoundDiscount": 0.6,
	"TrumpLaterDiscount": 0.8,
	"SuitLedChance":      0.25,
	"RuffVoid":           0.6,
	"SideLength":         0.3,
	"FollowDiscount":     0.85,
	"NoTrumpsChance":     0.1,
	"BidPressure":        0.5,
	"MinBidScale":        0.6,
	"MaxBidScale":        1.3,
	"SampleDeals":        60,
	"SampleWork":         150000,
	"SampleMargin":       1,
}

func TestSettingsHasExactlyTheThirteenFieldsOfTheirKinds(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[reckoner.Settings]()
	got := map[string]reflect.Kind{}
	for field := range typ.Fields() {
		got[field.Name] = field.Type.Kind()
	}
	if len(got) != len(wantKinds) {
		t.Errorf("Settings has %d fields, want %d", len(got), len(wantKinds))
	}
	for name, want := range wantKinds {
		kind, ok := got[name]
		switch {
		case !ok:
			t.Errorf("Settings has no field %s", name)
		case kind != want:
			t.Errorf("field %s has kind %s, want %s", name, kind, want)
		}
	}
	for name := range got {
		if _, ok := wantKinds[name]; !ok {
			t.Errorf("Settings has unexpected field %s", name)
		}
	}
}

func TestDefaultSettingsValues(t *testing.T) {
	t.Parallel()
	v := reflect.ValueOf(reckoner.DefaultSettings())
	for name, w := range wantSettings {
		f := v.FieldByName(name)
		if !f.IsValid() {
			t.Errorf("Settings has no field %s", name)
			continue
		}
		var got float64
		if f.CanInt() {
			got = float64(f.Int())
		} else {
			got = f.Float()
		}
		if got != w {
			t.Errorf("DefaultSettings().%s = %v, want %v", name, got, w)
		}
	}
}

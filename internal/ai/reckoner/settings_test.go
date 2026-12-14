package reckoner_test

import (
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai/reckoner"
)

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
}

func TestSettingsHasExactlyTheTenFloatFields(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[reckoner.Settings]()
	got := map[string]reflect.Kind{}
	for field := range typ.Fields() {
		got[field.Name] = field.Type.Kind()
	}
	if len(got) != len(wantSettings) {
		t.Errorf("Settings has %d fields, want %d", len(got), len(wantSettings))
	}
	for name := range wantSettings {
		kind, ok := got[name]
		switch {
		case !ok:
			t.Errorf("Settings has no field %s", name)
		case kind != reflect.Float64:
			t.Errorf("field %s has kind %s, want float64", name, kind)
		}
	}
	for name := range got {
		if _, ok := wantSettings[name]; !ok {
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
		if got := f.Float(); got != w {
			t.Errorf("DefaultSettings().%s = %v, want %v", name, got, w)
		}
	}
}

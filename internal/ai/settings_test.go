package ai_test

import (
	"reflect"
	"testing"

	"github.com/robpatriot/nommie/internal/ai"
)

func TestSettingsHasExactlyTheFourteenFields(t *testing.T) {
	t.Parallel()
	want := map[string]reflect.Kind{
		"LaterRoundDiscount": reflect.Float64,
		"SuitLedChance":      reflect.Float64,
		"RuffVoid":           reflect.Float64,
		"RuffSingleton":      reflect.Float64,
		"SideLength":         reflect.Float64,
		"FollowDiscount":     reflect.Float64,
		"NoTrumpsChance":     reflect.Float64,
		"BidPressure":        reflect.Float64,
		"MinBidScale":        reflect.Float64,
		"MaxBidScale":        reflect.Float64,
		"LeadBidShift":       reflect.Int,
		"FollowBidShift":     reflect.Int,
		"ShiftMinHand":       reflect.Int,
		"ShiftMaxHand":       reflect.Int,
	}
	typ := reflect.TypeFor[ai.Settings]()
	got := map[string]reflect.Kind{}
	for field := range typ.Fields() {
		got[field.Name] = field.Type.Kind()
	}
	if len(got) != 14 {
		t.Errorf("Settings has %d fields, want 14", len(got))
	}
	for name, kind := range want {
		g, ok := got[name]
		switch {
		case !ok:
			t.Errorf("Settings has no field %s", name)
		case g != kind:
			t.Errorf("field %s has kind %s, want %s", name, g, kind)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("Settings has unexpected field %s", name)
		}
	}
}

func TestDefaultSettingsValues(t *testing.T) {
	t.Parallel()
	wantFloat := map[string]float64{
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
	wantInt := map[string]int64{
		"LeadBidShift":   0,
		"FollowBidShift": 0,
		"ShiftMinHand":   2,
		"ShiftMaxHand":   13,
	}
	v := reflect.ValueOf(ai.DefaultSettings())
	for name, w := range wantFloat {
		f := v.FieldByName(name)
		if !f.IsValid() {
			t.Errorf("Settings has no field %s", name)
			continue
		}
		if got := f.Float(); got != w {
			t.Errorf("DefaultSettings().%s = %v, want %v", name, got, w)
		}
	}
	for name, w := range wantInt {
		f := v.FieldByName(name)
		if !f.IsValid() {
			t.Errorf("Settings has no field %s", name)
			continue
		}
		if got := f.Int(); got != w {
			t.Errorf("DefaultSettings().%s = %v, want %v", name, got, w)
		}
	}
}

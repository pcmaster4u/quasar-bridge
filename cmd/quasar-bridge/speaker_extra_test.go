package main

import (
	"reflect"
	"testing"
)

func TestSpeakerExtraListsThermometerThenEntities(t *testing.T) {
	got := speakerConfig{Thermometer: "sensor.a_temperature", Entities: []string{"sensor.a_humidity"}}.extra()
	if want := []string{"sensor.a_temperature", "sensor.a_humidity"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("extra() = %v, want %v", got, want)
	}
	if got := (speakerConfig{}).extra(); len(got) != 0 {
		t.Fatalf("empty speaker has extra entities: %v", got)
	}
}

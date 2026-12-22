package phy

import (
	"math"
	"testing"

	pb "meshdeck/api/meshtastic"
)

func TestFrequencySlots(t *testing.T) {
	cases := []struct {
		region string
		slots  int
		slot   int
		freq   float64
	}{
		{"EU_868", 1, 0, 869.525},
		{"US", 104, 19, 906.875},
		{"EU_433", 4, 3, 433.875},
	}
	for _, c := range cases {
		rp, err := Resolve(Options{Region: c.region, Preset: pb.Config_LoRaConfig_LONG_FAST})
		if err != nil {
			t.Fatal(err)
		}
		if rp.NumSlots != c.slots || rp.Slot != c.slot || math.Abs(rp.FrequencyMHz-c.freq) > 1e-6 {
			t.Errorf("%s: slots=%d slot=%d freq=%.4f", c.region, rp.NumSlots, rp.Slot, rp.FrequencyMHz)
		}
	}
}

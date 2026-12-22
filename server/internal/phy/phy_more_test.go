package phy

import (
	"math"
	"strings"
	"testing"

	pb "meshdeck/api/meshtastic"
)

func TestResolveErrors(t *testing.T) {
	if _, err := Resolve(Options{Region: "MARS", Preset: pb.Config_LoRaConfig_LONG_FAST}); err == nil || !strings.Contains(err.Error(), "unknown region") {
		t.Fatalf("region err = %v", err)
	}
	if _, err := Resolve(Options{Region: "EU_868", Preset: Preset(999)}); err == nil || !strings.Contains(err.Error(), "unknown preset") {
		t.Fatalf("preset err = %v", err)
	}
}

func TestResolveRegionIsCaseInsensitive(t *testing.T) {
	rp, err := Resolve(Options{Region: "eu_868", Preset: pb.Config_LoRaConfig_LONG_FAST})
	if err != nil {
		t.Fatal(err)
	}
	if rp.Region.Code != pb.Config_LoRaConfig_EU_868 {
		t.Fatalf("region = %v", rp.Region.Code)
	}
}

func TestResolveSlotSelection(t *testing.T) {
	cases := []struct {
		name string
		opts Options
		slot int
		freq float64
	}{
		{"channel override", Options{Region: "US", Preset: pb.Config_LoRaConfig_LONG_FAST, ChannelNum: 1}, 0, 902.125},
		{"region fixed slot", Options{Region: "EU_N_868", Preset: pb.Config_LoRaConfig_NARROW_FAST}, 0, 869.4417},
		{"channel name hash", Options{Region: "US", Preset: pb.Config_LoRaConfig_LONG_FAST, PrimaryChannelName: "LongFast"}, 19, 906.875},
		{"frequency override", Options{Region: "US", Preset: pb.Config_LoRaConfig_LONG_FAST, OverrideFreqMHz: 915.5}, -1, 915.5},
		{"offset", Options{Region: "EU_868", Preset: pb.Config_LoRaConfig_LONG_FAST, FreqOffsetMHz: 0.01}, 0, 869.535},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rp, err := Resolve(c.opts)
			if err != nil {
				t.Fatal(err)
			}
			if rp.Slot != c.slot || math.Abs(rp.FrequencyMHz-c.freq) > 1e-6 {
				t.Fatalf("slot=%d freq=%.5f, want %d %.5f", rp.Slot, rp.FrequencyMHz, c.slot, c.freq)
			}
		})
	}
}

// withRegion installs a synthetic region for the duration of a test.
func withRegion(t *testing.T, ri RegionInfo) {
	t.Helper()
	Regions[ri.Name] = ri
	t.Cleanup(func() { delete(Regions, ri.Name) })
}

func TestResolveSyntheticRegions(t *testing.T) {
	presetHash := r(pb.Config_LoRaConfig_US, 902.0, 928.0, 100, 30)
	presetHash.Name, presetHash.OverrideSlot = "TEST_PRESET_HASH", -1
	withRegion(t, presetHash)
	noSlots := r(pb.Config_LoRaConfig_US, 900.0, 900.0, 100, 30)
	noSlots.Name = "TEST_NO_SLOTS"
	withRegion(t, noSlots)

	// Preset-name hash ignores the channel name.
	rp, err := Resolve(Options{Region: "TEST_PRESET_HASH", Preset: pb.Config_LoRaConfig_LONG_FAST, PrimaryChannelName: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if want := int(DJB2("LongFast") % uint32(rp.NumSlots)); rp.Slot != want {
		t.Fatalf("preset hash slot = %d, want %d", rp.Slot, want)
	}
	rp, err = Resolve(Options{Region: "TEST_NO_SLOTS", Preset: pb.Config_LoRaConfig_LONG_FAST})
	if err != nil {
		t.Fatal(err)
	}
	if rp.NumSlots != 0 || rp.Slot != 0 {
		t.Fatalf("no slots: %+v", rp)
	}
}

func TestResolveWideLoRaAndPower(t *testing.T) {
	rp, err := Resolve(Options{Region: "LORA_24", Preset: pb.Config_LoRaConfig_LONG_FAST, TxPowerDBm: 50})
	if err != nil {
		t.Fatal(err)
	}
	if rp.BwKHz != 812.5 || rp.TxPowerDBm != 10 {
		t.Fatalf("bandwidth=%v power=%d", rp.BwKHz, rp.TxPowerDBm)
	}
	rp, err = Resolve(Options{Region: "US", Preset: pb.Config_LoRaConfig_LONG_FAST, TxPowerDBm: 17})
	if err != nil {
		t.Fatal(err)
	}
	if rp.BwKHz != 250 || rp.TxPowerDBm != 17 {
		t.Fatalf("bandwidth=%v power=%d", rp.BwKHz, rp.TxPowerDBm)
	}
}

func TestPresetName(t *testing.T) {
	rp := RadioParams{Preset: pb.Config_LoRaConfig_MEDIUM_SLOW}
	if got := rp.PresetName(); got != "MediumSlow" {
		t.Fatalf("PresetName = %q", got)
	}
}

func TestAllowedPresets(t *testing.T) {
	cases := []struct {
		region string
		preset Preset
		want   bool
	}{
		{"US", pb.Config_LoRaConfig_LONG_TURBO, true},
		{"US", pb.Config_LoRaConfig_TINY_FAST, false},
		{"EU_868", pb.Config_LoRaConfig_LONG_FAST, true},
		{"EU_868", pb.Config_LoRaConfig_SHORT_TURBO, false}, // wider than the band
		{"EU_866", pb.Config_LoRaConfig_LITE_FAST, true},
		{"EU_N_868", pb.Config_LoRaConfig_NARROW_SLOW, true},
		{"EU_N_868", pb.Config_LoRaConfig_LONG_FAST, false},
		{"ITU2_70CM", pb.Config_LoRaConfig_NARROW_SLOW, true},
	}
	for _, c := range cases {
		if got := Regions[c.region].Allows(c.preset); got != c.want {
			t.Errorf("%s in %s: %v", c.preset, c.region, got)
		}
	}
}

func TestHamSlot(t *testing.T) {
	rp, err := Resolve(Options{Region: "ITU1_2M", Preset: pb.Config_LoRaConfig_TINY_FAST})
	if err != nil || rp.NumSlots != 100 || math.Abs(rp.FrequencyMHz-144.51) > 1e-3 {
		t.Fatalf("%+v, %v", rp, err)
	}
}

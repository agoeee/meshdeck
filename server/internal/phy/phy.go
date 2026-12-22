// Package phy derives LoRa parameters the way Meshtastic does from region, preset and primary channel.
//
// Mirrors firmware src/mesh/RadioInterface.cpp (regions, applyModemConfig) and src/mesh/MeshRadio.h
// (modemPresetToParams) at 2.8.1.
package phy

import (
	"fmt"
	"math"
	"strings"

	pb "meshdeck/api/meshtastic"
)

type PresetParams struct {
	BwKHz   float64
	SF      int
	CR      int // coding rate denominator 5..8
	Display string
}

type Preset = pb.Config_LoRaConfig_ModemPreset

var Presets = map[Preset]PresetParams{
	pb.Config_LoRaConfig_SHORT_TURBO:   {500, 7, 5, "ShortTurbo"},
	pb.Config_LoRaConfig_SHORT_FAST:    {250, 7, 5, "ShortFast"},
	pb.Config_LoRaConfig_SHORT_SLOW:    {250, 8, 5, "ShortSlow"},
	pb.Config_LoRaConfig_MEDIUM_FAST:   {250, 9, 5, "MediumFast"},
	pb.Config_LoRaConfig_MEDIUM_SLOW:   {250, 10, 5, "MediumSlow"},
	pb.Config_LoRaConfig_MEDIUM_TURBO:  {500, 9, 5, "MediumTurbo"},
	pb.Config_LoRaConfig_LONG_FAST:     {250, 11, 5, "LongFast"},
	pb.Config_LoRaConfig_LONG_MODERATE: {125, 11, 8, "LongMod"},
	pb.Config_LoRaConfig_LONG_SLOW:     {125, 12, 8, "LongSlow"},
	pb.Config_LoRaConfig_LONG_TURBO:    {500, 11, 8, "LongTurbo"},
	pb.Config_LoRaConfig_LITE_FAST:     {125, 9, 5, "LiteFast"},
	pb.Config_LoRaConfig_LITE_SLOW:     {125, 10, 5, "LiteSlow"},
	pb.Config_LoRaConfig_NARROW_FAST:   {62.5, 7, 6, "NarrowFast"},
	pb.Config_LoRaConfig_NARROW_SLOW:   {62.5, 8, 6, "NarrowSlow"},
	pb.Config_LoRaConfig_TINY_FAST:     {15.6, 7, 5, "TinyFast"},
	pb.Config_LoRaConfig_TINY_SLOW:     {15.6, 8, 6, "TinySlow"},
}

type RegionInfo struct {
	Code          pb.Config_LoRaConfig_RegionCode
	Name          string
	StartMHz      float64
	EndMHz        float64
	DutyCyclePct  float64
	PowerLimitDBm int
	SpacingMHz    float64
	PaddingMHz    float64
	OverrideSlot  int // >0 explicit 1-based, -1 preset-name hash, 0 channel-name hash
	WideLoRa      bool
	Family        Family // the presets the firmware accepts here
}

// Family groups the presets by the kind of region that uses them.
type Family int

const (
	Standard Family = iota
	Lite
	Narrow
	Tiny
)

func familyOf(p Preset) Family {
	switch p {
	case pb.Config_LoRaConfig_LITE_FAST, pb.Config_LoRaConfig_LITE_SLOW:
		return Lite
	case pb.Config_LoRaConfig_NARROW_FAST, pb.Config_LoRaConfig_NARROW_SLOW:
		return Narrow
	case pb.Config_LoRaConfig_TINY_FAST, pb.Config_LoRaConfig_TINY_SLOW:
		return Tiny
	}
	return Standard
}

// Allows reports whether the firmware accepts a preset in this region.
func (r RegionInfo) Allows(p Preset) bool {
	bw := r.bandwidth(p)
	return bw > 0 && familyOf(p) == r.Family && bw/1000 <= r.EndMHz-r.StartMHz+1e-9
}

// bandwidth is a preset's bandwidth in kHz. The 2.4 GHz band uses wider ones.
func (r RegionInfo) bandwidth(p Preset) float64 {
	bw := Presets[p].BwKHz
	if r.WideLoRa && familyOf(p) == Standard {
		return bw * 3.25
	}
	return bw
}

func r(code pb.Config_LoRaConfig_RegionCode, start, end, duty float64, power int) RegionInfo {
	return RegionInfo{Code: code, Name: code.String(), StartMHz: start, EndMHz: end, DutyCyclePct: duty, PowerLimitDBm: power}
}

var Regions = func() map[string]RegionInfo {
	list := []RegionInfo{
		r(pb.Config_LoRaConfig_US, 902.0, 928.0, 100, 30),
		r(pb.Config_LoRaConfig_EU_433, 433.0, 434.0, 10, 10),
		r(pb.Config_LoRaConfig_EU_868, 869.4, 869.65, 10, 27),
		r(pb.Config_LoRaConfig_CN, 470.0, 510.0, 100, 19),
		r(pb.Config_LoRaConfig_JP, 920.5, 923.5, 100, 13),
		r(pb.Config_LoRaConfig_ANZ, 915.0, 928.0, 100, 30),
		r(pb.Config_LoRaConfig_ANZ_433, 433.05, 434.79, 100, 14),
		r(pb.Config_LoRaConfig_RU, 868.7, 869.2, 100, 20),
		r(pb.Config_LoRaConfig_KR, 920.0, 923.0, 100, 23),
		r(pb.Config_LoRaConfig_TW, 920.0, 925.0, 100, 27),
		r(pb.Config_LoRaConfig_IN, 865.0, 867.0, 100, 30),
		r(pb.Config_LoRaConfig_NZ_865, 864.0, 868.0, 100, 36),
		r(pb.Config_LoRaConfig_TH, 920.0, 925.0, 10, 27),
		r(pb.Config_LoRaConfig_UA_433, 433.0, 434.7, 10, 10),
		r(pb.Config_LoRaConfig_MY_433, 433.0, 435.0, 100, 20),
		r(pb.Config_LoRaConfig_MY_919, 919.0, 924.0, 100, 27),
		r(pb.Config_LoRaConfig_SG_923, 917.0, 925.0, 100, 20),
		r(pb.Config_LoRaConfig_PH_433, 433.0, 434.7, 100, 10),
		r(pb.Config_LoRaConfig_PH_868, 868.0, 869.4, 100, 14),
		r(pb.Config_LoRaConfig_PH_915, 915.0, 918.0, 100, 24),
		r(pb.Config_LoRaConfig_KZ_433, 433.075, 434.775, 100, 10),
		r(pb.Config_LoRaConfig_KZ_863, 863.0, 868.0, 100, 30),
		r(pb.Config_LoRaConfig_NP_865, 865.0, 868.0, 100, 30),
		r(pb.Config_LoRaConfig_BR_902, 902.0, 907.5, 100, 30),
	}
	eu866 := r(pb.Config_LoRaConfig_EU_866, 865.6, 867.6, 2.5, 27)
	eu866.SpacingMHz, eu866.PaddingMHz, eu866.Family = 0.4, 0.0375, Lite
	eun868 := r(pb.Config_LoRaConfig_EU_N_868, 869.4, 869.65, 10, 27)
	eun868.PaddingMHz, eun868.OverrideSlot, eun868.Family = 0.0104, 1, Narrow
	l24 := r(pb.Config_LoRaConfig_LORA_24, 2400.0, 2483.5, 100, 10)
	l24.WideLoRa = true
	list = append(list, eu866, eun868, l24)
	// Amateur radio bands: 20 kHz channels at 2 m and 100 kHz above.
	ham := func(code pb.Config_LoRaConfig_RegionCode, start, end float64, slot int, f Family, padding float64) {
		ri := r(code, start, end, 100, 30)
		ri.OverrideSlot, ri.Family, ri.PaddingMHz = slot, f, padding
		list = append(list, ri)
	}
	ham(pb.Config_LoRaConfig_ITU1_2M, 144, 146, 26, Tiny, 0.0022)
	ham(pb.Config_LoRaConfig_ITU2_2M, 144, 148, 51, Tiny, 0.0022)
	ham(pb.Config_LoRaConfig_ITU3_2M, 144, 148, 33, Tiny, 0.0022)
	ham(pb.Config_LoRaConfig_ITU2_125CM, 220, 225, 37, Narrow, 0.01875)
	ham(pb.Config_LoRaConfig_ITU1_70CM, 430, 440, 37, Narrow, 0.01875)
	ham(pb.Config_LoRaConfig_ITU2_70CM, 420, 450, 137, Narrow, 0.01875)
	ham(pb.Config_LoRaConfig_ITU3_70CM, 430, 450, 37, Narrow, 0.01875)
	m := make(map[string]RegionInfo, len(list))
	for _, ri := range list {
		m[ri.Name] = ri
	}
	return m
}()

// DJB2 is the firmware's hash() over the primary channel name.
func DJB2(s string) uint32 {
	h := uint32(5381)
	for i := 0; i < len(s); i++ {
		h = h*33 + uint32(s[i])
	}
	return h
}

// RadioParams is what the modem is tuned to.
type RadioParams struct {
	Region       RegionInfo
	Preset       Preset
	FrequencyMHz float64
	BwKHz        float64
	SF           int
	CR           int
	Slot         int // 0-based, -1 when frequency is overridden
	NumSlots     int
	TxPowerDBm   int
}

func (p RadioParams) PresetName() string { return Presets[p.Preset].Display }

type Options struct {
	Region             string
	Preset             Preset
	PrimaryChannelName string
	ChannelNum         int     // 1-based user override, 0 = hash
	OverrideFreqMHz    float64 // 0 = derive
	FreqOffsetMHz      float64
	TxPowerDBm         int
}

// Resolve computes the radio parameters (applyModemConfig).
func Resolve(o Options) (RadioParams, error) {
	reg, ok := Regions[strings.ToUpper(o.Region)]
	if !ok {
		return RadioParams{}, fmt.Errorf("unknown region %q", o.Region)
	}
	pp, ok := Presets[o.Preset]
	if !ok {
		return RadioParams{}, fmt.Errorf("unknown preset %v", o.Preset)
	}
	// float32 like the firmware, so rounding at slot boundaries matches.
	bw := reg.bandwidth(o.Preset)
	slotWidth := float32(reg.SpacingMHz) + 2*float32(reg.PaddingMHz) + float32(bw)/1000
	numSlots := int(math.Round(float64((float32(reg.EndMHz) - float32(reg.StartMHz) + float32(reg.SpacingMHz)) / slotWidth)))
	name := o.PrimaryChannelName
	if name == "" {
		name = pp.Display
	}
	rp := RadioParams{Region: reg, Preset: o.Preset, BwKHz: bw, SF: pp.SF, CR: pp.CR, NumSlots: numSlots}
	if o.OverrideFreqMHz != 0 {
		rp.Slot = -1
		rp.FrequencyMHz = o.OverrideFreqMHz
	} else {
		switch {
		case o.ChannelNum > 0:
			rp.Slot = o.ChannelNum - 1
		case reg.OverrideSlot > 0:
			rp.Slot = reg.OverrideSlot - 1
		case numSlots == 0:
			rp.Slot = 0
		case reg.OverrideSlot == -1:
			rp.Slot = int(DJB2(pp.Display) % uint32(numSlots))
		default:
			rp.Slot = int(DJB2(name) % uint32(numSlots))
		}
		f := float32(reg.StartMHz) + float32(bw)/2000 + float32(reg.PaddingMHz) + float32(rp.Slot)*slotWidth
		rp.FrequencyMHz = math.Round(float64(f)*1e4) / 1e4
	}
	rp.FrequencyMHz += o.FreqOffsetMHz
	rp.TxPowerDBm = o.TxPowerDBm
	if rp.TxPowerDBm <= 0 || rp.TxPowerDBm > reg.PowerLimitDBm {
		rp.TxPowerDBm = reg.PowerLimitDBm
	}
	return rp, nil
}

package core

// Local mesh discovery, after the Meshtastic apps' feature of the same name: the node is retuned to
// each chosen modem preset (on that preset's default frequency slot, with the public default channel
// as primary), listens there for a while, and the presets are ranked by what it heard. The node's own
// LoRa settings and primary channel are saved first and put back afterwards, also after a crash or a
// restart of MeshDeck (the next time the node connects).

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/phy"
	"meshdeck/internal/store"
)

const (
	discTuneTimeout  = 2 * time.Minute  // how long the node may take to come back after a retune
	discStatsEvery   = 20 * time.Second // LocalStats polling while dwelling
	discPublishEvery = 3 * time.Second
	discMaxDwell     = 3 * time.Hour
	discRecent       = 2 * time.Hour // "recently heard" window for Analyze current preset
)

var discMinDwell = time.Minute // tests shorten it

var ErrScanning = errors.New("a mesh discovery scan is running on this device: wait for it to finish or cancel it")

// DiscNode is a node heard during one dwell.
type DiscNode struct {
	Num       uint32   `json:"num"`
	NodeID    string   `json:"node_id"`
	LongName  string   `json:"long_name"`
	ShortName string   `json:"short_name"`
	Packets   int      `json:"packets"`
	Hops      *int     `json:"hops"`
	SNR       *float64 `json:"snr"`
	RSSI      *int32   `json:"rssi"`
	Lat       *float64 `json:"lat"`
	Lon       *float64 `json:"lon"`
	LastHeard int64    `json:"last_heard"` // ms
	Encrypted bool     `json:"encrypted"`  // only heard in packets the node couldn't decrypt
}

// DiscResult is what one preset (or beacon-advertised mesh) showed.
type DiscResult struct {
	Key          string  `json:"key"`
	Preset       string  `json:"preset"`
	PresetName   string  `json:"preset_name"`
	ChannelName  string  `json:"channel_name,omitempty"` // a private mesh from a beacon
	BeaconKey    string  `json:"beacon_key,omitempty"`
	Offer        string  `json:"offer,omitempty"` // base64 ChannelSettings advertised by the beacon
	FrequencyMHz float64 `json:"frequency_mhz"`
	Status       string  `json:"status"` // pending | tuning | dwelling | done | partial | failed | skipped
	Error        string  `json:"error,omitempty"`
	Started      int64   `json:"started"`
	Ended        int64   `json:"ended"`

	Nodes         int `json:"nodes"`     // distinct senders heard
	Direct        int `json:"direct"`    // heard with no hops
	Relayed       int `json:"relayed"`   // only heard through relays
	Neighbors     int `json:"neighbors"` // distinct last hops (direct senders and relays)
	Packets       int `json:"packets"`   // packets delivered to us
	Unique        int `json:"unique"`    // distinct (sender, id)
	Undecryptable int `json:"undecryptable"`
	RecentNodes   int `json:"recent_nodes,omitempty"` // Analyze: nodes heard in the last 2 h

	RadioRX     *uint32  `json:"radio_rx"`  // LocalStats deltas: everything the radio received
	RadioBad    *uint32  `json:"radio_bad"` // ... that failed CRC or decoding
	RadioDupe   *uint32  `json:"radio_dupe"`
	ChannelUtil *float64 `json:"channel_util"`
	AirUtilTx   *float64 `json:"air_util_tx"`
	NoiseFloor  *float64 `json:"noise_floor"`
	MedianSNR   *float64 `json:"median_snr"`
	MedianRSSI  *float64 `json:"median_rssi"`

	HeardNodes []DiscNode `json:"heard_nodes"`
	Rank       int        `json:"rank"`
}

// DiscHome is the node's own setup, saved before a scan changes anything.
type DiscHome struct {
	Lora         string  `json:"lora"`    // base64 Config.LoRaConfig
	Channel      string  `json:"channel"` // base64 Channel (slot 0)
	PresetName   string  `json:"preset_name"`
	ChannelName  string  `json:"channel_name"`
	FrequencyMHz float64 `json:"frequency_mhz"`
}

// Discovery is one scan session.
type Discovery struct {
	ID        string        `json:"id"`
	Device    string        `json:"device"`
	Mode      string        `json:"mode"`  // scan | analyze
	State     string        `json:"state"` // running | restoring | done | cancelled | failed
	Stage     string        `json:"stage"`
	Error     string        `json:"error,omitempty"`
	Started   int64         `json:"started"`
	Ended     int64         `json:"ended"`
	DwellS    int           `json:"dwell_s"`
	Current   int           `json:"current"`    // index into Results, -1 when none
	StageEnds int64         `json:"stage_ends"` // ms, for the countdown while dwelling
	Region    string        `json:"region"`
	Home      *DiscHome     `json:"home"`
	Changed   bool          `json:"changed"`  // the node's settings were changed
	Restored  bool          `json:"restored"` // ... and put back
	Results   []*DiscResult `json:"results"`
	Best      int           `json:"best"` // index into Results, -1 when nothing was heard
	Summary   string        `json:"summary"`
}

// DiscoveryInput starts a scan.
type DiscoveryInput struct {
	Mode     string   `json:"mode"`      // scan (default) | analyze
	Presets  []string `json:"presets"`   // ModemPreset names
	Beacons  []string `json:"beacons"`   // beacon keys: meshes advertised by beacons
	DwellMin float64  `json:"dwell_min"` // per preset
}

// PresetOption is a preset the node's region can use.
type PresetOption struct {
	Preset       string  `json:"preset"`
	Name         string  `json:"name"`
	FrequencyMHz float64 `json:"frequency_mhz"`
	BwKHz        float64 `json:"bw_khz"`
	SF           int     `json:"sf"`
	Current      bool    `json:"current"`
}

// BeaconView is a mesh beacon (MESH_BEACON_APP) heard by the node: an invitation to another mesh.
type BeaconView struct {
	Key          string  `json:"key"`
	From         string  `json:"from"`
	FromNum      uint32  `json:"from_num"`
	FromName     string  `json:"from_name"`
	Time         int64   `json:"time"` // ms
	Message      string  `json:"message"`
	Region       string  `json:"region,omitempty"`
	Preset       string  `json:"preset,omitempty"`
	PresetName   string  `json:"preset_name"`
	ChannelName  string  `json:"channel_name,omitempty"`
	PSKKind      string  `json:"psk_kind,omitempty"`
	Offer        string  `json:"offer,omitempty"` // base64 ChannelSettings
	FrequencyMHz float64 `json:"frequency_mhz"`
	RegionOK     bool    `json:"region_ok"` // same region as the node (or none given)
	Joined       bool    `json:"joined"`    // the node already has this channel
}

// scanRun is a scan in progress.
type scanRun struct {
	cancel context.CancelFunc
	done   chan struct{}

	mu  sync.Mutex
	s   *Discovery
	col *collector
	cur *DiscResult
}

// ------------------------------------------------------------------ collecting

type collector struct {
	me            uint32
	nodes         map[uint32]*DiscNode
	lastHops      map[uint32]bool
	seen          map[uint64]bool
	snr, rssi     []float64
	packets       int
	undecryptable int
	first, last   *pb.LocalStats
	chUtil, airTx []float64
	noise         []float64
}

func newCollector(me uint32) *collector {
	return &collector{me: me, nodes: map[uint32]*DiscNode{}, lastHops: map[uint32]bool{}, seen: map[uint64]bool{}}
}

func (c *collector) packet(p *pb.MeshPacket) {
	from := p.GetFrom()
	if from == 0 || from == c.me || p.GetViaMqtt() {
		return // our own traffic, or not heard over the air
	}
	c.packets++
	key := uint64(from)<<32 | uint64(p.GetId())
	if !c.seen[key] {
		c.seen[key] = true
	}
	enc := p.GetEncrypted() != nil
	if enc {
		c.undecryptable++
	}
	n := c.nodes[from]
	if n == nil {
		n = &DiscNode{Num: from, NodeID: store.NodeID(from), Encrypted: true}
		c.nodes[from] = n
	}
	n.Packets++
	n.LastHeard = time.Now().UnixMilli()
	if !enc {
		n.Encrypted = false
	}
	if p.GetHopStart() > 0 && p.GetHopStart() >= p.GetHopLimit() {
		h := int(p.GetHopStart() - p.GetHopLimit())
		if n.Hops == nil || h < *n.Hops {
			n.Hops = &h
		}
		switch {
		case h == 0:
			c.lastHops[from&0xff] = true
		case p.GetRelayNode() != 0:
			c.lastHops[p.GetRelayNode()&0xff] = true
		}
	}
	if snr := p.GetRxSnr(); snr != 0 {
		v := float64(snr)
		n.SNR = &v
		c.snr = append(c.snr, v)
	}
	if p.RxRssi != nil && p.GetRxRssi() != 0 {
		v := p.GetRxRssi()
		n.RSSI = &v
		c.rssi = append(c.rssi, float64(v))
	}
}

func (c *collector) localStats(ls *pb.LocalStats) {
	if c.first == nil {
		c.first = proto.Clone(ls).(*pb.LocalStats)
	}
	c.last = proto.Clone(ls).(*pb.LocalStats)
	c.chUtil = append(c.chUtil, float64(ls.GetChannelUtilization()))
	c.airTx = append(c.airTx, float64(ls.GetAirUtilTx()))
	if nf := ls.GetNoiseFloor(); nf != 0 {
		c.noise = append(c.noise, float64(nf))
	}
}

func median(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	m = math.Round(m*10) / 10
	return &m
}

func mean(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	t := 0.0
	for _, x := range v {
		t += x
	}
	m := math.Round(t/float64(len(v))*100) / 100
	return &m
}

// counterDelta is how much a LocalStats counter grew between two readings (the counters restart
// from zero when the node reboots, which a retune usually does).
func counterDelta(first, last *pb.LocalStats, get func(*pb.LocalStats) uint32) *uint32 {
	if first == nil || last == nil || first == last {
		return nil
	}
	a, b := get(first), get(last)
	if b >= a && last.GetUptimeSeconds() >= first.GetUptimeSeconds() {
		v := b - a
		return &v
	}
	return &b
}

// fill copies the collector's figures into res. Names and positions come from the node list.
func (c *collector) fill(res *DiscResult, d *Device) {
	res.Packets, res.Undecryptable, res.Unique = c.packets, c.undecryptable, len(c.seen)
	res.Nodes, res.Direct, res.Relayed, res.Neighbors = len(c.nodes), 0, 0, len(c.lastHops)
	res.MedianSNR, res.MedianRSSI = median(c.snr), median(c.rssi)
	res.ChannelUtil, res.AirUtilTx, res.NoiseFloor = mean(c.chUtil), mean(c.airTx), median(c.noise)
	res.RadioRX = counterDelta(c.first, c.last, (*pb.LocalStats).GetNumPacketsRx)
	res.RadioBad = counterDelta(c.first, c.last, (*pb.LocalStats).GetNumPacketsRxBad)
	res.RadioDupe = counterDelta(c.first, c.last, (*pb.LocalStats).GetNumRxDupe)
	list := make([]DiscNode, 0, len(c.nodes))
	d.mu.Lock()
	for num, n := range c.nodes {
		cp := *n
		if n.Hops != nil {
			if *n.Hops == 0 {
				res.Direct++
			} else {
				res.Relayed++
			}
		}
		if known := d.nodes[num]; known != nil {
			cp.LongName, cp.ShortName = known.LongName, known.ShortName
			if known.Position != nil && (known.Position.Lat != 0 || known.Position.Lon != 0) {
				lat, lon := known.Position.Lat, known.Position.Lon
				cp.Lat, cp.Lon = &lat, &lon
			}
		}
		list = append(list, cp)
	}
	d.mu.Unlock()
	sort.Slice(list, func(i, j int) bool {
		if list[i].Packets != list[j].Packets {
			return list[i].Packets > list[j].Packets
		}
		return list[i].Num < list[j].Num
	})
	res.HeardNodes = list
}

// ------------------------------------------------------------------ device hooks

func (d *Device) activeScan() *scanRun {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scan
}

func (r *scanRun) packet(p *pb.MeshPacket) {
	r.mu.Lock()
	if r.col != nil {
		r.col.packet(p)
	}
	r.mu.Unlock()
}

func (r *scanRun) localStats(ls *pb.LocalStats) {
	r.mu.Lock()
	if r.col != nil {
		r.col.localStats(ls)
	}
	r.mu.Unlock()
}

// notScanning refuses settings changes while a scan has the node retuned.
func (d *Device) notScanning() error {
	if d.activeScan() != nil {
		return ErrScanning
	}
	return nil
}

// ------------------------------------------------------------------ presets and beacons

// presetOrder lists presets roughly from longest range to fastest, as the apps do.
var presetOrder = []pb.Config_LoRaConfig_ModemPreset{
	pb.Config_LoRaConfig_LONG_FAST, pb.Config_LoRaConfig_LONG_MODERATE, pb.Config_LoRaConfig_LONG_SLOW,
	pb.Config_LoRaConfig_LONG_TURBO, pb.Config_LoRaConfig_MEDIUM_SLOW, pb.Config_LoRaConfig_MEDIUM_FAST,
	pb.Config_LoRaConfig_MEDIUM_TURBO, pb.Config_LoRaConfig_SHORT_SLOW, pb.Config_LoRaConfig_SHORT_FAST,
	pb.Config_LoRaConfig_SHORT_TURBO, pb.Config_LoRaConfig_LITE_FAST, pb.Config_LoRaConfig_LITE_SLOW,
	pb.Config_LoRaConfig_NARROW_FAST, pb.Config_LoRaConfig_NARROW_SLOW, pb.Config_LoRaConfig_TINY_FAST,
	pb.Config_LoRaConfig_TINY_SLOW,
}

// DiscoveryPresets lists the presets the node's region allows, with each one's default frequency.
func (d *Device) DiscoveryPresets() []PresetOption {
	snap := d.Snapshot()
	lc := snap.Config.GetLora()
	if lc == nil {
		return []PresetOption{}
	}
	out := []PresetOption{}
	for _, p := range presetOrder {
		rp, err := phy.Resolve(phy.Options{Region: lc.GetRegion().String(), Preset: p})
		if err != nil || rp.NumSlots < 1 || rp.BwKHz/1000 > rp.Region.EndMHz-rp.Region.StartMHz+1e-9 {
			continue // the firmware refuses a preset wider than the region's band
		}
		out = append(out, PresetOption{Preset: p.String(), Name: phy.Presets[p].Display, FrequencyMHz: rp.FrequencyMHz,
			BwKHz: rp.BwKHz, SF: rp.SF, Current: lc.GetUsePreset() && lc.GetModemPreset() == p})
	}
	return out
}

func beaconKey(from uint32, b *pb.MeshBeacon) string {
	s := fmt.Sprintf("%d|%s|%x|%v|%v", from, b.GetOfferChannel().GetName(), b.GetOfferChannel().GetPsk(), b.GetOfferRegion(), b.GetOfferPreset())
	return fmt.Sprintf("%08x", phy.DJB2(s))
}

func (d *Device) onBeacon(p *pb.MeshPacket, data *pb.Data) {
	var b pb.MeshBeacon
	if proto.Unmarshal(data.GetPayload(), &b) != nil {
		return
	}
	from := p.GetFrom()
	v := BeaconView{Key: beaconKey(from, &b), From: store.NodeID(from), FromNum: from, Time: time.Now().UnixMilli(),
		Message: b.GetMessage()}
	d.mu.Lock()
	if n := d.nodes[from]; n != nil {
		v.FromName = n.LongName
	}
	d.mu.Unlock()
	if r := b.GetOfferRegion(); r != pb.Config_LoRaConfig_UNSET {
		v.Region = r.String()
	}
	if b.OfferPreset != nil {
		v.Preset = b.GetOfferPreset().String()
	}
	if ch := b.GetOfferChannel(); ch != nil && (ch.GetName() != "" || len(ch.GetPsk()) > 0) {
		v.ChannelName, v.PSKKind = ch.GetName(), pskKind(ch.GetPsk())
		raw, _ := proto.Marshal(ch)
		v.Offer = base64.StdEncoding.EncodeToString(raw)
	}
	if v.Preset == "" && v.Offer == "" {
		d.logf("info", "beacon from %s: %s", v.From, v.Message)
	} else {
		d.logf("info", "mesh beacon from %s advertises %s", v.From, strings.TrimSpace(v.Preset+" "+v.ChannelName))
	}
	_ = d.m.store.PutBeacon(d.cfg.ID, v.Key, v.Time, v)
	d.m.bus.Publish("beacon", map[string]any{"device": d.cfg.ID, "beacon": d.decorateBeacon(v)})
}

// beaconTarget is the preset and primary channel a beacon's mesh uses.
func beaconTarget(v BeaconView) (pb.Config_LoRaConfig_ModemPreset, *pb.ChannelSettings, error) {
	preset := pb.Config_LoRaConfig_LONG_FAST // the default preset of every region
	if v.Preset != "" {
		preset = pb.Config_LoRaConfig_ModemPreset(pb.Config_LoRaConfig_ModemPreset_value[v.Preset])
	}
	cs := &pb.ChannelSettings{Psk: []byte{1}}
	if v.Offer != "" {
		raw, err := base64.StdEncoding.DecodeString(v.Offer)
		if err != nil {
			return 0, nil, err
		}
		var offered pb.ChannelSettings
		if err := proto.Unmarshal(raw, &offered); err != nil {
			return 0, nil, err
		}
		cs = &pb.ChannelSettings{Name: offered.GetName(), Psk: offered.GetPsk()}
	}
	return preset, cs, nil
}

// decorateBeacon works out the beacon's frequency and whether the node can join it.
func (d *Device) decorateBeacon(v BeaconView) BeaconView {
	snap := d.Snapshot()
	region := snap.Config.GetLora().GetRegion().String()
	v.RegionOK = v.Region == "" || v.Region == region
	preset, cs, err := beaconTarget(v)
	if err == nil {
		v.PresetName = phy.Presets[preset].Display
		r := region
		if v.Region != "" {
			r = v.Region
		}
		if rp, err := phy.Resolve(phy.Options{Region: r, Preset: preset, PrimaryChannelName: cs.GetName()}); err == nil {
			v.FrequencyMHz = rp.FrequencyMHz
		}
		for _, ch := range snap.Channels {
			if ch != nil && ch.GetRole() != pb.Channel_DISABLED && v.Offer != "" &&
				ch.GetSettings().GetName() == cs.GetName() && string(ch.GetSettings().GetPsk()) == string(cs.GetPsk()) {
				v.Joined = true
			}
		}
	}
	return v
}

// Beacons lists the mesh beacons the node has heard.
func (d *Device) Beacons() []BeaconView {
	raws, _ := d.m.store.Beacons(d.cfg.ID)
	out := []BeaconView{}
	for _, r := range raws {
		var v BeaconView
		if json.Unmarshal(r, &v) == nil {
			out = append(out, d.decorateBeacon(v))
		}
	}
	return out
}

func (d *Device) beacon(key string) (BeaconView, error) {
	for _, b := range d.Beacons() {
		if b.Key == key {
			return b, nil
		}
	}
	return BeaconView{}, fmt.Errorf("no beacon %q", key)
}

// ForgetBeacon removes a beacon from the list.
func (d *Device) ForgetBeacon(key string) error { return d.m.store.DeleteBeacon(d.cfg.ID, key) }

// JoinBeacon adds the channel a beacon offers as a secondary channel.
func (d *Device) JoinBeacon(key string) (int, error) {
	if err := d.notScanning(); err != nil {
		return 0, err
	}
	v, err := d.beacon(key)
	if err != nil {
		return 0, err
	}
	if v.Offer == "" {
		return 0, errors.New("this beacon doesn't offer a channel")
	}
	if v.Joined {
		return 0, errors.New("the node already has this channel")
	}
	_, cs, err := beaconTarget(v)
	if err != nil {
		return 0, err
	}
	return d.addSecondary(cs)
}

// addSecondary puts a channel into the first free slot.
func (d *Device) addSecondary(cs *pb.ChannelSettings) (int, error) {
	snap := d.Snapshot()
	for i := 1; i < 8; i++ {
		if i < len(snap.Channels) && snap.Channels[i] != nil && snap.Channels[i].GetRole() != pb.Channel_DISABLED {
			continue
		}
		err := d.SetChannel(i, ChannelInput{Role: "SECONDARY", Name: cs.GetName(), PSK: base64.StdEncoding.EncodeToString(cs.GetPsk())})
		return i, err
	}
	return 0, errors.New("all eight channel slots are in use")
}

// ------------------------------------------------------------------ sessions

func newScanID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return "scan-" + hex.EncodeToString(b)
}

func (d *Device) saveDiscovery(s *Discovery) {
	_ = d.m.store.PutDiscovery(s.ID, s.Device, s.Started, s)
}

// publish sends the session to the GUI (and saves it when persist is set). Callers hold r.mu.
func (d *Device) publishScanLocked(r *scanRun, persist bool) {
	if r.col != nil && r.cur != nil {
		r.col.fill(r.cur, d)
	}
	raw, err := json.Marshal(r.s)
	if err != nil {
		return
	}
	if persist {
		_ = d.m.store.PutDiscovery(r.s.ID, r.s.Device, r.s.Started, json.RawMessage(raw))
	}
	d.m.bus.Publish("discovery", map[string]any{"device": d.cfg.ID, "session": json.RawMessage(raw)})
}

func (d *Device) stage(r *scanRun, stage string, ends time.Time) {
	r.mu.Lock()
	r.s.Stage = stage
	r.s.StageEnds = 0
	if !ends.IsZero() {
		r.s.StageEnds = ends.UnixMilli()
	}
	d.publishScanLocked(r, true)
	r.mu.Unlock()
	d.logf("info", "discovery: %s", stage)
}

func resultLabel(res *DiscResult) string {
	if res.ChannelName != "" {
		return res.PresetName + " · " + res.ChannelName
	}
	return res.PresetName
}

// ActiveDiscovery is the scan in progress, if any.
func (d *Device) ActiveDiscovery() json.RawMessage {
	r := d.activeScan()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.col != nil && r.cur != nil {
		r.col.fill(r.cur, d)
	}
	raw, _ := json.Marshal(r.s)
	return raw
}

// DiscoveryHistory lists recent scans (newest first).
func (d *Device) DiscoveryHistory() []json.RawMessage {
	raws, _ := d.m.store.Discoveries(d.cfg.ID, 50)
	return raws
}

func (d *Device) loadDiscovery(id string) (*Discovery, error) {
	raw, err := d.m.store.Discovery(d.cfg.ID, id)
	if err != nil {
		return nil, fmt.Errorf("no scan %q", id)
	}
	var s Discovery
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Discovery returns one scan.
func (d *Device) Discovery(id string) (json.RawMessage, error) {
	if r := d.activeScan(); r != nil && r.s.ID == id {
		return d.ActiveDiscovery(), nil
	}
	return d.m.store.Discovery(d.cfg.ID, id)
}

// DeleteDiscovery removes a finished scan from the history.
func (d *Device) DeleteDiscovery(id string) error {
	if r := d.activeScan(); r != nil && r.s.ID == id {
		return errors.New("cancel the scan before deleting it")
	}
	s, err := d.loadDiscovery(id)
	if err != nil {
		return err
	}
	if s.Changed && !s.Restored {
		return errors.New("this scan's settings haven't been put back yet")
	}
	return d.m.store.DeleteDiscovery(d.cfg.ID, id)
}

// CancelDiscovery stops the scan in progress; the node's settings are put back.
func (d *Device) CancelDiscovery() error {
	r := d.activeScan()
	if r == nil {
		return errors.New("no scan is running")
	}
	r.cancel()
	return nil
}

// StartDiscovery begins a scan (or a one-minute look at the current preset).
func (d *Device) StartDiscovery(in DiscoveryInput) (json.RawMessage, error) {
	if _, err := d.ready(); err != nil {
		return nil, err
	}
	snap := d.Snapshot()
	lc := snap.Config.GetLora()
	if lc == nil || len(snap.Channels) == 0 || snap.Channels[0] == nil {
		return nil, ErrOffline
	}
	if lc.GetRegion() == pb.Config_LoRaConfig_UNSET {
		return nil, errors.New("set the node's LoRa region first")
	}
	region := lc.GetRegion().String()
	cur := loraView(snap)
	loraRaw, _ := proto.Marshal(lc)
	chRaw, _ := proto.Marshal(snap.Channels[0])
	now := time.Now()
	s := &Discovery{ID: newScanID(), Device: d.cfg.ID, Mode: "scan", State: "running", Stage: "Preparing scan",
		Started: now.UnixMilli(), Current: -1, Best: -1, Region: region,
		Home: &DiscHome{Lora: base64.StdEncoding.EncodeToString(loraRaw), Channel: base64.StdEncoding.EncodeToString(chRaw),
			PresetName: cur.PresetName, ChannelName: channelNameLocked(snap, 0), FrequencyMHz: cur.FrequencyMHz}}

	if in.Mode == "analyze" {
		s.Mode, s.DwellS = "analyze", int(discMinDwell/time.Second)
		res := &DiscResult{Key: "current", Preset: lc.GetModemPreset().String(), PresetName: cur.PresetName,
			FrequencyMHz: cur.FrequencyMHz, Status: "pending", HeardNodes: []DiscNode{}}
		if name := snap.Channels[0].GetSettings().GetName(); name != "" {
			res.ChannelName = name
		}
		s.Results = []*DiscResult{res}
	} else {
		if in.Mode != "" && in.Mode != "scan" {
			return nil, fmt.Errorf("unknown mode %q", in.Mode)
		}
		dwell := time.Duration(in.DwellMin * float64(time.Minute))
		if dwell < discMinDwell || dwell > discMaxDwell {
			return nil, errors.New("listen for between 1 minute and 3 hours on each preset")
		}
		s.DwellS = int(dwell / time.Second)
		allowed := map[string]PresetOption{}
		for _, p := range d.DiscoveryPresets() {
			allowed[p.Preset] = p
		}
		seen := map[string]bool{}
		for _, name := range in.Presets {
			p, ok := allowed[strings.ToUpper(name)]
			if !ok {
				return nil, fmt.Errorf("preset %q isn't available in %s", name, region)
			}
			if seen[p.Preset] {
				continue
			}
			seen[p.Preset] = true
			s.Results = append(s.Results, &DiscResult{Key: p.Preset, Preset: p.Preset, PresetName: p.Name,
				FrequencyMHz: p.FrequencyMHz, Status: "pending", HeardNodes: []DiscNode{}})
		}
		for _, key := range in.Beacons {
			v, err := d.beacon(key)
			if err != nil {
				return nil, err
			}
			if !v.RegionOK {
				return nil, fmt.Errorf("the beacon from %s advertises a mesh in %s, not %s", v.From, v.Region, region)
			}
			preset, cs, err := beaconTarget(v)
			if err != nil {
				return nil, err
			}
			k := preset.String()
			if v.Offer != "" {
				k += "|" + v.Key
			}
			if seen[k] {
				continue
			}
			seen[k] = true
			res := &DiscResult{Key: k, Preset: preset.String(), PresetName: phy.Presets[preset].Display,
				FrequencyMHz: v.FrequencyMHz, Status: "pending", HeardNodes: []DiscNode{}, BeaconKey: v.Key}
			if v.Offer != "" {
				raw, _ := proto.Marshal(cs)
				res.ChannelName, res.Offer = cs.GetName(), base64.StdEncoding.EncodeToString(raw)
			}
			s.Results = append(s.Results, res)
		}
		if len(s.Results) == 0 {
			return nil, errors.New("choose at least one preset to scan")
		}
	}

	d.mu.Lock()
	if d.scan != nil || d.restoring {
		d.mu.Unlock()
		return nil, ErrScanning
	}
	base := d.ctx
	if base == nil {
		d.mu.Unlock()
		return nil, ErrOffline
	}
	ctx, cancel := context.WithCancel(base)
	r := &scanRun{cancel: cancel, done: make(chan struct{}), s: s}
	d.scan = r
	d.mu.Unlock()

	d.saveDiscovery(s)
	if s.Mode == "analyze" {
		d.logf("info", "discovery: analysing %s for a minute", s.Results[0].PresetName)
	} else {
		labels := make([]string, len(s.Results))
		for i, res := range s.Results {
			labels[i] = resultLabel(res)
		}
		d.logf("info", "discovery: scanning %s, %s each; home is %s on %.3f MHz", strings.Join(labels, ", "),
			dwell(s.DwellS), s.Home.PresetName, s.Home.FrequencyMHz)
	}
	go d.runScan(ctx, base, r)
	return d.ActiveDiscovery(), nil
}

func dwell(sec int) string {
	if sec%60 == 0 {
		return fmt.Sprintf("%d min", sec/60)
	}
	return fmt.Sprintf("%d s", sec)
}

func (d *Device) runScan(ctx, base context.Context, r *scanRun) {
	defer func() {
		r.cancel()
		d.mu.Lock()
		if d.scan == r {
			d.scan = nil
		}
		d.mu.Unlock()
		close(r.done)
		d.m.publishStatus(d)
	}()
	s := r.s
	failed := ""
	for i, res := range s.Results {
		if ctx.Err() != nil {
			break
		}
		r.mu.Lock()
		s.Current = i
		r.mu.Unlock()
		if s.Mode == "scan" {
			r.mu.Lock()
			res.Status = "tuning"
			r.mu.Unlock()
			d.stage(r, "Shifting to "+resultLabel(res), time.Time{})
			if err := d.tune(ctx, r, res); err != nil {
				r.mu.Lock()
				res.Status, res.Error = "failed", err.Error()
				r.mu.Unlock()
				if ctx.Err() != nil {
					break
				}
				var lost errNodeLost
				if errors.As(err, &lost) {
					failed = err.Error()
					break
				}
				d.logf("warn", "discovery: %s skipped: %v", resultLabel(res), err)
				continue
			}
		}
		d.dwell(ctx, r, res)
	}

	r.mu.Lock()
	s.Current = -1
	for _, res := range s.Results {
		if res.Status == "pending" || res.Status == "tuning" {
			res.Status = "skipped"
		}
	}
	rankResults(s)
	r.mu.Unlock()

	if s.Mode == "scan" && s.Changed && base.Err() == nil {
		r.mu.Lock()
		s.State = "restoring"
		r.mu.Unlock()
		d.stage(r, "Restoring "+s.Home.PresetName, time.Time{})
		if err := d.restoreHome(base, s); err != nil {
			d.logf("error", "discovery: couldn't put the node's settings back: %v (MeshDeck tries again when it reconnects)", err)
			r.mu.Lock()
			s.Error = "Couldn't put the node's own settings back yet: " + err.Error() + ". MeshDeck tries again when the node reconnects."
			r.mu.Unlock()
		} else {
			r.mu.Lock()
			s.Restored = true
			r.mu.Unlock()
		}
	}

	r.mu.Lock()
	s.Ended = time.Now().UnixMilli()
	s.StageEnds = 0
	switch {
	case failed != "":
		s.State, s.Error, s.Stage = "failed", failed, "Scan failed"
	case ctx.Err() != nil && base.Err() == nil:
		s.State, s.Stage = "cancelled", "Scan cancelled"
	case base.Err() != nil:
		s.State, s.Stage = "failed", "Interrupted"
		if s.Error == "" && s.Changed && !s.Restored {
			s.Error = "MeshDeck stopped during the scan. The node's own settings are put back when it next connects."
		}
	default:
		s.State, s.Stage = "done", "Finished"
	}
	d.publishScanLocked(r, true)
	r.mu.Unlock()
	d.logf("info", "discovery %s: %s", s.State, s.Summary)
}

type errNodeLost struct{ error }

// waitConnected waits until the device is connected again after t0.
func (d *Device) waitConnected(ctx context.Context, t0 time.Time, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		d.mu.Lock()
		ok := d.state == "connected" && !d.since.Before(t0)
		d.mu.Unlock()
		if ok {
			return nil
		}
		if time.Now().After(deadline) {
			return errNodeLost{fmt.Errorf("the node didn't come back within %s", timeout)}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// applyRadio writes slot 0 and the LoRa settings (when they differ from the node's, or always with
// force: the mirror can be stale right after a retune), then waits for the node to come back.
// It reports whether anything was written.
func (d *Device) applyRadio(ctx context.Context, ch *pb.Channel, lc *pb.Config_LoRaConfig, force bool) (bool, error) {
	snap := d.Snapshot()
	var curCh *pb.Channel
	if len(snap.Channels) > 0 {
		curCh = snap.Channels[0]
	}
	needCh := force || curCh == nil || !proto.Equal(curCh.GetSettings(), ch.GetSettings()) || curCh.GetRole() != ch.GetRole()
	needLora := force || !proto.Equal(snap.Config.GetLora(), lc)
	if !needCh && !needLora {
		return false, nil
	}
	t0 := time.Now()
	if needCh {
		if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetChannel{SetChannel: ch}}); err != nil {
			return true, fmt.Errorf("setting the primary channel: %w", err)
		}
	}
	if needLora {
		if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetConfig{SetConfig: &pb.Config{
			PayloadVariant: &pb.Config_Lora{Lora: lc}}}}); err != nil {
			return true, fmt.Errorf("setting the LoRa config: %w", err)
		}
	}
	// A preset change reboots most firmware; reconnect anyway so the mirror is fresh.
	select {
	case <-ctx.Done():
		return true, ctx.Err()
	case <-time.After(2 * time.Second):
	}
	d.Reconnect()
	return true, d.waitConnected(ctx, t0, discTuneTimeout)
}

// tune moves the node to the result's preset on its default slot, with the right primary channel.
func (d *Device) tune(ctx context.Context, r *scanRun, res *DiscResult) error {
	home, _, err := decodeHome(r.s.Home)
	if err != nil {
		return err
	}
	preset := pb.Config_LoRaConfig_ModemPreset(pb.Config_LoRaConfig_ModemPreset_value[res.Preset])
	lc := proto.Clone(home).(*pb.Config_LoRaConfig)
	lc.UsePreset, lc.ModemPreset, lc.ChannelNum, lc.OverrideFrequency = true, preset, 0, 0
	cs := &pb.ChannelSettings{Psk: []byte{1}} // the public default channel, no MQTT, no position
	if res.Offer != "" {
		raw, err := base64.StdEncoding.DecodeString(res.Offer)
		if err != nil {
			return err
		}
		var offered pb.ChannelSettings
		if err := proto.Unmarshal(raw, &offered); err != nil {
			return err
		}
		cs = &pb.ChannelSettings{Name: offered.GetName(), Psk: offered.GetPsk()}
	}
	ch := &pb.Channel{Index: 0, Role: pb.Channel_PRIMARY, Settings: cs}
	r.mu.Lock()
	r.s.Changed = true
	r.mu.Unlock()
	d.stage(r, "Reconnecting on "+resultLabel(res), time.Time{})
	if _, err := d.applyRadio(ctx, ch, lc, false); err != nil {
		return err
	}
	snap := d.Snapshot()
	got := snap.Config.GetLora()
	if !got.GetUsePreset() || got.GetModemPreset() != preset {
		return fmt.Errorf("the node didn't switch to %s", res.PresetName)
	}
	if v := loraView(snap); v != nil {
		r.mu.Lock()
		res.FrequencyMHz = v.FrequencyMHz
		r.mu.Unlock()
	}
	return nil
}

func decodeHome(h *DiscHome) (*pb.Config_LoRaConfig, *pb.Channel, error) {
	if h == nil {
		return nil, nil, errors.New("the node's own settings weren't saved")
	}
	lr, err := base64.StdEncoding.DecodeString(h.Lora)
	if err != nil {
		return nil, nil, err
	}
	cr, err := base64.StdEncoding.DecodeString(h.Channel)
	if err != nil {
		return nil, nil, err
	}
	var lc pb.Config_LoRaConfig
	var ch pb.Channel
	if err := proto.Unmarshal(lr, &lc); err != nil {
		return nil, nil, err
	}
	if err := proto.Unmarshal(cr, &ch); err != nil {
		return nil, nil, err
	}
	ch.Index, ch.Role = 0, pb.Channel_PRIMARY
	return &lc, &ch, nil
}

// dwell listens on the current setting and fills res.
func (d *Device) dwell(ctx context.Context, r *scanRun, res *DiscResult) {
	me := d.NodeNum()
	start := time.Now()
	end := start.Add(time.Duration(r.s.DwellS) * time.Second)
	col := newCollector(me)
	r.mu.Lock()
	r.col, r.cur = col, res
	res.Status, res.Started = "dwelling", start.UnixMilli()
	if r.s.Mode == "analyze" {
		cut := time.Now().Add(-discRecent).Unix()
		d.mu.Lock()
		for _, n := range d.nodes {
			if !n.Local && n.LastHeard >= cut && !n.ViaMQTT {
				res.RecentNodes++
			}
		}
		d.mu.Unlock()
	}
	r.mu.Unlock()
	d.stage(r, "Listening on "+resultLabel(res), end)
	go d.requestLocalStats()

	pub := time.NewTicker(discPublishEvery)
	defer pub.Stop()
	stats := time.NewTicker(discStatsEvery)
	defer stats.Stop()
	final := time.NewTimer(time.Until(end.Add(-3 * time.Second)))
	defer final.Stop()
	finish := time.NewTimer(time.Until(end))
	defer finish.Stop()
	lastSave := time.Now()
	cancelled := false
loop:
	for {
		select {
		case <-ctx.Done():
			cancelled = true
			break loop
		case <-final.C:
			go d.requestLocalStats() // a last reading just before the dwell ends
		case <-stats.C:
			go d.requestLocalStats()
		case now := <-pub.C:
			if !now.Before(end) {
				break loop
			}
			r.mu.Lock()
			d.publishScanLocked(r, now.Sub(lastSave) > 30*time.Second)
			r.mu.Unlock()
			if now.Sub(lastSave) > 30*time.Second {
				lastSave = now
			}
		case <-finish.C:
			break loop
		}
	}
	r.mu.Lock()
	col.fill(res, d)
	r.col, r.cur = nil, nil
	res.Ended = time.Now().UnixMilli()
	res.Status = "done"
	if cancelled {
		res.Status = "partial"
	}
	d.publishScanLocked(r, true)
	r.mu.Unlock()
	d.logf("info", "discovery: %s heard %s (%d direct), %s", resultLabel(res), plural(res.Nodes, "node", "nodes"), res.Direct, plural(res.Packets, "packet", "packets"))
}

// restoreHome puts the node's own LoRa settings and primary channel back, retrying for a while.
func (d *Device) restoreHome(ctx context.Context, s *Discovery) error {
	lc, ch, err := decodeHome(s.Home)
	if err != nil {
		return err
	}
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(15 * time.Second):
			}
		}
		if err := d.waitConnected(ctx, time.Time{}, discTuneTimeout); err != nil {
			last = err
			if ctx.Err() != nil {
				return err
			}
			continue
		}
		if _, err := d.applyRadio(ctx, ch, lc, true); err != nil {
			last = err
			if ctx.Err() != nil {
				return err
			}
			continue
		}
		if d.homeMatches(lc, ch) {
			d.logf("info", "discovery: the node is back on %s (%.3f MHz)", s.Home.PresetName, s.Home.FrequencyMHz)
			return nil
		}
		last = errors.New("the node didn't keep its own settings")
	}
	return last
}

func (d *Device) homeMatches(lc *pb.Config_LoRaConfig, ch *pb.Channel) bool {
	snap := d.Snapshot()
	return len(snap.Channels) > 0 && proto.Equal(snap.Channels[0].GetSettings(), ch.GetSettings()) &&
		proto.Equal(snap.Config.GetLora(), lc)
}

// resumeRestore finishes the restore of a scan that was interrupted (MeshDeck restarted, or the node
// dropped out and didn't come back in time). It runs each time the node connects.
func (d *Device) resumeRestore() {
	d.mu.Lock()
	if d.scan != nil || d.restoring || d.ctx == nil {
		d.mu.Unlock()
		return
	}
	d.restoring = true
	ctx := d.ctx
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.restoring = false
		d.mu.Unlock()
	}()
	for _, raw := range d.DiscoveryHistory() {
		var s Discovery
		if json.Unmarshal(raw, &s) != nil || s.Mode != "scan" || !s.Changed || s.Restored {
			continue
		}
		d.logf("warn", "discovery: scan %s didn't finish putting the node's settings back; restoring %s now", s.ID, s.Home.PresetName)
		if s.State == "running" {
			s.State, s.Stage = "failed", "Interrupted"
			for _, res := range s.Results {
				if res.Status == "pending" || res.Status == "tuning" || res.Status == "dwelling" {
					res.Status = "skipped"
				}
			}
			rankResults(&s)
		}
		s.Current = -1
		if err := d.restoreHome(ctx, &s); err != nil {
			d.logf("error", "discovery: restoring the node's settings failed: %v", err)
			return
		}
		s.Restored, s.Error = true, ""
		if s.Ended == 0 {
			s.Ended = time.Now().UnixMilli()
		}
		d.saveDiscovery(&s)
		raw, _ := json.Marshal(&s)
		d.m.bus.Publish("discovery", map[string]any{"device": d.cfg.ID, "session": json.RawMessage(raw)})
	}
}

// ------------------------------------------------------------------ ranking

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func better(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case *a > *b:
		return 1
	case *a < *b:
		return -1
	}
	return 0
}

// rankResults orders the measured results by distinct nodes, then neighbour diversity, then unique
// packets, then median SNR and RSSI (the order the Meshtastic apps document), and writes a summary.
func rankResults(s *Discovery) {
	var measured []int
	for i, res := range s.Results {
		res.Rank = 0
		if res.Status == "done" || res.Status == "partial" {
			measured = append(measured, i)
		}
	}
	sort.SliceStable(measured, func(x, y int) bool {
		a, b := s.Results[measured[x]], s.Results[measured[y]]
		if a.Nodes != b.Nodes {
			return a.Nodes > b.Nodes
		}
		if a.Neighbors != b.Neighbors {
			return a.Neighbors > b.Neighbors
		}
		if a.Unique != b.Unique {
			return a.Unique > b.Unique
		}
		if c := better(a.MedianSNR, b.MedianSNR); c != 0 {
			return c > 0
		}
		return better(a.MedianRSSI, b.MedianRSSI) > 0
	})
	for rank, i := range measured {
		s.Results[i].Rank = rank + 1
	}
	s.Best = -1
	switch {
	case len(measured) == 0:
		s.Summary = "Nothing was measured."
	case s.Results[measured[0]].Nodes == 0:
		s.Summary = "No Meshtastic traffic was heard."
		for _, i := range measured {
			if rx := s.Results[i].RadioRX; rx != nil && *rx > 0 {
				s.Summary = fmt.Sprintf("No nodes were decoded, but the radio received %d packets on %s: probably a mesh using another frequency slot or channel.", *rx, resultLabel(s.Results[i]))
				break
			}
		}
	default:
		s.Best = measured[0]
		b := s.Results[s.Best]
		s.Summary = fmt.Sprintf("%s is the busiest: %s heard (%d direct), %s.", resultLabel(b), plural(b.Nodes, "node", "nodes"), b.Direct, plural(b.Unique, "packet", "packets"))
		if s.Mode == "analyze" {
			s.Summary = fmt.Sprintf("%s: %s heard while listening (%d direct); %d heard in the last 2 hours.", resultLabel(b), plural(b.Nodes, "node", "nodes"), b.Direct, b.RecentNodes)
		} else if len(measured) > 1 {
			second := s.Results[measured[1]]
			if second.Nodes > 0 {
				s.Summary += fmt.Sprintf(" Next is %s with %s.", resultLabel(second), plural(second.Nodes, "node", "nodes"))
			}
		}
	}
}

// ------------------------------------------------------------------ applying a result

// ApplyDiscovery moves the node to a scanned preset: it is pinned to the frequency slot the mesh
// was found on, and a beacon's channel is added as a secondary channel. The primary channel stays.
func (d *Device) ApplyDiscovery(id, key string) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	s, err := d.loadDiscovery(id)
	if err != nil {
		return err
	}
	var res *DiscResult
	for _, x := range s.Results {
		if x.Key == key {
			res = x
		}
	}
	if res == nil {
		return fmt.Errorf("scan %s has no result %q", id, key)
	}
	snap := d.Snapshot()
	cur := snap.Config.GetLora()
	if cur == nil {
		return ErrOffline
	}
	preset := pb.Config_LoRaConfig_ModemPreset(pb.Config_LoRaConfig_ModemPreset_value[res.Preset])
	var cs *pb.ChannelSettings
	if res.Offer != "" {
		raw, err := base64.StdEncoding.DecodeString(res.Offer)
		if err != nil {
			return err
		}
		cs = &pb.ChannelSettings{}
		if err := proto.Unmarshal(raw, cs); err != nil {
			return err
		}
	}
	rp, err := phy.Resolve(phy.Options{Region: cur.GetRegion().String(), Preset: preset, PrimaryChannelName: cs.GetName()})
	if err != nil {
		return err
	}
	if cs != nil {
		has := false
		for _, ch := range snap.Channels {
			if ch != nil && ch.GetRole() != pb.Channel_DISABLED && ch.GetSettings().GetName() == cs.GetName() &&
				string(ch.GetSettings().GetPsk()) == string(cs.GetPsk()) {
				has = true
			}
		}
		if !has {
			if _, err := d.addSecondary(&pb.ChannelSettings{Name: cs.GetName(), Psk: cs.GetPsk()}); err != nil {
				return err
			}
		}
	}
	lc := proto.Clone(cur).(*pb.Config_LoRaConfig)
	lc.UsePreset, lc.ModemPreset, lc.OverrideFrequency = true, preset, 0
	lc.ChannelNum = uint32(rp.Slot + 1)
	if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetConfig{SetConfig: &pb.Config{
		PayloadVariant: &pb.Config_Lora{Lora: lc}}}}); err != nil {
		return err
	}
	d.logf("info", "discovery: switched to %s on %.3f MHz (slot %d)", resultLabel(res), rp.FrequencyMHz, rp.Slot+1)
	d.reloadSoon()
	return nil
}

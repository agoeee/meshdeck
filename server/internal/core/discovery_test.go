package core

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/mtclient/mtclienttest"
	"meshdeck/internal/store"
)

var homeKey = []byte("0123456789abcdef")

// privateHome gives the fake node a private primary channel, so the scan has to swap it and put it back.
func privateHome(t *testing.T, fake *mtclienttest.Node, d *Device) {
	t.Helper()
	fake.Update(func(s *mtclienttest.State) {
		s.Channels[0] = &pb.Channel{Index: 0, Role: pb.Channel_PRIMARY, Settings: &pb.ChannelSettings{Name: "Home", Psk: homeKey}}
	})
	d.Reconnect()
	waitFor(t, "private home channel", func() bool {
		snap := d.Snapshot()
		return d.Status().Connected && len(snap.Channels) > 0 && snap.Channels[0].GetSettings().GetName() == "Home"
	})
}

// meshes delivers traffic that depends on what the fake node is tuned to.
func meshes(fake *mtclienttest.Node, stop <-chan struct{}) {
	var id atomic.Uint32
	id.Store(5000)
	send := func(from uint32, hopsTaken uint32) {
		fake.Deliver(&pb.MeshPacket{From: from, To: 0xffffffff, Id: id.Add(1), HopStart: 3, HopLimit: 3 - hopsTaken,
			RelayNode: 0x77, RxSnr: 4.5, RxRssi: ptr[int32](-100),
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte("hi")}}})
	}
	for {
		select {
		case <-stop:
			return
		case <-time.After(150 * time.Millisecond):
		}
		lc := fake.Config().GetLora()
		ch0 := fake.Channels()[0].GetSettings()
		switch lc.GetModemPreset() {
		case pb.Config_LoRaConfig_MEDIUM_FAST:
			if ch0.GetName() == "" {
				send(0xa1, 0)
				send(0xa2, 1)
				send(0xa3, 2)
			}
		case pb.Config_LoRaConfig_LONG_FAST:
			if ch0.GetName() == "" {
				send(0xb1, 0)
			}
		case pb.Config_LoRaConfig_MEDIUM_SLOW:
			if ch0.GetName() == "Hikers" {
				send(0xc1, 0)
				send(0xc2, 0)
			}
		}
	}
}

func shortDwell(t *testing.T) {
	old := discMinDwell
	discMinDwell = 2 * time.Second
	t.Cleanup(func() { discMinDwell = old })
}

func waitLong(t *testing.T, what string, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func hikersBeacon(fake *mtclienttest.Node) {
	preset := pb.Config_LoRaConfig_MEDIUM_SLOW
	b, _ := proto.Marshal(&pb.MeshBeacon{Message: "Join the hikers", OfferPreset: &preset,
		OfferChannel: &pb.ChannelSettings{Name: "Hikers", Psk: []byte("hikers-demo-key!")}})
	fake.Deliver(&pb.MeshPacket{From: 0x55, To: 0xffffffff, Id: 777, HopStart: 3, HopLimit: 3,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_MESH_BEACON_APP, Payload: b}}})
}

func TestDiscoveryScan(t *testing.T) {
	shortDwell(t)
	_, fake, d := setup(t)
	privateHome(t, fake, d)
	homeLora := proto.Clone(fake.Config().GetLora()).(*pb.Config_LoRaConfig)

	hikersBeacon(fake)
	waitFor(t, "beacon", func() bool { return len(d.Beacons()) == 1 })
	b := d.Beacons()[0]
	if b.ChannelName != "Hikers" || b.PresetName != "MediumSlow" || !b.RegionOK || b.Joined || b.Message != "Join the hikers" {
		t.Fatalf("beacon: %+v", b)
	}

	stop := make(chan struct{})
	defer close(stop)
	go meshes(fake, stop)

	if _, err := d.StartDiscovery(DiscoveryInput{Presets: []string{"LONG_FAST", "MEDIUM_FAST"}, Beacons: []string{b.Key}, DwellMin: 3.0 / 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.StartDiscovery(DiscoveryInput{Presets: []string{"LONG_FAST"}, DwellMin: 3.0 / 60}); !errors.Is(err, ErrScanning) {
		t.Fatalf("second scan: %v", err)
	}
	if err := d.SetSection("config", "lora", json.RawMessage(`{"hop_limit": 5}`)); !errors.Is(err, ErrScanning) {
		t.Fatalf("settings during a scan: %v", err)
	}
	if !d.Status().Scanning {
		t.Fatal("status doesn't say scanning")
	}
	waitLong(t, "scan to finish", 90*time.Second, func() bool { return d.activeScan() == nil })

	hist := d.DiscoveryHistory()
	if len(hist) != 1 {
		t.Fatalf("history: %d", len(hist))
	}
	var s Discovery
	if err := json.Unmarshal(hist[0], &s); err != nil {
		t.Fatal(err)
	}
	if s.State != "done" || !s.Changed || !s.Restored || s.Error != "" {
		t.Fatalf("session: state %s changed %v restored %v error %q", s.State, s.Changed, s.Restored, s.Error)
	}
	byKey := map[string]*DiscResult{}
	for _, r := range s.Results {
		byKey[r.Key] = r
		t.Logf("%-28s rank %d nodes %d direct %d relayed %d neighbours %d packets %d status %s", r.Key, r.Rank, r.Nodes, r.Direct, r.Relayed, r.Neighbors, r.Packets, r.Status)
	}
	mf, lf, hk := byKey["MEDIUM_FAST"], byKey["LONG_FAST"], byKey["MEDIUM_SLOW|"+b.Key]
	if mf == nil || lf == nil || hk == nil {
		t.Fatalf("results: %v", byKey)
	}
	if mf.Nodes != 3 || mf.Direct != 1 || mf.Relayed != 2 || mf.Rank != 1 || s.Results[s.Best] != mf {
		t.Fatalf("MediumFast: %+v (best %d)", mf, s.Best)
	}
	if hk.Nodes != 2 || hk.Rank != 2 || hk.ChannelName != "Hikers" || lf.Nodes != 1 || lf.Rank != 3 {
		t.Fatalf("hikers %+v / longfast %+v", hk, lf)
	}
	if mf.MedianSNR == nil || *mf.MedianSNR != 4.5 || mf.MedianRSSI == nil || *mf.MedianRSSI != -100 {
		t.Fatalf("link quality: %v %v", mf.MedianSNR, mf.MedianRSSI)
	}
	// The node is back home: private channel and the original LoRa settings.
	if ch := fake.Channels()[0].GetSettings(); ch.GetName() != "Home" || string(ch.GetPsk()) != string(homeKey) {
		t.Fatalf("channel not restored: %v", ch)
	}
	if !proto.Equal(fake.Config().GetLora(), homeLora) {
		t.Fatalf("lora not restored: %v", fake.Config().GetLora())
	}

	// Apply the winner: MediumFast pinned to its default slot, primary channel untouched.
	if err := d.ApplyDiscovery(s.ID, mf.Key); err != nil {
		t.Fatal(err)
	}
	lc := fake.Config().GetLora()
	if lc.GetModemPreset() != pb.Config_LoRaConfig_MEDIUM_FAST || lc.GetChannelNum() == 0 || fake.Channels()[0].GetSettings().GetName() != "Home" {
		t.Fatalf("apply: %v", lc)
	}
	// Joining the beacon's mesh adds its channel.
	waitFor(t, "reconnect after apply", func() bool {
		return d.Status().Connected && d.Snapshot().Config.GetLora().GetModemPreset() == pb.Config_LoRaConfig_MEDIUM_FAST
	})
	slot, err := d.JoinBeacon(b.Key)
	if err != nil || slot != 1 {
		t.Fatalf("join: %d %v", slot, err)
	}
	if ch := fake.Channels()[1]; ch.GetRole() != pb.Channel_SECONDARY || ch.GetSettings().GetName() != "Hikers" {
		t.Fatalf("joined channel: %v", ch)
	}
}

func TestDiscoveryCancelRestores(t *testing.T) {
	shortDwell(t)
	_, fake, d := setup(t)
	privateHome(t, fake, d)
	if _, err := d.StartDiscovery(DiscoveryInput{Presets: []string{"SHORT_FAST", "MEDIUM_FAST"}, DwellMin: 1}); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "retune", 30*time.Second, func() bool {
		return fake.Config().GetLora().GetModemPreset() == pb.Config_LoRaConfig_SHORT_FAST && d.Status().Connected
	})
	time.Sleep(500 * time.Millisecond)
	if err := d.CancelDiscovery(); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "cancel", 60*time.Second, func() bool { return d.activeScan() == nil })
	var s Discovery
	_ = json.Unmarshal(d.DiscoveryHistory()[0], &s)
	if s.State != "cancelled" || !s.Restored {
		t.Fatalf("session: %s restored %v", s.State, s.Restored)
	}
	if fake.Config().GetLora().GetModemPreset() != pb.Config_LoRaConfig_LONG_FAST || fake.Channels()[0].GetSettings().GetName() != "Home" {
		t.Fatal("not restored after cancel")
	}
}

// A scan interrupted by MeshDeck stopping is restored when the node next connects.
func TestDiscoveryRestoresAfterRestart(t *testing.T) {
	shortDwell(t)
	dir := t.TempDir()
	fake, addr := serveFake(t)
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	bus := NewBus()
	ctx, cancel := context.WithCancel(context.Background())
	m, err := NewManager(ctx, st, bus, NewLogs(bus, 100))
	if err != nil {
		t.Fatal(err)
	}
	stt, _ := m.Add(DeviceInput{Name: "Test", Address: addr})
	d, _ := m.Device(stt.ID)
	waitFor(t, "connected", func() bool { return d.Status().Connected })
	privateHome(t, fake, d)
	if _, err := d.StartDiscovery(DiscoveryInput{Presets: []string{"SHORT_FAST"}, DwellMin: 1}); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "retune", 30*time.Second, func() bool {
		return fake.Config().GetLora().GetModemPreset() == pb.Config_LoRaConfig_SHORT_FAST && d.Status().Connected
	})
	m.Close() // MeshDeck stops mid-scan
	cancel()
	if fake.Config().GetLora().GetModemPreset() != pb.Config_LoRaConfig_SHORT_FAST {
		t.Fatal("expected the node to still be on the scan preset")
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	m2, err := NewManager(ctx2, st, bus, NewLogs(bus, 100))
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	d2, _ := m2.Device(stt.ID)
	waitLong(t, "restore after restart", 60*time.Second, func() bool {
		return fake.Config().GetLora().GetModemPreset() == pb.Config_LoRaConfig_LONG_FAST && fake.Channels()[0].GetSettings().GetName() == "Home"
	})
	waitLong(t, "session marked restored", 30*time.Second, func() bool {
		var s Discovery
		h := d2.DiscoveryHistory()
		return len(h) == 1 && json.Unmarshal(h[0], &s) == nil && s.Restored && s.State == "failed"
	})
}

func TestDiscoveryAnalyze(t *testing.T) {
	shortDwell(t)
	_, fake, d := setup(t)
	stop := make(chan struct{})
	defer close(stop)
	go meshes(fake, stop)
	dials := fake.Dials()
	if _, err := d.StartDiscovery(DiscoveryInput{Mode: "analyze"}); err != nil {
		t.Fatal(err)
	}
	waitLong(t, "analyze", 30*time.Second, func() bool { return d.activeScan() == nil })
	var s Discovery
	_ = json.Unmarshal(d.DiscoveryHistory()[0], &s)
	if s.State != "done" || s.Changed || len(s.Results) != 1 || s.Results[0].Nodes != 1 || fake.Dials() != dials {
		t.Fatalf("analyze: %+v %+v dials %d->%d", s, s.Results[0], dials, fake.Dials())
	}
}

func serveFake(t *testing.T) (*mtclienttest.Node, string) {
	t.Helper()
	fake := mtclienttest.New(0x1234abcd)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go fake.Serve(l)
	return fake, l.Addr().String()
}

package core

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/mtclient/mtclienttest"
	"meshdeck/internal/store"
)

func setup(t *testing.T) (*Manager, *mtclienttest.Node, *Device) {
	t.Helper()
	fake := mtclienttest.New(0x1234abcd)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go fake.Serve(l)

	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	bus := NewBus()
	m, err := NewManager(ctx, st, bus, NewLogs(bus, 100))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); cancel() })
	stt, err := m.Add(DeviceInput{Name: "Test", Address: l.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := m.Device(stt.ID)
	waitFor(t, "connected", func() bool { return d.Status().Connected })
	return m, fake, d
}

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestConnectStatus(t *testing.T) {
	_, _, d := setup(t)
	st := d.Status()
	if st.Node == nil || st.Node.NodeID != "!1234abcd" || st.Node.LongName != "Fake" {
		t.Fatalf("node: %+v", st.Node)
	}
	if st.LoRa == nil || st.LoRa.Region != "EU_868" || st.LoRa.PresetName != "LongFast" || st.LoRa.FrequencyMHz < 869 {
		t.Fatalf("lora: %+v", st.LoRa)
	}
	if len(st.Channels) != 1 || st.Channels[0].Name != "LongFast" {
		t.Fatalf("channels: %+v", st.Channels)
	}
}

func text(from, to uint32, ch uint32, s string) *pb.MeshPacket {
	return &pb.MeshPacket{From: from, To: to, Channel: ch, Id: mtclientID(), HopStart: 3, HopLimit: 2, RxSnr: 5.5, RxRssi: ptr[int32](-90),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte(s)}}}
}

var idc uint32 = 100

func mtclientID() uint32 { idc++; return idc }

func TestReceiveAndSendMessages(t *testing.T) {
	m, fake, d := setup(t)
	fake.Deliver(text(0x55, Broadcast, 0, "hello mesh"))
	fake.Deliver(text(0x55, fake.Num(), 0, "hello you"))
	waitFor(t, "messages", func() bool {
		cs, _ := m.store.Conversations(d.ID(), d.NodeNum())
		return len(cs) == 2
	})
	ms, _ := m.store.Messages(d.ID(), d.NodeNum(), store.Conversation{Channel: 0}, 0, 50)
	if len(ms) != 1 || ms[0].Text != "hello mesh" || ms[0].FromID != "!00000055" || *ms[0].Hops != 1 {
		t.Fatalf("channel messages: %+v", ms)
	}
	if d.Status().Unread != 0 || m.withUnread(d.Status()).Unread != 2 {
		t.Fatalf("unread")
	}
	// The sender now appears in the node list.
	found := false
	for _, n := range d.Nodes() {
		if n.Num == 0x55 && n.RSSI != nil && *n.RSSI == -90 {
			found = true
		}
	}
	if !found {
		t.Fatal("sender not in node list")
	}

	out, err := d.SendText(0x55, 0, "reply", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "packet at node", func() bool {
		for _, p := range fake.Packets() {
			if string(p.GetDecoded().GetPayload()) == "reply" && p.To == 0x55 && p.WantAck {
				return true
			}
		}
		return false
	})
	ack, _ := proto.Marshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: pb.Routing_NONE}})
	fake.Deliver(&pb.MeshPacket{From: 0x55, To: fake.Num(), Id: mtclientID(),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_ROUTING_APP, Payload: ack, RequestId: out.PacketID}}})
	waitFor(t, "delivered", func() bool {
		ms, _ := m.store.Messages(d.ID(), d.NodeNum(), store.Conversation{DM: true, Peer: 0x55}, 0, 50)
		return len(ms) == 2 && ms[1].Status == "delivered"
	})
	if _, err := d.SendText(Broadcast, 0, strings.Repeat("x", 300), 0, false); err == nil {
		t.Fatal("long message accepted")
	}
	pk, _ := m.store.Packets(store.PacketQuery{Device: d.ID()})
	if len(pk) < 4 {
		t.Fatalf("packets: %d", len(pk))
	}
}

func TestConfigAndChannels(t *testing.T) {
	_, fake, d := setup(t)
	cv, err := d.ConfigValues()
	if err != nil {
		t.Fatal(err)
	}
	var lora map[string]any
	_ = json.Unmarshal(cv.Config["lora"], &lora)
	if lora["region"] != "EU_868" {
		t.Fatalf("lora values: %v", lora)
	}
	lora["hop_limit"] = 5
	raw, _ := json.Marshal(lora)
	if err := d.SetSection("config", "lora", raw); err != nil {
		t.Fatal(err)
	}
	if fake.Config().GetLora().GetHopLimit() != 5 || fake.Config().GetLora().GetRegion() != pb.Config_LoRaConfig_EU_868 {
		t.Fatalf("fake lora: %v", fake.Config().GetLora())
	}
	if err := d.SetSection("module", "telemetry", json.RawMessage(`{"device_update_interval": 900}`)); err != nil {
		t.Fatal(err)
	}
	if fake.Modules().GetTelemetry().GetDeviceUpdateInterval() != 900 {
		t.Fatal("telemetry not set")
	}
	if err := d.SetOwner(OwnerView{LongName: "Base Station", ShortName: "BASE"}); err != nil {
		t.Fatal(err)
	}
	if fake.Owner().GetLongName() != "Base Station" {
		t.Fatal("owner not set")
	}
	if err := d.SetChannel(1, ChannelInput{Role: "SECONDARY", Name: "friends", PSK: "random256"}); err != nil {
		t.Fatal(err)
	}
	chs := fake.Channels()
	if len(chs) < 2 || chs[1].GetSettings().GetName() != "friends" || len(chs[1].GetSettings().GetPsk()) != 32 {
		t.Fatalf("channels: %v", chs)
	}
	if err := d.SetChannel(0, ChannelInput{Role: "SECONDARY"}); err == nil {
		t.Fatal("demoting primary accepted")
	}
	waitFor(t, "reconnected", func() bool {
		cs, _ := d.Channels()
		return d.Status().Connected && len(cs) == 8 && cs[1].Name == "friends"
	})
	u, err := d.ChannelURL(true)
	if err != nil || !strings.HasPrefix(u, "https://meshtastic.org/e/#") {
		t.Fatal(u, err)
	}
	if err := d.ImportChannels(u, true); err != nil {
		t.Fatal(err)
	}
	if len(Schema()) < 15 {
		t.Fatal("schema too small")
	}
}

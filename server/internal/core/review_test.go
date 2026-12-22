package core

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/store"
)

func channelLink(t *testing.T, chs ...*pb.ChannelSettings) string {
	t.Helper()
	b, err := proto.Marshal(&pb.ChannelSet{Settings: chs})
	if err != nil {
		t.Fatal(err)
	}
	return "https://meshtastic.org/e/#" + base64.RawURLEncoding.EncodeToString(b)
}

func TestImportAddsOnlyNewChannels(t *testing.T) {
	_, fake, d := setup(t)
	have := &pb.ChannelSettings{Psk: []byte{1}} // the default primary channel
	extra := &pb.ChannelSettings{Name: "Trail", Psk: []byte("0123456789abcdef")}
	if err := d.ImportChannels(channelLink(t, have, extra), false); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, ch := range fake.Channels() {
		if ch.GetRole() == pb.Channel_SECONDARY {
			named++
			if ch.GetSettings().GetName() != "Trail" {
				t.Fatalf("added %v", ch)
			}
		}
	}
	if named != 1 {
		t.Fatalf("%d channels added", named)
	}
}

func TestImportWithoutRoomChangesNothing(t *testing.T) {
	_, fake, d := setup(t)
	var many []*pb.ChannelSettings
	for _, n := range strings.Split("a b c d e f g h", " ") {
		many = append(many, &pb.ChannelSettings{Name: n, Psk: []byte("0123456789abcdef")})
	}
	if err := d.ImportChannels(channelLink(t, many...), false); err == nil {
		t.Fatal("eight channels fitted into seven slots")
	}
	for _, p := range fake.Packets() {
		var am pb.AdminMessage
		if p.GetDecoded().GetPortnum() == pb.PortNum_ADMIN_APP && proto.Unmarshal(p.GetDecoded().GetPayload(), &am) == nil && am.GetBeginEditSettings() {
			t.Fatal("an edit was begun and never committed")
		}
	}
}

// An ack handled before the message is stored would leave it "sent" for good.
func TestAckWaitsForTheMessage(t *testing.T) {
	m, _, d := setup(t)
	ack, _ := proto.Marshal(&pb.Routing{Variant: &pb.Routing_ErrorReason{ErrorReason: pb.Routing_NO_CHANNEL}})
	msg := &store.Message{Device: d.ID(), PacketID: 42, From: d.NodeNum(), To: 0x55, Text: "hi", Direction: "out", Status: "sent"}
	d.mu.Lock()
	d.pending[42] = pending{kind: "message", target: 0x55}
	d.mu.Unlock()

	d.sendMu.Lock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.onRouting(&pb.MeshPacket{From: d.NodeNum()}, &pb.Data{RequestId: 42, Payload: ack}, d.NodeNum())
	}()
	if err := m.store.AddMessage(msg); err != nil {
		t.Fatal(err)
	}
	d.sendMu.Unlock()
	<-done
	ms, _ := m.store.Messages(d.ID(), d.NodeNum(), store.Conversation{DM: true, Peer: 0x55}, 0, 10)
	if len(ms) != 1 || ms[0].Status != "failed" || ms[0].Error != "NO_CHANNEL" {
		t.Fatalf("%+v", ms)
	}
}

func TestPacketsCarryTheirSequenceNumber(t *testing.T) {
	m, fake, d := setup(t)
	fake.Deliver(text(0x55, Broadcast, 0, "ünïcode \"quoted\" 😀"))
	waitFor(t, "packet", func() bool {
		pk, _ := m.store.Packets(store.PacketQuery{Device: d.ID(), Port: "TEXT_MESSAGE"})
		return len(pk) == 1
	})
	pk, _ := m.store.Packets(store.PacketQuery{Device: d.ID(), Port: "TEXT_MESSAGE"})
	var p Packet
	if err := json.Unmarshal(pk[0], &p); err != nil || p.Seq == 0 || p.Summary != "ünïcode \"quoted\" 😀" || *p.SNR != 5.5 {
		t.Fatalf("%s, %v", pk[0], err)
	}
}

func TestUnknownTracerouteSNR(t *testing.T) {
	if v := snrs([]int32{-128, 10}); v[0] != nil || *v[1] != 2.5 {
		t.Fatalf("%v", v)
	}
}

func TestOneStatsReadingHasNoDelta(t *testing.T) {
	c := newCollector(1)
	c.localStats(&pb.LocalStats{NumPacketsRx: 7})
	if counterDelta(c.first, c.last, (*pb.LocalStats).GetNumPacketsRx) != nil {
		t.Fatal("one reading gave a delta")
	}
	c.localStats(&pb.LocalStats{NumPacketsRx: 9})
	if v := counterDelta(c.first, c.last, (*pb.LocalStats).GetNumPacketsRx); v == nil || *v != 2 {
		t.Fatalf("delta %v", v)
	}
}

func TestDuplicateAddress(t *testing.T) {
	m, _, d := setup(t)
	if _, err := m.Add(DeviceInput{Address: d.config().Address}); err == nil {
		t.Fatal("same address added twice")
	}
	on := false
	st, err := m.Add(DeviceInput{Name: strings.Repeat("ü", 80), Address: "192.0.2.1", Enabled: &on})
	if err != nil || st.Name != strings.Repeat("ü", 60) {
		t.Fatalf("%q, %v", st.Name, err)
	}
	if _, err := m.Update(st.ID, DeviceInput{Address: d.config().Address}); err == nil {
		t.Fatal("moved to an address that's in use")
	}
}

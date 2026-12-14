// Command fakenode is a development aid: a fake Meshtastic node on TCP (like a WiFi board on port
// 4403) that makes up mesh traffic, so the GUI can be built and tried without a radio.
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"time"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/mtclient/mtclienttest"
)

type sim struct {
	num        uint32
	long, shrt string
	hw         pb.HardwareModel
	lat, lon   float64
	battery    uint32
}

var names = []struct{ long, short string }{
	{"Arthur's Seat", "ARTH"}, {"Leith Docks", "LETH"}, {"Pentland Hut", "PENT"}, {"Portobello Base", "PORT"},
	{"Calton Hill", "CALT"}, {"Musselburgh", "MUSS"}, {"Dalkeith Rover", "DALK"}, {"Queensferry", "QFRY"},
	{"Livingston", "LIVI"}, {"North Berwick Law", "NBLW"}, {"Burntisland Links", "BURN"}, {"Kirkcaldy", "KIRK"},
	{"Penicuik Mobile", "PENI"}, {"Cramond Is.", "CRAM"}, {"Gorgie Solar", "GORG"}, {"Haddington", "HADD"},
	{"Bathgate", "BATH"}, {"Dunbar Harbour", "DUNB"}, {"Peebles Hill", "PEEB"}, {"Linlithgow", "LINL"},
	{"Tranent", "TRAN"}, {"Roslin Glen", "ROSL"}, {"Balerno", "BALE"}, {"Bo'ness", "BONS"},
}
var hws = []pb.HardwareModel{pb.HardwareModel_HELTEC_V3, pb.HardwareModel_RAK4631, pb.HardwareModel_TBEAM, pb.HardwareModel_T_ECHO, pb.HardwareModel_STATION_G2, pb.HardwareModel_HELTEC_WIRELESS_TRACKER}
var chatter = []string{"Morning all, signal good from here", "Anyone hearing the new repeater?", "Testing 1 2 3", "Solar node back up after the storm",
	"SNR is great tonight", "Heading up the hill with a T-Echo", "👍", "Copy that", "Is the MQTT bridge still running?", "Nice one, heard you via 2 hops"}

func main() {
	addr := flag.String("listen", "127.0.0.1:4403", "TCP address to serve the node on")
	flag.Parse()
	n := mtclienttest.New(0x3f0a91c2)
	n.Update(func(s *mtclienttest.State) {
		s.Owner.LongName, s.Owner.ShortName = "Umbrel Base", "UMBR"
		s.Owner.HwModel = pb.HardwareModel_STATION_G2
		s.Channels = append(s.Channels[:1], &pb.Channel{Index: 1, Role: pb.Channel_SECONDARY, Settings: &pb.ChannelSettings{Name: "Lothians", Psk: make([]byte, 16)}})
		for len(s.Channels) < 8 {
			s.Channels = append(s.Channels, &pb.Channel{Index: int32(len(s.Channels)), Role: pb.Channel_DISABLED, Settings: &pb.ChannelSettings{}})
		}
	})
	var nodes []*sim
	for i, nm := range names {
		nodes = append(nodes, &sim{num: 0x10000000 + uint32(i)*0x1111, long: nm.long, shrt: nm.short, hw: hws[i%len(hws)],
			lat: 55.95 + (rand.Float64()-0.5)*0.35, lon: -3.19 + (rand.Float64()-0.5)*0.7, battery: uint32(40 + rand.IntN(61))})
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake Meshtastic node !%08x on %s", n.Num(), *addr)
	go n.Serve(l)

	id := uint32(1000)
	pkt := func(from *sim, to uint32, ch uint32, port pb.PortNum, payload []byte) *pb.MeshPacket {
		id++
		hs := uint32(3)
		hl := uint32(rand.IntN(4))
		rssi := int32(-125 + rand.IntN(60))
		return &pb.MeshPacket{From: from.num, To: to, Channel: ch, Id: id, HopStart: hs, HopLimit: hl, RxTime: proto.Uint32(uint32(time.Now().Unix())),
			RxSnr: float32(math.Round((rand.Float64()*22-15)*4) / 4), RxRssi: &rssi,
			PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: port, Payload: payload}}}
	}
	// Which simulated nodes the radio hears depends on its preset and primary channel, so a
	// discovery scan finds different meshes: the public LongFast mesh (everyone), a smaller public
	// MediumFast one, a private ShortFast one we have no key for, and "Hikers" on MediumSlow,
	// which a LongFast node advertises with a mesh beacon.
	hikersKey := []byte("hikers-demo-key!")
	audible := func() (list []*sim, encrypted bool) {
		lc := n.Config().GetLora()
		chs := n.Channels()
		var cs *pb.ChannelSettings
		if len(chs) > 0 {
			cs = chs[0].GetSettings()
		}
		public := cs.GetName() == "" && len(cs.GetPsk()) == 1 && cs.GetPsk()[0] == 1
		if !lc.GetUsePreset() || lc.GetOverrideFrequency() != 0 {
			return nil, false
		}
		switch lc.GetModemPreset() {
		case pb.Config_LoRaConfig_LONG_FAST:
			if public || lc.GetChannelNum() != 0 {
				return nodes, !public
			}
		case pb.Config_LoRaConfig_MEDIUM_FAST:
			if public || lc.GetChannelNum() != 0 {
				return nodes[3:10], !public
			}
		case pb.Config_LoRaConfig_SHORT_FAST:
			return nodes[20:22], true
		case pb.Config_LoRaConfig_MEDIUM_SLOW:
			if cs.GetName() == "Hikers" || lc.GetChannelNum() != 0 {
				return nodes[12:17], string(cs.GetPsk()) != string(hikersKey)
			}
		}
		return nil, false
	}
	presetOf := func() string {
		lc := n.Config().GetLora()
		chs := n.Channels()
		return fmt.Sprintf("%v/%d/%x", lc.GetModemPreset(), lc.GetChannelNum(), chs[0].GetSettings().GetPsk())
	}
	encrypt := func(p *pb.MeshPacket, enc bool) *pb.MeshPacket {
		if enc {
			b := make([]byte, 20+rand.IntN(40))
			for i := range b {
				b[i] = byte(rand.IntN(256))
			}
			p.PayloadVariant = &pb.MeshPacket_Encrypted{Encrypted: b}
		}
		return p
	}
	beacon := func() {
		preset := pb.Config_LoRaConfig_MEDIUM_SLOW
		b, _ := proto.Marshal(&pb.MeshBeacon{Message: "Hikers mesh: weekend walks in the Pentlands, all welcome",
			OfferChannel: &pb.ChannelSettings{Name: "Hikers", Psk: hikersKey}, OfferPreset: &preset})
		n.Deliver(pkt(nodes[5], 0xffffffff, 0, pb.PortNum_MESH_BEACON_APP, b))
	}

	start := time.Now()
	dials := 0
	tuned := presetOf()
	var rx, tx, dupe, relay uint32
	for i := 0; ; i++ {
		time.Sleep(time.Duration(800+rand.IntN(2500)) * time.Millisecond)
		if t := presetOf(); t != tuned {
			// A retune reboots a real node: its counters start again.
			tuned, start = t, time.Now()
			rx, tx, dupe, relay = 0, 0, 0, 0
			log.Printf("retuned to %s", t)
		}
		heard, enc := audible()
		if d := n.Dials(); d != dials {
			// A client (re)connected: the nodes in range introduce themselves.
			dials = d
			time.Sleep(time.Second)
			for _, s := range heard {
				u, _ := proto.Marshal(&pb.User{Id: fmt.Sprintf("!%08x", s.num), LongName: s.long, ShortName: s.shrt, HwModel: s.hw, PublicKey: make([]byte, 32)})
				n.Deliver(encrypt(pkt(s, 0xffffffff, 0, pb.PortNum_NODEINFO_APP, u), enc))
				la, lo := int32(s.lat*1e7), int32(s.lon*1e7)
				b, _ := proto.Marshal(&pb.Position{LatitudeI: &la, LongitudeI: &lo, Time: uint32(time.Now().Unix())})
				n.Deliver(encrypt(pkt(s, 0xffffffff, 0, pb.PortNum_POSITION_APP, b), enc))
			}
			if len(heard) == len(nodes) && !enc {
				beacon()
			}
		}
		if i%5 == 0 {
			cu, au := float32(1+rand.Float64()*3), float32(rand.Float64())
			if len(heard) > 0 {
				cu, au = float32(4+rand.Float64()*14)*float32(len(heard))/float32(len(nodes))+1, float32(1+rand.Float64()*3)
			}
			b, _ := proto.Marshal(&pb.Telemetry{Variant: &pb.Telemetry_LocalStats{LocalStats: &pb.LocalStats{
				UptimeSeconds: uint32(time.Since(start).Seconds()), ChannelUtilization: cu, AirUtilTx: au,
				NumPacketsTx: tx, NumPacketsRx: rx, NumPacketsRxBad: rx / 40, NumOnlineNodes: uint32(len(heard)),
				NumTotalNodes: uint32(len(nodes) + 6), NumRxDupe: dupe, NumTxRelay: relay, NumTxRelayCanceled: relay / 4, NoiseFloor: int32(-121 + rand.IntN(6))}}})
			self := &sim{num: n.Num()}
			p := pkt(self, n.Num(), 0, pb.PortNum_TELEMETRY_APP, b)
			p.RxRssi, p.RxSnr, p.HopStart, p.HopLimit = nil, 0, 0, 0
			n.Deliver(p)
		}
		if len(heard) == 0 {
			continue
		}
		if len(heard) == len(nodes) && !enc && i%40 == 39 {
			beacon()
		}
		s := heard[rand.IntN(len(heard))]
		rx++
		var p *pb.MeshPacket
		switch r := rand.IntN(100); {
		case r < 30:
			s.lat += (rand.Float64() - 0.5) * 0.002
			s.lon += (rand.Float64() - 0.5) * 0.002
			la, lo, alt := int32(s.lat*1e7), int32(s.lon*1e7), int32(20+rand.IntN(300))
			b, _ := proto.Marshal(&pb.Position{LatitudeI: &la, LongitudeI: &lo, Altitude: &alt, Time: uint32(time.Now().Unix())})
			p = pkt(s, 0xffffffff, 0, pb.PortNum_POSITION_APP, b)
		case r < 60:
			v := 3.3 + float32(s.battery)/100
			cu, au := float32(2+rand.Float64()*18), float32(rand.Float64()*4)
			b, _ := proto.Marshal(&pb.Telemetry{Time: uint32(time.Now().Unix()), Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{
				BatteryLevel: &s.battery, Voltage: &v, ChannelUtilization: &cu, AirUtilTx: &au}}})
			p = pkt(s, 0xffffffff, 0, pb.PortNum_TELEMETRY_APP, b)
		case r < 70:
			u, _ := proto.Marshal(&pb.User{Id: fmt.Sprintf("!%08x", s.num), LongName: s.long, ShortName: s.shrt, HwModel: s.hw, PublicKey: make([]byte, 32)})
			p = pkt(s, 0xffffffff, 0, pb.PortNum_NODEINFO_APP, u)
		case r < 80:
			ch := uint32(0)
			if rand.IntN(3) == 0 && len(heard) == len(nodes) {
				ch = 1
			}
			p = pkt(s, 0xffffffff, ch, pb.PortNum_TEXT_MESSAGE_APP, []byte(chatter[rand.IntN(len(chatter))]))
		case r < 83 && len(heard) == len(nodes):
			p = pkt(s, n.Num(), 0, pb.PortNum_TEXT_MESSAGE_APP, []byte("Hi Umbrel, are you receiving me?"))
		case r < 90:
			b, _ := proto.Marshal(&pb.NeighborInfo{NodeId: s.num})
			p = pkt(s, 0xffffffff, 0, pb.PortNum_NEIGHBORINFO_APP, b)
		default:
			t := float32(8 + rand.Float64()*8)
			h := float32(60 + rand.Float64()*30)
			pr := float32(990 + rand.Float64()*30)
			b, _ := proto.Marshal(&pb.Telemetry{Variant: &pb.Telemetry_EnvironmentMetrics{EnvironmentMetrics: &pb.EnvironmentMetrics{Temperature: &t, RelativeHumidity: &h, BarometricPressure: &pr}}})
			p = pkt(s, 0xffffffff, 0, pb.PortNum_TELEMETRY_APP, b)
		}
		n.Deliver(encrypt(p, enc))
		if rand.IntN(3) == 0 {
			dupe++
		}
		if rand.IntN(4) == 0 {
			relay++
			tx++
		}
	}
}

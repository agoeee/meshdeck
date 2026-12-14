package core

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/store"
)

const Broadcast = 0xffffffff

// Packet is one packet as the GUI shows it.
type Packet struct {
	Seq         int64    `json:"seq"`
	Device      string   `json:"device"`
	Time        int64    `json:"time"`
	Direction   string   `json:"direction"` // rx | tx
	Kind        string   `json:"kind"`      // delivered | ours | local | undecryptable
	ID          uint32   `json:"id"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Channel     int      `json:"channel"`
	ChannelName string   `json:"channel_name"`
	Port        string   `json:"port"`
	HopLimit    uint32   `json:"hop_limit"`
	HopStart    uint32   `json:"hop_start"`
	WantAck     bool     `json:"want_ack"`
	ViaMQTT     bool     `json:"via_mqtt"`
	NextHop     uint32   `json:"next_hop"`
	RelayNode   uint32   `json:"relay_node"`
	RSSI        *int32   `json:"rssi"`
	SNR         *float32 `json:"snr"`
	Size        int      `json:"size"`
	PKI         bool     `json:"pki"`
	Summary     string   `json:"summary"`
	Payload     any      `json:"payload"`
	RequestID   uint32   `json:"request_id,omitempty"`
}

func portName(p pb.PortNum) string {
	n := strings.TrimSuffix(p.String(), "_APP")
	return n
}

// PortLabel is a friendly name for a port ("TEXT_MESSAGE" → "Text Message").
func PortLabel(p string) string {
	words := strings.Split(strings.ToLower(p), "_")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func newPacket(device string, p *pb.MeshPacket, direction, kind string) *Packet {
	r := &Packet{
		Device: device, Direction: direction, Kind: kind, ID: p.GetId(),
		From: store.NodeID(p.GetFrom()), To: store.NodeID(p.GetTo()), Channel: int(p.GetChannel()),
		HopLimit: p.GetHopLimit(), HopStart: p.GetHopStart(), WantAck: p.GetWantAck(), ViaMQTT: p.GetViaMqtt(),
		NextHop: p.GetNextHop(), RelayNode: p.GetRelayNode(), PKI: p.GetPkiEncrypted(),
	}
	if p.GetRxRssi() != 0 {
		v := p.GetRxRssi()
		r.RSSI = &v
	}
	if p.GetRxSnr() != 0 || p.GetRxRssi() != 0 {
		v := p.GetRxSnr()
		r.SNR = &v
	}
	if d := p.GetDecoded(); d != nil {
		r.Port = portName(d.GetPortnum())
		r.Size = len(d.GetPayload())
		r.Summary = summarize(d)
		r.Payload = payloadJSON(d)
		r.RequestID = d.GetRequestId()
	} else {
		r.Port = "ENCRYPTED"
		r.Size = len(p.GetEncrypted())
		r.Summary = fmt.Sprintf("%d encrypted bytes", r.Size)
	}
	return r
}

// summarize is a one-line human description of a decoded payload (after RepeaterTastic's).
func summarize(d *pb.Data) string {
	switch d.Portnum {
	case pb.PortNum_TEXT_MESSAGE_APP:
		return string(d.Payload)
	case pb.PortNum_NODEINFO_APP:
		u := &pb.User{}
		if proto.Unmarshal(d.Payload, u) != nil {
			return ""
		}
		return fmt.Sprintf("%s (%s) · %s", u.LongName, u.ShortName, u.HwModel)
	case pb.PortNum_POSITION_APP:
		pos := &pb.Position{}
		if proto.Unmarshal(d.Payload, pos) == nil && (pos.GetLatitudeI() != 0 || pos.GetLongitudeI() != 0) {
			s := fmt.Sprintf("%.5f, %.5f", float64(pos.GetLatitudeI())/1e7, float64(pos.GetLongitudeI())/1e7)
			if pos.Altitude != nil {
				s += fmt.Sprintf(" · alt %d m", pos.GetAltitude())
			}
			return s
		}
		return "position request"
	case pb.PortNum_ROUTING_APP:
		rt := &pb.Routing{}
		if proto.Unmarshal(d.Payload, rt) != nil {
			return ""
		}
		if rt.GetErrorReason() == pb.Routing_NONE {
			return fmt.Sprintf("ACK for 0x%08x", d.RequestId)
		}
		return fmt.Sprintf("NAK %s for 0x%08x", rt.GetErrorReason(), d.RequestId)
	case pb.PortNum_TELEMETRY_APP:
		return summarizeTelemetry(d)
	case pb.PortNum_TRACEROUTE_APP:
		rd := &pb.RouteDiscovery{}
		if proto.Unmarshal(d.Payload, rd) != nil {
			return ""
		}
		if d.RequestId != 0 {
			return fmt.Sprintf("traceroute reply · %d hops out, %d back", len(rd.Route), len(rd.RouteBack))
		}
		return fmt.Sprintf("traceroute · %d hops so far", len(rd.Route))
	case pb.PortNum_NEIGHBORINFO_APP:
		ni := &pb.NeighborInfo{}
		if proto.Unmarshal(d.Payload, ni) == nil {
			return fmt.Sprintf("%d neighbours", len(ni.Neighbors))
		}
	case pb.PortNum_WAYPOINT_APP:
		w := &pb.Waypoint{}
		if proto.Unmarshal(d.Payload, w) == nil {
			return "waypoint " + w.Name
		}
	case pb.PortNum_ADMIN_APP:
		return "admin"
	}
	return ""
}

func summarizeTelemetry(d *pb.Data) string {
	t := &pb.Telemetry{}
	if proto.Unmarshal(d.Payload, t) != nil {
		return ""
	}
	switch {
	case t.GetDeviceMetrics() != nil:
		m := t.GetDeviceMetrics()
		parts := []string{}
		if m.BatteryLevel != nil {
			if m.GetBatteryLevel() > 100 {
				parts = append(parts, "powered")
			} else {
				parts = append(parts, fmt.Sprintf("battery %d%%", m.GetBatteryLevel()))
			}
		}
		if m.Voltage != nil {
			parts = append(parts, fmt.Sprintf("%.2f V", m.GetVoltage()))
		}
		if m.ChannelUtilization != nil {
			parts = append(parts, fmt.Sprintf("ch util %.1f%%", m.GetChannelUtilization()))
		}
		if m.AirUtilTx != nil {
			parts = append(parts, fmt.Sprintf("air %.1f%%", m.GetAirUtilTx()))
		}
		return strings.Join(parts, " · ")
	case t.GetEnvironmentMetrics() != nil:
		m := t.GetEnvironmentMetrics()
		parts := []string{}
		if m.Temperature != nil {
			parts = append(parts, fmt.Sprintf("%.1f °C", m.GetTemperature()))
		}
		if m.RelativeHumidity != nil {
			parts = append(parts, fmt.Sprintf("%.0f%% RH", m.GetRelativeHumidity()))
		}
		if m.BarometricPressure != nil {
			parts = append(parts, fmt.Sprintf("%.0f hPa", m.GetBarometricPressure()))
		}
		return "environment · " + strings.Join(parts, " · ")
	case t.GetLocalStats() != nil:
		m := t.GetLocalStats()
		return fmt.Sprintf("local stats · rx %d · tx %d · ch util %.1f%%", m.GetNumPacketsRx(), m.GetNumPacketsTx(), m.GetChannelUtilization())
	case t.GetPowerMetrics() != nil:
		return "power metrics"
	case t.GetAirQualityMetrics() != nil:
		return "air quality"
	}
	return ""
}

var protoJSON = protojson.MarshalOptions{UseProtoNames: true}

// PBJSON turns a protobuf into a generic JSON value.
func PBJSON(m proto.Message) any {
	b, err := protoJSON.Marshal(m)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}

// payloadJSON decodes well-known payloads for the packet detail view.
func payloadJSON(d *pb.Data) any {
	var m proto.Message
	switch d.Portnum {
	case pb.PortNum_TEXT_MESSAGE_APP:
		return map[string]any{"text": string(d.Payload)}
	case pb.PortNum_NODEINFO_APP:
		m = &pb.User{}
	case pb.PortNum_POSITION_APP:
		m = &pb.Position{}
	case pb.PortNum_ROUTING_APP:
		m = &pb.Routing{}
	case pb.PortNum_TELEMETRY_APP:
		m = &pb.Telemetry{}
	case pb.PortNum_TRACEROUTE_APP:
		m = &pb.RouteDiscovery{}
	case pb.PortNum_NEIGHBORINFO_APP:
		m = &pb.NeighborInfo{}
	case pb.PortNum_WAYPOINT_APP:
		m = &pb.Waypoint{}
	default:
		return map[string]any{"payload_hex": hex.EncodeToString(d.Payload)}
	}
	if proto.Unmarshal(d.Payload, m) != nil {
		return map[string]any{"payload_hex": hex.EncodeToString(d.Payload)}
	}
	return PBJSON(m)
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

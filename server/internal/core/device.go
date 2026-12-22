package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	pb "meshdeck/api/meshtastic"
	"meshdeck/internal/mtclient"
	"meshdeck/internal/phy"
	"meshdeck/internal/store"
)

// MaxTextBytes is the longest text message the firmware accepts (DATA_PAYLOAD_LEN less headroom).
const MaxTextBytes = 200

// Node is a mesh node as the GUI shows it.
type Node struct {
	NodeID       string    `json:"node_id"`
	Num          uint32    `json:"node_num"`
	Device       string    `json:"device"`
	LongName     string    `json:"long_name"`
	ShortName    string    `json:"short_name"`
	HwModel      string    `json:"hw_model"`
	Role         string    `json:"role"`
	IsLicensed   bool      `json:"is_licensed"`
	HasPublicKey bool      `json:"has_public_key"`
	PublicKey    string    `json:"public_key,omitempty"`
	LastHeard    int64     `json:"last_heard"` // unix seconds
	SNR          *float32  `json:"snr"`
	RSSI         *int32    `json:"rssi"`
	HopsAway     *uint32   `json:"hops_away"`
	ViaMQTT      bool      `json:"via_mqtt"`
	Local        bool      `json:"local"`
	Favorite     bool      `json:"favorite"`
	Ignored      bool      `json:"ignored"`
	Channel      uint32    `json:"channel"`
	Position     *Position `json:"position"`
	Telemetry    *DevTelem `json:"telemetry"`
	Environment  *EnvTelem `json:"environment"`
}

type Position struct {
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
	Alt       int32   `json:"alt"`
	Time      int64   `json:"time"`
	Precision uint32  `json:"precision_bits"`
}

type DevTelem struct {
	Battery     *uint32  `json:"battery"`
	Voltage     *float32 `json:"voltage"`
	ChannelUtil *float32 `json:"channel_util"`
	AirUtilTx   *float32 `json:"air_util_tx"`
	UptimeS     *uint32  `json:"uptime_s"`
}

type EnvTelem struct {
	Temperature *float32 `json:"temperature"`
	Humidity    *float32 `json:"humidity"`
	Pressure    *float32 `json:"pressure"`
	Time        int64    `json:"time"`
}

// Sample is one reading of the device's own health, kept for the charts.
type Sample struct {
	Time            int64    `json:"time"`
	ChannelUtil     *float32 `json:"channel_util"`
	AirUtilTx       *float32 `json:"air_util_tx"`
	NoiseFloor      *int32   `json:"noise_floor"`
	RX              *uint32  `json:"rx"`
	TX              *uint32  `json:"tx"`
	RXBad           *uint32  `json:"rx_bad"`
	RXDupe          *uint32  `json:"rx_dupe"`
	TXRelay         *uint32  `json:"tx_relay"`
	TXRelayCanceled *uint32  `json:"tx_relay_canceled"`
	TXDropped       *uint32  `json:"tx_dropped"`
	OnlineNodes     *uint32  `json:"online_nodes"`
	TotalNodes      *uint32  `json:"total_nodes"`
	UptimeS         *uint32  `json:"uptime_s"`
	Battery         *uint32  `json:"battery"`
	Voltage         *float32 `json:"voltage"`
}

// Status is a device's connection and radio state for the top bar and sidebar.
type Status struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Address    string      `json:"address"`
	Enabled    bool        `json:"enabled"`
	State      string      `json:"state"` // disabled | connecting | connected | disconnected
	Connected  bool        `json:"connected"`
	Error      string      `json:"error"`
	Reconnects int         `json:"reconnects"`
	Since      int64       `json:"since"` // ms, when the current state began
	Node       *NodeBrief  `json:"node"`
	LoRa       *LoRa       `json:"lora"`
	Stats      *Sample     `json:"stats"`
	Counters   Counters    `json:"counters"`
	Unread     int         `json:"unread"`
	Nodes      int         `json:"nodes"`
	Online     int         `json:"online"` // heard in the last 2 h
	Channels   []ChanBrief `json:"channels"`
	Scanning   bool        `json:"scanning"` // a mesh discovery scan has the node retuned
}

type NodeBrief struct {
	Num          uint32 `json:"num"`
	NodeID       string `json:"node_id"`
	LongName     string `json:"long_name"`
	ShortName    string `json:"short_name"`
	HwModel      string `json:"hw_model"`
	Role         string `json:"role"`
	Firmware     string `json:"firmware"`
	HasWifi      bool   `json:"has_wifi"`
	HasBluetooth bool   `json:"has_bluetooth"`
	HasEthernet  bool   `json:"has_ethernet"`
	CanShutdown  bool   `json:"can_shutdown"`
	HasPKC       bool   `json:"has_pkc"`
}

type LoRa struct {
	Region       string  `json:"region"`
	Preset       string  `json:"preset"`
	PresetName   string  `json:"preset_name"`
	UsePreset    bool    `json:"use_preset"`
	FrequencyMHz float64 `json:"frequency_mhz"`
	BwKHz        float64 `json:"bw_khz"`
	SF           int     `json:"sf"`
	CR           int     `json:"cr"`
	Slot         int     `json:"slot"`
	NumSlots     int     `json:"num_slots"`
	TxPowerDBm   int     `json:"tx_power_dbm"`
	TxEnabled    bool    `json:"tx_enabled"`
	HopLimit     uint32  `json:"hop_limit"`
	DutyLimitPct float64 `json:"duty_limit_pct"`
}

type ChanBrief struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

type Counters struct {
	RX      int `json:"rx"`
	TX      int `json:"tx"`
	MsgsIn  int `json:"msgs_in"`
	MsgsOut int `json:"msgs_out"`
	AckOK   int `json:"ack_ok"`
	AckFail int `json:"ack_fail"`
}

// TracerouteResult is what the GUI gets when a traceroute answers (or fails).
type TracerouteResult struct {
	Device     string     `json:"device"`
	Target     string     `json:"target"`
	RequestID  uint32     `json:"request_id"`
	Route      []string   `json:"route"`
	SNRTowards []*float64 `json:"snr_towards"` // null where a hop didn't report it
	RouteBack  []string   `json:"route_back"`
	SNRBack    []*float64 `json:"snr_back"`
	Error      string     `json:"error,omitempty"`
	Time       int64      `json:"time"`
}

type pending struct {
	kind   string // message | traceroute | position | nodeinfo
	target uint32
	at     time.Time
}

// Device is one configured network node and its live connection.
type Device struct {
	m      *Manager
	cfg    store.Device // the name can change (under mu); the rest is fixed
	client *mtclient.Client
	cancel context.CancelFunc
	done   chan struct{}

	// sendMu is held from sending a message until it's stored, so its ack can't be handled before that.
	sendMu sync.Mutex

	mu          sync.Mutex
	state       string
	since       time.Time
	lastErr     string
	reconnects  int
	snap        mtclient.Snapshot
	nodes       map[uint32]*Node
	latest      *Sample
	lastSampled time.Time
	counters    Counters
	pending     map[uint32]pending
	ctx         context.Context // the connection's lifetime
	scan        *scanRun        // mesh discovery in progress
	restoring   bool            // putting settings back after an interrupted scan
}

func newDevice(m *Manager, cfg store.Device) *Device {
	d := &Device{m: m, cfg: cfg, nodes: map[uint32]*Node{}, pending: map[uint32]pending{}, state: "disabled", since: time.Now()}
	// Nodes from the last session, so the lists aren't empty while the device is offline.
	if raws, err := m.store.Nodes(cfg.ID); err == nil {
		for _, r := range raws {
			var n Node
			if json.Unmarshal(r, &n) == nil && n.Num != 0 {
				d.nodes[n.Num] = &n
			}
		}
	}
	return d
}

func (d *Device) ID() string { return d.cfg.ID }

func (d *Device) config() store.Device {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg
}

func (d *Device) logf(level, format string, args ...any) {
	d.m.logs.Add(level, d.cfg.ID, format, args...)
}

func (d *Device) setState(state, errText string) {
	d.mu.Lock()
	if d.state != state {
		d.since = time.Now()
	}
	d.state, d.lastErr = state, errText
	d.mu.Unlock()
	d.m.publishStatus(d, true)
}

// start connects in the background.
func (d *Device) start(parent context.Context) {
	if !d.cfg.Enabled {
		d.setState("disabled", "")
		return
	}
	ctx, cancel := context.WithCancel(parent)
	d.cancel = cancel
	d.mu.Lock()
	d.ctx = ctx
	d.mu.Unlock()
	d.done = make(chan struct{})
	d.client = mtclient.New(mtclient.Options{
		Address:        d.cfg.Address,
		ConfigTimeout:  90 * time.Second,
		RequestTimeout: 20 * time.Second,
		Logf: func(format string, args ...any) {
			d.logf("debug", format, args...)
		},
	})
	events, unsub := d.client.Subscribe(1024)
	if err := d.client.Start(ctx); err != nil {
		unsub()
		cancel()
		close(d.done)
		d.setState("disconnected", err.Error())
		d.logf("error", "cannot connect to %s: %v", d.cfg.Address, err)
		return
	}
	d.setState("connecting", "")
	d.logf("info", "connecting to %s", d.cfg.Address)
	go func() {
		defer close(d.done)
		defer unsub()
		poll := time.NewTicker(60 * time.Second)
		defer poll.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-poll.C:
				d.requestLocalStats()
				d.expirePending()
			case ev, ok := <-events:
				if !ok {
					return
				}
				d.handle(ev)
			}
		}
	}()
}

func (d *Device) stop() {
	if d.cancel != nil {
		d.cancel()
		if r := d.activeScan(); r != nil {
			select { // let the scan record that it was interrupted
			case <-r.done:
			case <-time.After(5 * time.Second):
			}
		}
		_ = d.client.Close()
		<-d.done
		d.cancel = nil
	}
}

func (d *Device) handle(ev mtclient.Event) {
	switch ev.Kind {
	case mtclient.Configured:
		d.onConfigured()
	case mtclient.Disconnected:
		msg := ""
		if ev.Err != nil {
			msg = ev.Err.Error()
		}
		d.mu.Lock()
		d.reconnects++
		d.mu.Unlock()
		d.setState("disconnected", msg)
		d.logf("warn", "link to %s dropped: %s", d.cfg.Address, msg)
	case mtclient.Received:
		d.received(ev.FromRadio)
	}
}

func (d *Device) onConfigured() {
	snap := d.client.Snapshot()
	me := snap.NodeNum()
	d.mu.Lock()
	d.snap = snap
	old := d.nodes
	d.nodes = map[uint32]*Node{}
	for num, ni := range snap.Nodes {
		n := nodeFromInfo(d.cfg.ID, ni, num == me)
		if prev := old[num]; prev != nil {
			n.RSSI = prev.RSSI
			if n.Environment == nil {
				n.Environment = prev.Environment
			}
		}
		d.nodes[num] = n
	}
	nodes := d.nodeListLocked()
	d.mu.Unlock()

	rows := make([]store.NodeRow, len(nodes))
	for i, n := range nodes {
		rows[i] = store.NodeRow{Num: n.Num, LastHeard: n.LastHeard, Node: n}
	}
	if err := d.m.store.ReplaceNodes(d.cfg.ID, rows); err != nil {
		d.logf("error", "saving the node list: %v", err)
	}
	name := snap.Self().GetUser().GetLongName()
	d.logf("info", "connected to %s (%s, firmware %s, %d nodes)", name, store.NodeID(me), snap.Metadata.GetFirmwareVersion(), len(nodes))
	d.setState("connected", "")
	d.m.bus.Publish("nodes", map[string]any{"device": d.cfg.ID})
	d.m.bus.Publish("channels", map[string]any{"device": d.cfg.ID})
	go d.requestLocalStats()
	go d.resumeRestore()
}

// refreshSnap re-reads the client's mirror (after config or channel changes).
func (d *Device) refreshSnap() {
	if d.client == nil {
		return
	}
	snap := d.client.Snapshot()
	d.mu.Lock()
	d.snap = snap
	d.mu.Unlock()
}

func (d *Device) received(fr *pb.FromRadio) {
	switch v := fr.PayloadVariant.(type) {
	case *pb.FromRadio_Packet:
		d.onPacket(v.Packet)
	case *pb.FromRadio_NodeInfo:
		d.mu.Lock()
		me := d.snap.NodeNum()
		n := nodeFromInfo(d.cfg.ID, v.NodeInfo, v.NodeInfo.GetNum() == me)
		if prev := d.nodes[n.Num]; prev != nil {
			n.RSSI = prev.RSSI
			n.Environment = prev.Environment
		}
		d.nodes[n.Num] = n
		d.mu.Unlock()
		d.saveNode(n)
	case *pb.FromRadio_Channel, *pb.FromRadio_Config, *pb.FromRadio_ModuleConfig, *pb.FromRadio_Metadata:
		d.refreshSnap()
		d.m.bus.Publish("channels", map[string]any{"device": d.cfg.ID})
		d.m.publishStatus(d, false)
	case *pb.FromRadio_LogRecord:
		lr := v.LogRecord
		d.logf(logLevel(lr.GetLevel()), "%s%s", prefix(lr.GetSource()), lr.GetMessage())
	case *pb.FromRadio_ClientNotification:
		cn := v.ClientNotification
		d.logf(logLevel(cn.GetLevel()), "device: %s", cn.GetMessage())
		d.m.bus.Publish("notice", map[string]any{"device": d.cfg.ID, "level": logLevel(cn.GetLevel()), "message": cn.GetMessage()})
	case *pb.FromRadio_Rebooted:
		d.logf("info", "device rebooted")
	}
}

func prefix(s string) string {
	if s == "" {
		return ""
	}
	return s + ": "
}

func logLevel(l pb.LogRecord_Level) string {
	switch l {
	case pb.LogRecord_CRITICAL, pb.LogRecord_ERROR:
		return "error"
	case pb.LogRecord_WARNING:
		return "warn"
	case pb.LogRecord_DEBUG, pb.LogRecord_TRACE:
		return "debug"
	}
	return "info"
}

func (d *Device) channelName(idx int) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return channelNameLocked(d.snap, idx)
}

func channelNameLocked(snap mtclient.Snapshot, idx int) string {
	if idx < 0 || idx >= len(snap.Channels) || snap.Channels[idx] == nil {
		return fmt.Sprintf("Channel %d", idx)
	}
	ch := snap.Channels[idx]
	if n := ch.GetSettings().GetName(); n != "" {
		return n
	}
	if ch.GetRole() == pb.Channel_PRIMARY {
		if pp, ok := phy.Presets[snap.Config.GetLora().GetModemPreset()]; ok && snap.Config.GetLora().GetUsePreset() {
			return pp.Display
		}
		return "Primary"
	}
	return fmt.Sprintf("Channel %d", idx)
}

func (d *Device) onPacket(p *pb.MeshPacket) {
	d.mu.Lock()
	me := d.snap.NodeNum()
	d.mu.Unlock()

	kind := "delivered"
	switch {
	case p.GetEncrypted() != nil:
		kind = "undecryptable"
	case p.GetFrom() == me || p.GetFrom() == 0:
		kind = "local"
	}
	rec := newPacket(d.cfg.ID, p, "rx", kind)
	rec.ChannelName = d.channelName(rec.Channel)
	if p.GetFrom() == 0 {
		rec.From = store.NodeID(me)
	}
	now := time.Now()
	rec.Time = now.UnixMilli()
	d.mu.Lock()
	d.counters.RX++
	d.mu.Unlock()

	data := p.GetDecoded()
	if r := d.activeScan(); r != nil {
		r.packet(p)
	}
	if data != nil && data.GetPortnum() == pb.PortNum_ADMIN_APP {
		return // our own admin traffic: nothing to show
	}
	d.recordPacket(rec)

	if p.GetFrom() != 0 && p.GetFrom() != me {
		d.noteHeard(p, data)
	}
	if data == nil {
		return
	}
	switch data.GetPortnum() {
	case pb.PortNum_TEXT_MESSAGE_APP:
		d.onText(p, data, me)
	case pb.PortNum_ROUTING_APP:
		d.onRouting(p, data, me)
	case pb.PortNum_TELEMETRY_APP:
		d.onTelemetry(p, data, me)
	case pb.PortNum_TRACEROUTE_APP:
		d.onTraceroute(p, data)
	case pb.PortNum_MESH_BEACON_APP:
		d.onBeacon(p, data)
	}
}

func (d *Device) recordPacket(rec *Packet) {
	seq, err := d.m.store.AddPacket(d.cfg.ID, time.UnixMilli(rec.Time), rec.Port, rec.Direction, rec.From, rec)
	if err == nil {
		rec.Seq = seq
	}
	d.m.bus.Publish("packet", rec)
}

// noteHeard updates the sender's node entry from a packet heard from it.
func (d *Device) noteHeard(p *pb.MeshPacket, data *pb.Data) {
	d.mu.Lock()
	n := d.nodes[p.GetFrom()]
	if n == nil {
		short := fmt.Sprintf("%04x", p.GetFrom()&0xffff)
		n = &Node{NodeID: store.NodeID(p.GetFrom()), Num: p.GetFrom(), Device: d.cfg.ID,
			LongName: "Meshtastic " + short, ShortName: short, HwModel: "UNSET", Role: "CLIENT"}
		d.nodes[p.GetFrom()] = n
	}
	n.LastHeard = time.Now().Unix()
	if p.GetRxRssi() != 0 {
		v := p.GetRxRssi()
		n.RSSI = &v
	}
	if p.GetRxSnr() != 0 || p.GetRxRssi() != 0 {
		v := p.GetRxSnr()
		n.SNR = &v
	}
	if p.GetHopStart() != 0 && p.GetHopStart() >= p.GetHopLimit() {
		h := p.GetHopStart() - p.GetHopLimit()
		n.HopsAway = &h
	}
	n.ViaMQTT = p.GetViaMqtt()
	if data != nil {
		applyPayload(n, data)
	}
	cp := *n
	d.mu.Unlock()
	d.saveNode(&cp)
}

func (d *Device) saveNode(n *Node) {
	_ = d.m.store.PutNode(d.cfg.ID, n.Num, n.LastHeard, n)
	d.m.bus.Publish("node", n)
}

func (d *Device) onText(p *pb.MeshPacket, data *pb.Data, me uint32) {
	if p.GetFrom() == me {
		return
	}
	m := &store.Message{
		Device: d.cfg.ID, PacketID: p.GetId(), From: p.GetFrom(), To: p.GetTo(), Channel: int(p.GetChannel()),
		Text: string(data.GetPayload()), Time: time.Now().UnixMilli(), Direction: "in", Status: "received",
		PKI: p.GetPkiEncrypted(), ReplyID: data.GetReplyId(), Emoji: data.GetEmoji() != 0,
	}
	if p.GetRxRssi() != 0 {
		v := int(p.GetRxRssi())
		m.RSSI = &v
	}
	if p.GetRxSnr() != 0 || p.GetRxRssi() != 0 {
		v := float64(p.GetRxSnr())
		m.SNR = &v
	}
	if p.GetHopStart() != 0 && p.GetHopStart() >= p.GetHopLimit() {
		v := int(p.GetHopStart() - p.GetHopLimit())
		m.Hops = &v
	}
	if err := d.m.store.AddMessage(m); err != nil {
		d.logf("error", "saving message: %v", err)
		return
	}
	d.mu.Lock()
	d.counters.MsgsIn++
	d.mu.Unlock()
	d.m.bus.Publish("message", m)
	d.m.publishStatus(d, false)
}

func (d *Device) onRouting(p *pb.MeshPacket, data *pb.Data, me uint32) {
	id := data.GetRequestId()
	if id == 0 {
		return
	}
	var rt pb.Routing
	if proto.Unmarshal(data.GetPayload(), &rt) != nil {
		return
	}
	d.mu.Lock()
	pd, ok := d.pending[id]
	if ok && (rt.GetErrorReason() != pb.Routing_NONE || pd.kind == "message") {
		delete(d.pending, id)
	}
	d.mu.Unlock()
	if !ok {
		return
	}
	reason := rt.GetErrorReason()
	switch pd.kind {
	case "message":
		status, errText := "acked", ""
		switch {
		case reason != pb.Routing_NONE:
			status, errText = "failed", reason.String()
		case pd.target != Broadcast && p.GetFrom() == pd.target:
			status = "delivered"
		}
		d.waitStored()
		d.mu.Lock()
		if status == "failed" {
			d.counters.AckFail++
		} else {
			d.counters.AckOK++
		}
		d.mu.Unlock()
		if m, err := d.m.store.SetMessageStatus(d.cfg.ID, id, status, errText); err == nil {
			d.m.bus.Publish("message", m)
		}
	case "traceroute":
		if reason != pb.Routing_NONE {
			d.m.bus.Publish("traceroute", TracerouteResult{Device: d.cfg.ID, Target: store.NodeID(pd.target), RequestID: id,
				Error: reason.String(), Time: time.Now().UnixMilli()})
		}
	default:
		if reason != pb.Routing_NONE {
			d.m.bus.Publish("notice", map[string]any{"device": d.cfg.ID, "level": "warn",
				"message": fmt.Sprintf("%s request to %s failed: %s", pd.kind, store.NodeID(pd.target), reason)})
		}
	}
}

func (d *Device) onTelemetry(p *pb.MeshPacket, data *pb.Data, me uint32) {
	var t pb.Telemetry
	if proto.Unmarshal(data.GetPayload(), &t) != nil {
		return
	}
	from := p.GetFrom()
	if from != 0 && from != me {
		return // other nodes: noteHeard already applied it
	}
	if ls := t.GetLocalStats(); ls != nil {
		if r := d.activeScan(); r != nil {
			r.localStats(ls)
		}
	}
	now := time.Now()
	d.mu.Lock()
	s := Sample{Time: now.UnixMilli()}
	if d.latest != nil {
		s = *d.latest
		s.Time = now.UnixMilli()
	}
	if ls := t.GetLocalStats(); ls != nil {
		s.ChannelUtil, s.AirUtilTx = ptr(ls.GetChannelUtilization()), ptr(ls.GetAirUtilTx())
		s.RX, s.TX, s.RXBad, s.RXDupe = ptr(ls.GetNumPacketsRx()), ptr(ls.GetNumPacketsTx()), ptr(ls.GetNumPacketsRxBad()), ptr(ls.GetNumRxDupe())
		s.TXRelay, s.TXRelayCanceled, s.TXDropped = ptr(ls.GetNumTxRelay()), ptr(ls.GetNumTxRelayCanceled()), ptr(ls.GetNumTxDropped())
		s.OnlineNodes, s.TotalNodes, s.UptimeS = ptr(ls.GetNumOnlineNodes()), ptr(ls.GetNumTotalNodes()), ptr(ls.GetUptimeSeconds())
		if ls.GetNoiseFloor() != 0 {
			s.NoiseFloor = ptr(ls.GetNoiseFloor())
		}
	}
	if dm := t.GetDeviceMetrics(); dm != nil {
		if dm.BatteryLevel != nil {
			s.Battery = ptr(dm.GetBatteryLevel())
		}
		if dm.Voltage != nil {
			s.Voltage = ptr(dm.GetVoltage())
		}
		if dm.ChannelUtilization != nil {
			s.ChannelUtil = ptr(dm.GetChannelUtilization())
		}
		if dm.AirUtilTx != nil {
			s.AirUtilTx = ptr(dm.GetAirUtilTx())
		}
		if dm.UptimeSeconds != nil {
			s.UptimeS = ptr(dm.GetUptimeSeconds())
		}
		if self := d.nodes[me]; self != nil {
			self.Telemetry = devTelem(dm)
		}
	}
	d.latest = &s
	save := now.Sub(d.lastSampled) >= 50*time.Second
	if save {
		d.lastSampled = now
	}
	d.mu.Unlock()
	if save {
		_ = d.m.store.AddSample(d.cfg.ID, now, s)
		d.m.bus.Publish("sample", map[string]any{"device": d.cfg.ID, "sample": s})
	}
	d.m.publishStatus(d, false)
}

func (d *Device) onTraceroute(p *pb.MeshPacket, data *pb.Data) {
	id := data.GetRequestId()
	if id == 0 {
		return
	}
	d.mu.Lock()
	pd, ok := d.pending[id]
	if ok {
		delete(d.pending, id)
	}
	d.mu.Unlock()
	if !ok || pd.kind != "traceroute" {
		return
	}
	var rd pb.RouteDiscovery
	if proto.Unmarshal(data.GetPayload(), &rd) != nil {
		return
	}
	res := TracerouteResult{Device: d.cfg.ID, Target: store.NodeID(p.GetFrom()), RequestID: id, Time: time.Now().UnixMilli()}
	for _, n := range rd.GetRoute() {
		res.Route = append(res.Route, store.NodeID(n))
	}
	for _, n := range rd.GetRouteBack() {
		res.RouteBack = append(res.RouteBack, store.NodeID(n))
	}
	res.SNRTowards = snrs(rd.GetSnrTowards())
	res.SNRBack = snrs(rd.GetSnrBack())
	d.logf("info", "traceroute to %s: %d hops out, %d back", res.Target, len(res.Route), len(res.RouteBack))
	d.m.bus.Publish("traceroute", res)
}

// snrs converts quarter-dB readings. -128 means the hop didn't report one.
func snrs(v []int32) []*float64 {
	out := make([]*float64, len(v))
	for i, s := range v {
		if s != -128 {
			out[i] = ptr(float64(s) / 4)
		}
	}
	return out
}

func (d *Device) expirePending() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, p := range d.pending {
		if time.Since(p.at) > 10*time.Minute {
			delete(d.pending, id)
		}
	}
}

// requestLocalStats asks the node for its local stats (firmware answers requests from the client).
func (d *Device) requestLocalStats() {
	d.mu.Lock()
	me := d.snap.NodeNum()
	d.mu.Unlock()
	if d.client == nil || me == 0 {
		return
	}
	payload, _ := proto.Marshal(&pb.Telemetry{Variant: &pb.Telemetry_LocalStats{LocalStats: &pb.LocalStats{}}})
	_, _ = d.client.SendPacket(&pb.MeshPacket{To: me, Channel: 0,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TELEMETRY_APP, Payload: payload, WantResponse: true}}})
}

// ------------------------------------------------------------------ sending

var ErrOffline = errors.New("the device is not connected")

func (d *Device) ready() (uint32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.client == nil || d.state != "connected" {
		return 0, ErrOffline
	}
	return d.snap.NodeNum(), nil
}

// SendText sends a text message to a channel (to = Broadcast) or a node.
func (d *Device) SendText(to uint32, channel int, text string, replyID uint32, emoji bool) (*store.Message, error) {
	me, err := d.ready()
	if err != nil {
		return nil, err
	}
	if text == "" || !utf8.ValidString(text) {
		return nil, errors.New("empty message")
	}
	if len(text) > MaxTextBytes {
		return nil, fmt.Errorf("message too long (%d bytes, at most %d)", len(text), MaxTextBytes)
	}
	if channel < 0 || channel > 7 {
		return nil, errors.New("bad channel")
	}
	data := &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte(text), ReplyId: replyID}
	if emoji {
		data.Emoji = 1
	}
	pkt := &pb.MeshPacket{To: to, Channel: uint32(channel), WantAck: true, Id: mtclient.NewPacketID(),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: data}}
	m := &store.Message{Device: d.cfg.ID, PacketID: pkt.Id, From: me, To: to, Channel: channel, Text: text,
		Time: time.Now().UnixMilli(), Direction: "out", Status: "sent", ReplyID: replyID, Emoji: emoji, Read: true}
	d.mu.Lock()
	d.pending[pkt.Id] = pending{kind: "message", target: to, at: time.Now()}
	d.mu.Unlock()
	if err := d.sendAndStore(pkt, m); err != nil {
		return nil, err
	}
	d.mu.Lock()
	d.counters.TX++
	d.counters.MsgsOut++
	d.mu.Unlock()
	rec := newPacket(d.cfg.ID, pkt, "tx", "ours")
	rec.From = store.NodeID(me)
	rec.ChannelName = d.channelName(channel)
	rec.Time = m.Time
	d.recordPacket(rec)
	return m, nil
}

func (d *Device) sendAndStore(pkt *pb.MeshPacket, m *store.Message) error {
	d.sendMu.Lock()
	defer d.sendMu.Unlock()
	if _, err := d.client.SendPacket(pkt); err != nil {
		d.forgetPending(pkt.Id)
		return err
	}
	if err := d.m.store.AddMessage(m); err != nil {
		return err
	}
	sent := *m
	d.m.bus.Publish("message", &sent)
	return nil
}

// waitStored waits for a message that is being sent to be in the store.
func (d *Device) waitStored() {
	d.sendMu.Lock()
	defer d.sendMu.Unlock()
}

func (d *Device) forgetPending(id uint32) {
	d.mu.Lock()
	delete(d.pending, id)
	d.mu.Unlock()
}

// Request sends a want_response packet of the given kind to a node: a traceroute, a position or
// a node info exchange. The answer arrives as an event.
func (d *Device) Request(kind string, to uint32, channel int) (uint32, error) {
	me, err := d.ready()
	if err != nil {
		return 0, err
	}
	if channel < 0 || channel > 7 {
		return 0, errors.New("bad channel")
	}
	var data *pb.Data
	switch kind {
	case "traceroute":
		payload, _ := proto.Marshal(&pb.RouteDiscovery{})
		data = &pb.Data{Portnum: pb.PortNum_TRACEROUTE_APP, Payload: payload, WantResponse: true}
	case "position":
		d.mu.Lock()
		var pos *pb.Position
		if self := d.snap.Nodes[me]; self != nil && self.GetPosition() != nil {
			pos = proto.Clone(self.GetPosition()).(*pb.Position)
		} else {
			pos = &pb.Position{}
		}
		d.mu.Unlock()
		payload, _ := proto.Marshal(pos)
		data = &pb.Data{Portnum: pb.PortNum_POSITION_APP, Payload: payload, WantResponse: true}
	case "nodeinfo":
		d.mu.Lock()
		user := d.snap.Self().GetUser()
		d.mu.Unlock()
		if user == nil {
			user = &pb.User{}
		}
		payload, _ := proto.Marshal(user)
		data = &pb.Data{Portnum: pb.PortNum_NODEINFO_APP, Payload: payload, WantResponse: true}
	case "telemetry":
		payload, _ := proto.Marshal(&pb.Telemetry{Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: &pb.DeviceMetrics{}}})
		data = &pb.Data{Portnum: pb.PortNum_TELEMETRY_APP, Payload: payload, WantResponse: true}
	default:
		return 0, fmt.Errorf("unknown request %q", kind)
	}
	pkt := &pb.MeshPacket{To: to, Channel: uint32(channel), WantAck: kind != "traceroute", Id: mtclient.NewPacketID(),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: data}}
	d.mu.Lock()
	d.pending[pkt.Id] = pending{kind: kind, target: to, at: time.Now()}
	d.mu.Unlock()
	if _, err := d.client.SendPacket(pkt); err != nil {
		d.forgetPending(pkt.Id)
		return 0, err
	}
	d.mu.Lock()
	d.counters.TX++
	d.mu.Unlock()
	rec := newPacket(d.cfg.ID, pkt, "tx", "ours")
	rec.From = store.NodeID(me)
	rec.ChannelName = d.channelName(channel)
	rec.Time = time.Now().UnixMilli()
	d.recordPacket(rec)
	d.logf("info", "%s request sent to %s", kind, store.NodeID(to))
	return pkt.Id, nil
}

// Admin sends an admin message to the device itself.
func (d *Device) Admin(m *pb.AdminMessage) (*pb.AdminMessage, error) {
	if _, err := d.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	return d.client.Admin(ctx, m)
}

// Reconnect drops the link and connects again (fetching the configuration afresh).
func (d *Device) Reconnect() {
	if d.client != nil {
		d.client.Reconnect()
	}
}

// ------------------------------------------------------------------ views

func (d *Device) Status() Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := Status{ID: d.cfg.ID, Name: d.cfg.Name, Address: d.cfg.Address, Enabled: d.cfg.Enabled, State: d.state,
		Connected: d.state == "connected", Error: d.lastErr, Reconnects: d.reconnects, Since: d.since.UnixMilli(),
		Counters: d.counters, Nodes: len(d.nodes), Stats: d.latest, Scanning: d.scan != nil || d.restoring}
	cut := time.Now().Add(-2 * time.Hour).Unix()
	for _, n := range d.nodes {
		if !n.Local && n.LastHeard >= cut {
			st.Online++
		}
	}
	if me := d.snap.NodeNum(); me != 0 {
		nb := &NodeBrief{Num: me, NodeID: store.NodeID(me)}
		if u := d.snap.Self().GetUser(); u != nil {
			nb.LongName, nb.ShortName, nb.HwModel = u.GetLongName(), u.GetShortName(), u.GetHwModel().String()
		}
		if md := d.snap.Metadata; md != nil {
			nb.Firmware, nb.HasWifi, nb.HasBluetooth, nb.HasEthernet = md.GetFirmwareVersion(), md.GetHasWifi(), md.GetHasBluetooth(), md.GetHasEthernet()
			nb.CanShutdown, nb.HasPKC = md.GetCanShutdown(), md.GetHasPKC()
			if nb.HwModel == "" || nb.HwModel == "UNSET" {
				nb.HwModel = md.GetHwModel().String()
			}
		}
		nb.Role = d.snap.Config.GetDevice().GetRole().String()
		st.Node = nb
		st.LoRa = loraView(d.snap)
		for i, ch := range d.snap.Channels {
			if ch == nil || ch.GetRole() == pb.Channel_DISABLED {
				continue
			}
			st.Channels = append(st.Channels, ChanBrief{Index: i, Name: channelNameLocked(d.snap, i), Role: ch.GetRole().String()})
		}
	}
	return st
}

func loraView(snap mtclient.Snapshot) *LoRa {
	lc := snap.Config.GetLora()
	if lc == nil {
		return nil
	}
	v := &LoRa{Region: lc.GetRegion().String(), Preset: lc.GetModemPreset().String(), UsePreset: lc.GetUsePreset(),
		TxPowerDBm: int(lc.GetTxPower()), TxEnabled: lc.GetTxEnabled(), HopLimit: lc.GetHopLimit()}
	primary := ""
	if len(snap.Channels) > 0 && snap.Channels[0] != nil {
		primary = snap.Channels[0].GetSettings().GetName()
	}
	if rp, err := phy.Resolve(phy.Options{Region: v.Region, Preset: lc.GetModemPreset(), PrimaryChannelName: primary,
		ChannelNum: int(lc.GetChannelNum()), OverrideFreqMHz: float64(lc.GetOverrideFrequency()),
		FreqOffsetMHz: float64(lc.GetFrequencyOffset()), TxPowerDBm: int(lc.GetTxPower())}); err == nil {
		v.FrequencyMHz, v.BwKHz, v.SF, v.CR = rp.FrequencyMHz, rp.BwKHz, rp.SF, rp.CR
		v.Slot, v.NumSlots, v.TxPowerDBm, v.PresetName = rp.Slot, rp.NumSlots, rp.TxPowerDBm, rp.PresetName()
		v.DutyLimitPct = rp.Region.DutyCyclePct
	}
	if !lc.GetUsePreset() {
		v.PresetName = "Custom"
		if lc.GetBandwidth() != 0 {
			v.BwKHz = float64(lc.GetBandwidth())
		}
		if lc.GetSpreadFactor() != 0 {
			v.SF = int(lc.GetSpreadFactor())
		}
		if lc.GetCodingRate() != 0 {
			v.CR = int(lc.GetCodingRate())
		}
	}
	return v
}

func (d *Device) nodeListLocked() []*Node {
	out := make([]*Node, 0, len(d.nodes))
	for _, n := range d.nodes {
		cp := *n
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastHeard > out[j].LastHeard })
	return out
}

func (d *Device) Nodes() []*Node {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.nodeListLocked()
}

func (d *Device) NodeNum() uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snap.NodeNum()
}

// Snapshot is the node's configuration mirror.
func (d *Device) Snapshot() mtclient.Snapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snap
}

func (d *Device) forgetNode(num uint32) {
	d.mu.Lock()
	delete(d.nodes, num)
	d.mu.Unlock()
	_ = d.m.store.DeleteNode(d.cfg.ID, num)
	d.m.bus.Publish("nodes", map[string]any{"device": d.cfg.ID})
}

func (d *Device) setNodeFlag(num uint32, fav, ign *bool) {
	d.mu.Lock()
	n := d.nodes[num]
	if n == nil {
		d.mu.Unlock()
		return
	}
	if fav != nil {
		n.Favorite = *fav
	}
	if ign != nil {
		n.Ignored = *ign
	}
	cp := *n
	d.mu.Unlock()
	d.saveNode(&cp)
}

// ------------------------------------------------------------------ conversions

func ptr[T any](v T) *T { return &v }

func nodeFromInfo(device string, ni *pb.NodeInfo, local bool) *Node {
	num := ni.GetNum()
	short := fmt.Sprintf("%04x", num&0xffff)
	n := &Node{NodeID: store.NodeID(num), Num: num, Device: device, LongName: "Meshtastic " + short, ShortName: short,
		HwModel: "UNSET", Role: "CLIENT", LastHeard: int64(ni.GetLastHeard()), ViaMQTT: ni.GetViaMqtt(), Local: local,
		Favorite: ni.GetIsFavorite(), Ignored: ni.GetIsIgnored(), Channel: ni.GetChannel(), HopsAway: ni.HopsAway}
	if ni.GetSnr() != 0 {
		n.SNR = ptr(ni.GetSnr())
	}
	if u := ni.GetUser(); u != nil {
		applyUser(n, u)
	}
	if pos := ni.GetPosition(); pos != nil {
		n.Position = position(pos)
	}
	if dm := ni.GetDeviceMetrics(); dm != nil {
		n.Telemetry = devTelem(dm)
	}
	return n
}

func applyUser(n *Node, u *pb.User) {
	if u.GetLongName() != "" {
		n.LongName = u.GetLongName()
	}
	if u.GetShortName() != "" {
		n.ShortName = u.GetShortName()
	}
	n.HwModel = u.GetHwModel().String()
	n.Role = u.GetRole().String()
	n.IsLicensed = u.GetIsLicensed()
	n.HasPublicKey = len(u.GetPublicKey()) == 32
	if n.HasPublicKey {
		n.PublicKey = base64.StdEncoding.EncodeToString(u.GetPublicKey())
	}
}

func position(p *pb.Position) *Position {
	if p.GetLatitudeI() == 0 && p.GetLongitudeI() == 0 {
		return nil
	}
	t := int64(p.GetTime())
	if t == 0 {
		t = int64(p.GetTimestamp())
	}
	return &Position{Lat: float64(p.GetLatitudeI()) / 1e7, Lon: float64(p.GetLongitudeI()) / 1e7, Alt: p.GetAltitude(),
		Time: t, Precision: p.GetPrecisionBits()}
}

func devTelem(dm *pb.DeviceMetrics) *DevTelem {
	return &DevTelem{Battery: dm.BatteryLevel, Voltage: dm.Voltage, ChannelUtil: dm.ChannelUtilization, AirUtilTx: dm.AirUtilTx, UptimeS: dm.UptimeSeconds}
}

// applyPayload copies a heard user, position or telemetry into the node's entry.
func applyPayload(n *Node, d *pb.Data) {
	switch d.GetPortnum() {
	case pb.PortNum_NODEINFO_APP:
		var u pb.User
		if proto.Unmarshal(d.GetPayload(), &u) == nil {
			applyUser(n, &u)
		}
	case pb.PortNum_POSITION_APP:
		var pos pb.Position
		if proto.Unmarshal(d.GetPayload(), &pos) == nil {
			if p := position(&pos); p != nil {
				if p.Time == 0 {
					p.Time = time.Now().Unix()
				}
				n.Position = p
			}
		}
	case pb.PortNum_TELEMETRY_APP:
		var t pb.Telemetry
		if proto.Unmarshal(d.GetPayload(), &t) != nil {
			return
		}
		if dm := t.GetDeviceMetrics(); dm != nil {
			n.Telemetry = devTelem(dm)
		}
		if em := t.GetEnvironmentMetrics(); em != nil {
			n.Environment = &EnvTelem{Temperature: em.Temperature, Humidity: em.RelativeHumidity, Pressure: em.BarometricPressure, Time: time.Now().Unix()}
		}
	}
}

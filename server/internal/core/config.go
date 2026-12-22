package core

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "meshdeck/api/meshtastic"
)

// ------------------------------------------------------------------ schema
//
// The configuration pages are generated from the protobuf descriptors, so every device and module
// setting the firmware knows about can be edited, as in the official web client.

type Field struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // bool | int | uint | float | string | enum | bytes | message
	Repeated bool     `json:"repeated,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Fields   []Field  `json:"fields,omitempty"`
	Secret   bool     `json:"secret,omitempty"`
}

type Section struct {
	Group  string  `json:"group"` // config | module
	Key    string  `json:"key"`
	Fields []Field `json:"fields"`
}

var skipSections = map[string]bool{"sessionkey": true, "device_ui": true}

func fieldsOf(md protoreflect.MessageDescriptor, depth int) []Field {
	out := []Field{}
	fs := md.Fields()
	for i := 0; i < fs.Len(); i++ {
		fd := fs.Get(i)
		f := Field{Name: string(fd.Name()), Repeated: fd.IsList()}
		switch fd.Kind() {
		case protoreflect.BoolKind:
			f.Kind = "bool"
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind, protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
			f.Kind = "int"
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind, protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
			f.Kind = "uint"
		case protoreflect.FloatKind, protoreflect.DoubleKind:
			f.Kind = "float"
		case protoreflect.StringKind:
			f.Kind = "string"
		case protoreflect.BytesKind:
			f.Kind = "bytes"
			f.Secret = strings.Contains(string(fd.Name()), "private")
		case protoreflect.EnumKind:
			f.Kind = "enum"
			vs := fd.Enum().Values()
			for j := 0; j < vs.Len(); j++ {
				f.Enum = append(f.Enum, string(vs.Get(j).Name()))
			}
		case protoreflect.MessageKind:
			if depth > 2 || fd.IsMap() {
				continue
			}
			f.Kind = "message"
			f.Fields = fieldsOf(fd.Message(), depth+1)
		default:
			continue
		}
		out = append(out, f)
	}
	return out
}

func sectionsOf(group string, md protoreflect.MessageDescriptor) []Section {
	out := []Section{}
	oneof := md.Oneofs().ByName("payload_variant")
	if oneof == nil {
		return out
	}
	fs := oneof.Fields()
	for i := 0; i < fs.Len(); i++ {
		fd := fs.Get(i)
		name := string(fd.Name())
		if skipSections[name] || fd.Message() == nil {
			continue
		}
		out = append(out, Section{Group: group, Key: name, Fields: fieldsOf(fd.Message(), 0)})
	}
	return out
}

// Schema describes every editable section.
func Schema() []Section {
	return append(sectionsOf("config", (&pb.Config{}).ProtoReflect().Descriptor()),
		sectionsOf("module", (&pb.ModuleConfig{}).ProtoReflect().Descriptor())...)
}

// ------------------------------------------------------------------ values

var valueJSON = protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: true}

func toJSONValue(m proto.Message) json.RawMessage {
	if m == nil || !m.ProtoReflect().IsValid() {
		return json.RawMessage("{}")
	}
	b, err := valueJSON.Marshal(m)
	if err != nil {
		return json.RawMessage("{}")
	}
	return b
}

type ConfigValues struct {
	Config map[string]json.RawMessage `json:"config"`
	Module map[string]json.RawMessage `json:"module"`
	Owner  OwnerView                  `json:"owner"`
}

type OwnerView struct {
	LongName       string `json:"long_name"`
	ShortName      string `json:"short_name"`
	IsLicensed     bool   `json:"is_licensed"`
	IsUnmessagable bool   `json:"is_unmessagable"`
}

func sectionValues(msg protoreflect.Message) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	fs := msg.Descriptor().Fields()
	for i := 0; i < fs.Len(); i++ {
		fd := fs.Get(i)
		if fd.Message() == nil || skipSections[string(fd.Name())] {
			continue
		}
		if msg.Has(fd) {
			out[string(fd.Name())] = toJSONValue(msg.Get(fd).Message().Interface())
		} else {
			out[string(fd.Name())] = toJSONValue(msg.NewField(fd).Message().Interface())
		}
	}
	return out
}

// ConfigValues returns the device's current configuration, section by section.
func (d *Device) ConfigValues() (ConfigValues, error) {
	snap := d.Snapshot()
	if snap.Config == nil {
		return ConfigValues{}, ErrOffline
	}
	cv := ConfigValues{
		Config: sectionValues(snap.Config.ProtoReflect()),
		Module: sectionValues(snap.ModuleConfig.ProtoReflect()),
	}
	if u := snap.Self().GetUser(); u != nil {
		cv.Owner = OwnerView{LongName: u.GetLongName(), ShortName: u.GetShortName(), IsLicensed: u.GetIsLicensed(), IsUnmessagable: u.GetIsUnmessagable()}
	}
	return cv, nil
}

var valueParse = protojson.UnmarshalOptions{DiscardUnknown: true}

// SetSection writes one config or module-config section to the device.
func (d *Device) SetSection(group, key string, raw json.RawMessage) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	var outer proto.Message
	switch group {
	case "config":
		outer = &pb.Config{}
	case "module":
		outer = &pb.ModuleConfig{}
	default:
		return fmt.Errorf("unknown group %q", group)
	}
	om := outer.ProtoReflect()
	fd := om.Descriptor().Fields().ByName(protoreflect.Name(key))
	if fd == nil || fd.Message() == nil || fd.ContainingOneof() == nil || skipSections[key] {
		return fmt.Errorf("unknown section %q", key)
	}
	inner := om.NewField(fd).Message()
	if err := valueParse.Unmarshal(raw, inner.Interface()); err != nil {
		return fmt.Errorf("bad %s settings: %w", key, err)
	}
	om.Set(fd, protoreflect.ValueOfMessage(inner))
	var am *pb.AdminMessage
	if group == "config" {
		am = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetConfig{SetConfig: outer.(*pb.Config)}}
	} else {
		am = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetModuleConfig{SetModuleConfig: outer.(*pb.ModuleConfig)}}
	}
	if _, err := d.Admin(am); err != nil {
		return err
	}
	d.logf("info", "saved %s.%s", group, key)
	d.reloadSoon()
	return nil
}

// reloadSoon reconnects after a settings change so the mirror shows what the device now uses
// (many changes reboot the device anyway).
func (d *Device) reloadSoon() {
	go func() {
		time.Sleep(2 * time.Second)
		d.Reconnect()
	}()
}

// SetOwner changes the device's names.
func (d *Device) SetOwner(o OwnerView) error {
	o.LongName, o.ShortName = strings.TrimSpace(o.LongName), strings.TrimSpace(o.ShortName)
	if o.LongName == "" || o.ShortName == "" {
		return errors.New("long and short name are required")
	}
	if len(o.LongName) > 39 {
		return errors.New("long name is at most 39 bytes")
	}
	if len(o.ShortName) > 4 {
		return errors.New("short name is at most 4 bytes (one emoji, or 4 letters)")
	}
	u := &pb.User{LongName: o.LongName, ShortName: o.ShortName, IsLicensed: o.IsLicensed, IsUnmessagable: &o.IsUnmessagable}
	if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetOwner{SetOwner: u}}); err != nil {
		return err
	}
	d.logf("info", "owner set to %s (%s)", o.LongName, o.ShortName)
	d.reloadSoon()
	return nil
}

// ------------------------------------------------------------------ channels

type ChannelView struct {
	Index             int    `json:"index"`
	Role              string `json:"role"` // PRIMARY | SECONDARY | DISABLED
	Name              string `json:"name"`
	DisplayName       string `json:"display_name"`
	PSK               string `json:"psk"`      // base64
	PSKKind           string `json:"psk_kind"` // none | default | simple | aes128 | aes256
	Uplink            bool   `json:"uplink"`
	Downlink          bool   `json:"downlink"`
	PositionPrecision uint32 `json:"position_precision"`
	Muted             bool   `json:"muted"`
}

func pskKind(psk []byte) string {
	switch {
	case len(psk) == 0:
		return "none"
	case len(psk) == 1 && psk[0] == 1:
		return "default"
	case len(psk) == 1:
		return "simple"
	case len(psk) == 16:
		return "aes128"
	case len(psk) == 32:
		return "aes256"
	}
	return "custom"
}

// Channels lists the device's eight channel slots.
func (d *Device) Channels() ([]ChannelView, error) {
	snap := d.Snapshot()
	if snap.Config == nil {
		return nil, ErrOffline
	}
	out := []ChannelView{}
	for i := 0; i < 8; i++ {
		cv := ChannelView{Index: i, Role: "DISABLED", PSKKind: "none"}
		if i < len(snap.Channels) && snap.Channels[i] != nil {
			ch := snap.Channels[i]
			s := ch.GetSettings()
			cv.Role = ch.GetRole().String()
			cv.Name = s.GetName()
			cv.PSK = base64.StdEncoding.EncodeToString(s.GetPsk())
			cv.PSKKind = pskKind(s.GetPsk())
			cv.Uplink, cv.Downlink = s.GetUplinkEnabled(), s.GetDownlinkEnabled()
			cv.PositionPrecision = s.GetModuleSettings().GetPositionPrecision()
			cv.Muted = s.GetModuleSettings().GetIsMuted()
		}
		cv.DisplayName = channelNameLocked(snap, i)
		out = append(out, cv)
	}
	return out, nil
}

// ChannelInput is a channel edit. PSK is base64, or "default", "none", "random128", "random256".
type ChannelInput struct {
	Role              string `json:"role"`
	Name              string `json:"name"`
	PSK               string `json:"psk"`
	Uplink            bool   `json:"uplink"`
	Downlink          bool   `json:"downlink"`
	PositionPrecision uint32 `json:"position_precision"`
	Muted             bool   `json:"muted"`
}

func parsePSK(s string) ([]byte, error) {
	switch s {
	case "", "none":
		return nil, nil
	case "default":
		return []byte{1}, nil
	case "random128", "random256":
		n := 16
		if s == "random256" {
			n = 32
		}
		b := make([]byte, n)
		_, _ = rand.Read(b)
		return b, nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		if b, err = base64.RawURLEncoding.DecodeString(strings.TrimSpace(s)); err != nil {
			return nil, errors.New("the key must be base64")
		}
	}
	if len(b) != 0 && len(b) != 1 && len(b) != 16 && len(b) != 32 {
		return nil, errors.New("the key must be 0, 1, 16 or 32 bytes")
	}
	return b, nil
}

// SetChannel writes one channel slot.
func (d *Device) SetChannel(index int, in ChannelInput) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	if index < 0 || index > 7 {
		return errors.New("bad channel index")
	}
	role, ok := pb.Channel_Role_value[strings.ToUpper(in.Role)]
	if !ok {
		return errors.New("role must be PRIMARY, SECONDARY or DISABLED")
	}
	if index == 0 && pb.Channel_Role(role) != pb.Channel_PRIMARY {
		return errors.New("channel 0 is always the primary channel")
	}
	if index != 0 && pb.Channel_Role(role) == pb.Channel_PRIMARY {
		return errors.New("only channel 0 can be primary")
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) > 11 {
		return errors.New("channel names are at most 11 bytes")
	}
	psk, err := parsePSK(in.PSK)
	if err != nil {
		return err
	}
	ch := &pb.Channel{Index: int32(index), Role: pb.Channel_Role(role), Settings: &pb.ChannelSettings{
		Name: in.Name, Psk: psk, UplinkEnabled: in.Uplink, DownlinkEnabled: in.Downlink,
		ModuleSettings: &pb.ModuleSettings{PositionPrecision: in.PositionPrecision, IsMuted: in.Muted},
	}}
	if ch.Role == pb.Channel_DISABLED {
		ch.Settings = &pb.ChannelSettings{}
	}
	if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetChannel{SetChannel: ch}}); err != nil {
		return err
	}
	d.logf("info", "channel %d saved (%s)", index, ch.Role)
	d.reloadSoon()
	return nil
}

// ChannelURL is the share link (and QR code contents) for the device's enabled channels.
func (d *Device) ChannelURL(includeSecondary bool) (string, error) {
	snap := d.Snapshot()
	if snap.Config == nil {
		return "", ErrOffline
	}
	set := &pb.ChannelSet{LoraConfig: snap.Config.GetLora()}
	for _, ch := range snap.Channels {
		if ch == nil {
			continue
		}
		if ch.GetRole() == pb.Channel_PRIMARY || (includeSecondary && ch.GetRole() == pb.Channel_SECONDARY) {
			set.Settings = append(set.Settings, ch.GetSettings())
		}
	}
	b, err := proto.Marshal(set)
	if err != nil {
		return "", err
	}
	return "https://meshtastic.org/e/#" + base64.RawURLEncoding.EncodeToString(b), nil
}

// ImportChannels applies a meshtastic.org/e/# link: replace sets every slot (and the LoRa
// settings) from it; add puts the channels the device doesn't have yet into free secondary slots.
func (d *Device) ImportChannels(url string, replace bool) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	frag := url
	if i := strings.LastIndex(url, "#"); i >= 0 {
		frag = url[i+1:]
	}
	frag = strings.TrimRight(strings.TrimSpace(frag), "=")
	frag = strings.NewReplacer("+", "-", "/", "_").Replace(frag)
	raw, err := base64.RawURLEncoding.DecodeString(frag)
	if err != nil {
		return errors.New("that doesn't look like a Meshtastic channel link")
	}
	var set pb.ChannelSet
	if err := proto.Unmarshal(raw, &set); err != nil || len(set.Settings) == 0 {
		return errors.New("the link holds no channels")
	}
	snap := d.Snapshot()
	if snap.Config == nil {
		return ErrOffline
	}
	// Work out every change first: once the edit has begun, the device saves nothing until it's committed.
	var edits []*pb.AdminMessage
	setChannel := func(ch *pb.Channel) {
		edits = append(edits, &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetChannel{SetChannel: ch}})
	}
	if replace {
		for i := 0; i < 8; i++ {
			ch := &pb.Channel{Index: int32(i), Role: pb.Channel_DISABLED, Settings: &pb.ChannelSettings{}}
			if i < len(set.Settings) {
				ch.Settings = set.Settings[i]
				ch.Role = pb.Channel_SECONDARY
				if i == 0 {
					ch.Role = pb.Channel_PRIMARY
				}
			}
			setChannel(ch)
		}
		if set.LoraConfig != nil {
			edits = append(edits, &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetConfig{SetConfig: &pb.Config{PayloadVariant: &pb.Config_Lora{Lora: set.LoraConfig}}}})
		}
	} else {
		var free []int32
		for i := 1; i < 8; i++ {
			if i >= len(snap.Channels) || snap.Channels[i] == nil || snap.Channels[i].GetRole() == pb.Channel_DISABLED {
				free = append(free, int32(i))
			}
		}
		for _, s := range set.Settings {
			if hasChannel(snap.Channels, s) {
				continue
			}
			if len(free) == 0 {
				return errors.New("not enough free channel slots")
			}
			setChannel(&pb.Channel{Index: free[0], Role: pb.Channel_SECONDARY, Settings: s})
			free = free[1:]
		}
		if len(edits) == 0 {
			return errors.New("the device already has every channel in this link")
		}
	}

	if _, err := d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_BeginEditSettings{BeginEditSettings: true}}); err != nil {
		return err
	}
	var failed error
	for _, m := range edits {
		if _, failed = d.Admin(m); failed != nil {
			break
		}
	}
	// Also after a failure, or the device would keep every later change to itself.
	_, err = d.Admin(&pb.AdminMessage{PayloadVariant: &pb.AdminMessage_CommitEditSettings{CommitEditSettings: true}})
	d.reloadSoon()
	if err := errors.Join(failed, err); err != nil {
		return err
	}
	d.logf("info", "imported channels from a link (%d changes)", len(edits))
	return nil
}

// hasChannel reports whether an enabled slot already has this name and key.
func hasChannel(chs []*pb.Channel, s *pb.ChannelSettings) bool {
	for _, ch := range chs {
		if ch != nil && ch.GetRole() != pb.Channel_DISABLED && ch.GetSettings().GetName() == s.GetName() &&
			string(ch.GetSettings().GetPsk()) == string(s.GetPsk()) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------------ actions

// Action runs a device-level admin action.
func (d *Device) Action(name string) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	var m *pb.AdminMessage
	switch name {
	case "reboot":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_RebootSeconds{RebootSeconds: 2}}
	case "shutdown":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_ShutdownSeconds{ShutdownSeconds: 2}}
	case "nodedb_reset":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_NodedbReset{NodedbReset: true}}
	case "factory_reset_config":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_FactoryResetConfig{FactoryResetConfig: 1}}
	default:
		return fmt.Errorf("unknown action %q", name)
	}
	if _, err := d.Admin(m); err != nil {
		return err
	}
	d.logf("warn", "device action: %s", name)
	if name == "nodedb_reset" {
		_ = d.m.store.DeleteNodes(d.cfg.ID)
		d.reloadSoon()
	}
	return nil
}

// NodeAction favourites, ignores or removes a node in the device's NodeDB.
func (d *Device) NodeAction(num uint32, action string) error {
	var m *pb.AdminMessage
	t, f := true, false
	switch action {
	case "favorite":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetFavoriteNode{SetFavoriteNode: num}}
	case "unfavorite":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_RemoveFavoriteNode{RemoveFavoriteNode: num}}
	case "ignore":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetIgnoredNode{SetIgnoredNode: num}}
	case "unignore":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_RemoveIgnoredNode{RemoveIgnoredNode: num}}
	case "remove":
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_RemoveByNodenum{RemoveByNodenum: num}}
	default:
		return fmt.Errorf("unknown node action %q", action)
	}
	if _, err := d.Admin(m); err != nil {
		return err
	}
	switch action {
	case "favorite":
		d.setNodeFlag(num, &t, nil)
	case "unfavorite":
		d.setNodeFlag(num, &f, nil)
	case "ignore":
		d.setNodeFlag(num, nil, &t)
	case "unignore":
		d.setNodeFlag(num, nil, &f)
	case "remove":
		d.forgetNode(num)
	}
	return nil
}

// SetFixedPosition sets (or with nil clears) the device's fixed position.
func (d *Device) SetFixedPosition(lat, lon *float64, alt int32) error {
	if err := d.notScanning(); err != nil {
		return err
	}
	var m *pb.AdminMessage
	if lat == nil || lon == nil {
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_RemoveFixedPosition{RemoveFixedPosition: true}}
	} else {
		if math.Abs(*lat) > 90 || math.Abs(*lon) > 180 {
			return errors.New("latitude goes from -90 to 90 and longitude from -180 to 180")
		}
		la, lo := int32(math.Round(*lat*1e7)), int32(math.Round(*lon*1e7))
		m = &pb.AdminMessage{PayloadVariant: &pb.AdminMessage_SetFixedPosition{SetFixedPosition: &pb.Position{LatitudeI: &la, LongitudeI: &lo, Altitude: &alt}}}
	}
	if _, err := d.Admin(m); err != nil {
		return err
	}
	d.reloadSoon()
	return nil
}

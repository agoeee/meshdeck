// Package web serves MeshDeck's JSON API, its event stream and the built web GUI.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"meshdeck/internal/core"
	"meshdeck/internal/store"
)

//go:embed all:dist
var dist embed.FS

type Server struct {
	m       *core.Manager
	version string
	started time.Time
}

func New(m *core.Manager, version string) *Server {
	return &Server{m: m, version: version, started: time.Now()}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := func(pattern string, h func(w http.ResponseWriter, r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := h(w, r)
			if err != nil {
				writeErr(w, err)
				return
			}
			if v == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			writeJSON(w, http.StatusOK, v)
		})
	}

	api("GET /api/v1/info", s.info)
	api("GET /api/v1/devices", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.m.Statuses(), nil })
	api("POST /api/v1/devices", s.addDevice)
	api("PATCH /api/v1/devices/{id}", s.updateDevice)
	api("DELETE /api/v1/devices/{id}", s.removeDevice)
	api("POST /api/v1/devices/{id}/reconnect", s.reconnect)
	api("POST /api/v1/devices/{id}/action", s.action)

	api("GET /api/v1/devices/{id}/nodes", s.nodes)
	api("POST /api/v1/devices/{id}/nodes/{num}/action", s.nodeAction)
	api("POST /api/v1/devices/{id}/request", s.request)

	api("GET /api/v1/devices/{id}/conversations", s.conversations)
	api("GET /api/v1/devices/{id}/messages", s.messages)
	api("POST /api/v1/devices/{id}/messages", s.sendMessage)
	api("POST /api/v1/devices/{id}/read", s.markRead)

	api("GET /api/v1/devices/{id}/channels", s.channels)
	api("PUT /api/v1/devices/{id}/channels/{index}", s.setChannel)
	api("GET /api/v1/devices/{id}/channel-url", s.channelURL)
	api("POST /api/v1/devices/{id}/channels/import", s.importChannels)

	api("GET /api/v1/schema", func(w http.ResponseWriter, r *http.Request) (any, error) { return core.Schema(), nil })
	api("GET /api/v1/devices/{id}/config", s.config)
	api("PUT /api/v1/devices/{id}/config/{group}/{key}", s.setSection)
	api("PUT /api/v1/devices/{id}/owner", s.setOwner)
	api("PUT /api/v1/devices/{id}/fixed-position", s.fixedPosition)

	api("GET /api/v1/devices/{id}/discovery", s.discovery)
	api("POST /api/v1/devices/{id}/discovery", s.startDiscovery)
	api("DELETE /api/v1/devices/{id}/discovery", s.cancelDiscovery)
	api("GET /api/v1/devices/{id}/discovery/{sid}", s.discoverySession)
	api("DELETE /api/v1/devices/{id}/discovery/{sid}", s.deleteDiscovery)
	api("POST /api/v1/devices/{id}/discovery/{sid}/apply", s.applyDiscovery)
	api("POST /api/v1/devices/{id}/beacons/{key}/join", s.joinBeacon)
	api("DELETE /api/v1/devices/{id}/beacons/{key}", s.forgetBeacon)

	api("GET /api/v1/packets", s.packets)
	api("GET /api/v1/devices/{id}/stats", s.stats)
	api("GET /api/v1/logs", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.m.Logs().Lines(intParam(r, "limit", 500)), nil
	})
	mux.HandleFunc("GET /api/v1/events", s.events)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	mux.Handle("/", spa())
	return mux
}

// ------------------------------------------------------------------ helpers

type httpError struct {
	status int
	msg    string
}

func (e httpError) Error() string { return e.msg }

func badRequest(format string, args ...any) error {
	return httpError{http.StatusBadRequest, fmt.Sprintf(format, args...)}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	var he httpError
	switch {
	case errors.As(err, &he):
		status = he.status
	case errors.Is(err, core.ErrNoDevice):
		status = http.StatusNotFound
	case errors.Is(err, core.ErrOffline):
		status = http.StatusServiceUnavailable
	case errors.Is(err, core.ErrScanning):
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return badRequest("bad request body: %v", err)
	}
	return nil
}

func intParam(r *http.Request, name string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil {
		return v
	}
	return def
}

func (s *Server) dev(r *http.Request) (*core.Device, error) { return s.m.Device(r.PathValue("id")) }

// parseNode accepts !abcd1234 or a decimal node number.
func parseNode(v string) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, badRequest("missing node")
	}
	if strings.HasPrefix(v, "!") {
		n, err := strconv.ParseUint(v[1:], 16, 32)
		if err != nil {
			return 0, badRequest("bad node id %q", v)
		}
		return uint32(n), nil
	}
	if n, err := strconv.ParseUint(v, 10, 32); err == nil {
		return uint32(n), nil
	}
	return 0, badRequest("bad node %q", v)
}

// ------------------------------------------------------------------ handlers

func (s *Server) info(w http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]any{"version": s.version, "uptime_s": int(time.Since(s.started).Seconds()), "max_text_bytes": core.MaxTextBytes}, nil
}

func (s *Server) addDevice(w http.ResponseWriter, r *http.Request) (any, error) {
	var in core.DeviceInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.m.Add(in)
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) (any, error) {
	var in core.DeviceInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return s.m.Update(r.PathValue("id"), in)
}

func (s *Server) removeDevice(w http.ResponseWriter, r *http.Request) (any, error) {
	return nil, s.m.Remove(r.PathValue("id"))
}

func (s *Server) reconnect(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	d.Reconnect()
	return nil, nil
}

func (s *Server) action(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.Action(in.Action)
}

func (s *Server) nodes(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return d.Nodes(), nil
}

func (s *Server) nodeAction(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	num, err := parseNode(r.PathValue("num"))
	if err != nil {
		return nil, err
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.NodeAction(num, in.Action)
}

func (s *Server) request(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Kind    string `json:"kind"`
		To      string `json:"to"`
		Channel int    `json:"channel"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	to, err := parseNode(in.To)
	if err != nil {
		return nil, err
	}
	id, err := d.Request(in.Kind, to, in.Channel)
	if err != nil {
		return nil, err
	}
	return map[string]any{"request_id": id}, nil
}

func conversation(r *http.Request) (store.Conversation, error) {
	q := r.URL.Query()
	if peer := q.Get("peer"); peer != "" {
		n, err := parseNode(peer)
		if err != nil {
			return store.Conversation{}, err
		}
		return store.Conversation{DM: true, Peer: n}, nil
	}
	ch, err := strconv.Atoi(q.Get("channel"))
	if err != nil || ch < 0 || ch > 7 {
		return store.Conversation{}, badRequest("give channel=0..7 or peer=!nodeid")
	}
	return store.Conversation{Channel: ch}, nil
}

func (s *Server) conversations(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return s.m.Store().Conversations(d.ID(), d.NodeNum())
}

func (s *Server) messages(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	c, err := conversation(r)
	if err != nil {
		return nil, err
	}
	return s.m.Store().Messages(d.ID(), d.NodeNum(), c, int64(intParam(r, "before", 0)), intParam(r, "limit", 200))
}

func (s *Server) markRead(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	c, err := conversation(r)
	if err != nil {
		return nil, err
	}
	return nil, s.m.Store().MarkRead(d.ID(), d.NodeNum(), c)
}

func (s *Server) sendMessage(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		To      string `json:"to"` // "" or "!ffffffff" = the channel
		Channel int    `json:"channel"`
		Text    string `json:"text"`
		ReplyID uint32 `json:"reply_id"`
		Emoji   bool   `json:"emoji"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	to := uint32(core.Broadcast)
	if in.To != "" {
		if to, err = parseNode(in.To); err != nil {
			return nil, err
		}
	}
	return d.SendText(to, in.Channel, in.Text, in.ReplyID, in.Emoji)
}

func (s *Server) channels(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return d.Channels()
}

func (s *Server) setChannel(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		return nil, badRequest("bad channel index")
	}
	var in core.ChannelInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.SetChannel(idx, in)
}

func (s *Server) channelURL(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	u, err := d.ChannelURL(r.URL.Query().Get("all") != "0")
	if err != nil {
		return nil, err
	}
	return map[string]string{"url": u}, nil
}

func (s *Server) importChannels(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		URL     string `json:"url"`
		Replace bool   `json:"replace"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.ImportChannels(in.URL, in.Replace)
}

func (s *Server) config(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	return d.ConfigValues()
}

func (s *Server) setSection(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := decode(r, &raw); err != nil {
		return nil, err
	}
	return nil, d.SetSection(r.PathValue("group"), r.PathValue("key"), raw)
}

func (s *Server) setOwner(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in core.OwnerView
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.SetOwner(in)
}

func (s *Server) fixedPosition(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	var in struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
		Alt int32    `json:"alt"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	return nil, d.SetFixedPosition(in.Lat, in.Lon, in.Alt)
}

func (s *Server) packets(w http.ResponseWriter, r *http.Request) (any, error) {
	q := r.URL.Query()
	return s.m.Store().Packets(store.PacketQuery{Device: q.Get("device"), Before: int64(intParam(r, "before", 0)),
		Limit: intParam(r, "limit", 200), Port: q.Get("port"), From: q.Get("from")})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) (any, error) {
	d, err := s.dev(r)
	if err != nil {
		return nil, err
	}
	window, step := time.Hour, time.Minute
	switch r.URL.Query().Get("window") {
	case "24h":
		window, step = 24*time.Hour, 15*time.Minute
	case "7d":
		window, step = 7*24*time.Hour, 2*time.Hour
	}
	since := time.Now().Add(-window)
	st := s.m.Store()
	ports, err := st.PortCounts(d.ID(), since)
	if err != nil {
		return nil, err
	}
	buckets, err := st.PacketBuckets(d.ID(), since, step)
	if err != nil {
		return nil, err
	}
	top, err := st.TopSenders(d.ID(), since, 10)
	if err != nil {
		return nil, err
	}
	samples, err := st.Samples(d.ID(), since)
	if err != nil {
		return nil, err
	}
	return map[string]any{"window_s": int(window.Seconds()), "step_s": int(step.Seconds()), "ports": ports,
		"buckets": buckets, "top_senders": top, "samples": samples}, nil
}

// events streams live events (Server-Sent Events).
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, unsub := s.m.Bus().Subscribe()
	defer unsub()
	send := func(typ string, v any) bool {
		b, err := json.Marshal(v)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	for _, st := range s.m.Statuses() {
		send("status", st)
	}
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		case ev, ok := <-ch:
			if !ok || !send(ev.Type, ev.Data) {
				return
			}
		}
	}
}

// spa serves the built GUI, falling back to index.html for client-side routes.
func spa() http.Handler {
	sub, _ := fs.Sub(dist, "dist")
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
			// A page from before an update asks for scripts that are gone. It reloads when they're missing.
			if strings.HasPrefix(p, "assets/") {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		b, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "GUI not built", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
}

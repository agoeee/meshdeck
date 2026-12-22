// Package store keeps MeshDeck's state in one SQLite file: the devices to connect to, chat
// messages, a rolling packet log, the last-known node lists and telemetry samples for charts.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Retention for the rolling tables.
const (
	PacketRetention = 7 * 24 * time.Hour
	SampleRetention = 30 * 24 * time.Hour
	MaxPackets      = 200_000
)

type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS devices (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	address TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	created INTEGER NOT NULL,
	sort INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	device TEXT NOT NULL,
	packet_id INTEGER NOT NULL,
	from_num INTEGER NOT NULL,
	to_num INTEGER NOT NULL,
	channel INTEGER NOT NULL,
	text TEXT NOT NULL,
	time INTEGER NOT NULL,
	direction TEXT NOT NULL,
	status TEXT NOT NULL,
	error TEXT NOT NULL DEFAULT '',
	rssi INTEGER,
	snr REAL,
	hops INTEGER,
	pki INTEGER NOT NULL DEFAULT 0,
	reply_id INTEGER NOT NULL DEFAULT 0,
	emoji INTEGER NOT NULL DEFAULT 0,
	read INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS messages_device_time ON messages(device, time);
CREATE INDEX IF NOT EXISTS messages_packet ON messages(device, packet_id);
CREATE INDEX IF NOT EXISTS messages_unread ON messages(device) WHERE direction = 'in' AND read = 0;
CREATE TABLE IF NOT EXISTS packets (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	device TEXT NOT NULL,
	time INTEGER NOT NULL,
	port TEXT NOT NULL,
	direction TEXT NOT NULL,
	from_id TEXT NOT NULL,
	json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS packets_device_time ON packets(device, time);
CREATE INDEX IF NOT EXISTS packets_time ON packets(time);
CREATE TABLE IF NOT EXISTS nodes (
	device TEXT NOT NULL,
	num INTEGER NOT NULL,
	last_heard INTEGER NOT NULL,
	json TEXT NOT NULL,
	PRIMARY KEY (device, num)
);
CREATE TABLE IF NOT EXISTS samples (
	device TEXT NOT NULL,
	time INTEGER NOT NULL,
	json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS samples_device_time ON samples(device, time);
CREATE TABLE IF NOT EXISTS discoveries (
	id TEXT PRIMARY KEY,
	device TEXT NOT NULL,
	started INTEGER NOT NULL,
	json TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS discoveries_device ON discoveries(device, started);
CREATE TABLE IF NOT EXISTS beacons (
	device TEXT NOT NULL,
	key TEXT NOT NULL,
	time INTEGER NOT NULL,
	json TEXT NOT NULL,
	PRIMARY KEY (device, key)
);
`

// Open opens (creating if needed) the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite writes one at a time; one connection avoids "database is locked".
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("store: schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ------------------------------------------------------------------ devices

type Device struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Enabled bool   `json:"enabled"`
	Created int64  `json:"created"`
}

func (s *Store) Devices() ([]Device, error) {
	rows, err := s.db.Query(`SELECT id, name, address, enabled, created FROM devices ORDER BY sort, created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Enabled, &d.Created); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) PutDevice(d Device) error {
	_, err := s.db.Exec(`INSERT INTO devices (id, name, address, enabled, created) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, address = excluded.address, enabled = excluded.enabled`,
		d.ID, d.Name, d.Address, d.Enabled, d.Created)
	return err
}

// DeleteDevice removes a device and everything recorded for it.
func (s *Store) DeleteDevice(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, t := range []string{"devices WHERE id", "messages WHERE device", "packets WHERE device", "nodes WHERE device", "samples WHERE device", "discoveries WHERE device", "beacons WHERE device"} {
		if _, err := tx.Exec("DELETE FROM "+t+" = ?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ------------------------------------------------------------------ messages

type Message struct {
	ID        int64    `json:"id"`
	Device    string   `json:"device"`
	PacketID  uint32   `json:"packet_id"`
	From      uint32   `json:"-"`
	To        uint32   `json:"-"`
	FromID    string   `json:"from"`
	ToID      string   `json:"to"`
	Channel   int      `json:"channel"`
	Text      string   `json:"text"`
	Time      int64    `json:"time"`
	Direction string   `json:"direction"` // in | out
	Status    string   `json:"status"`    // received | queued | sent | acked | delivered | failed
	Error     string   `json:"error"`
	RSSI      *int     `json:"rssi"`
	SNR       *float64 `json:"snr"`
	Hops      *int     `json:"hops"`
	PKI       bool     `json:"pki"`
	ReplyID   uint32   `json:"reply_id"`
	Emoji     bool     `json:"emoji"`
	Read      bool     `json:"read"`
}

func NodeID(num uint32) string { return fmt.Sprintf("!%08x", num) }

func (m *Message) fill() { m.FromID, m.ToID = NodeID(m.From), NodeID(m.To) }

func (s *Store) AddMessage(m *Message) error {
	r, err := s.db.Exec(`INSERT INTO messages (device, packet_id, from_num, to_num, channel, text, time, direction, status, error, rssi, snr, hops, pki, reply_id, emoji, read)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Device, m.PacketID, m.From, m.To, m.Channel, m.Text, m.Time, m.Direction, m.Status, m.Error, m.RSSI, m.SNR, m.Hops, m.PKI, m.ReplyID, m.Emoji, m.Read)
	if err != nil {
		return err
	}
	m.ID, _ = r.LastInsertId()
	m.fill()
	return nil
}

// SetMessageStatus updates an outgoing message found by packet id and returns it.
func (s *Store) SetMessageStatus(device string, packetID uint32, status, errText string) (*Message, error) {
	r, err := s.db.Exec(`UPDATE messages SET status = ?, error = ? WHERE device = ? AND packet_id = ? AND direction = 'out'`, status, errText, device, packetID)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, sql.ErrNoRows
	}
	ms, err := s.queryMessages(`WHERE device = ? AND packet_id = ? AND direction = 'out' ORDER BY id DESC LIMIT 1`, device, packetID)
	if err != nil || len(ms) == 0 {
		return nil, errors.Join(err, sql.ErrNoRows)
	}
	return &ms[0], nil
}

const msgCols = `id, device, packet_id, from_num, to_num, channel, text, time, direction, status, error, rssi, snr, hops, pki, reply_id, emoji, read`

func (s *Store) queryMessages(where string, args ...any) ([]Message, error) {
	rows, err := s.db.Query(`SELECT `+msgCols+` FROM messages `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.Device, &m.PacketID, &m.From, &m.To, &m.Channel, &m.Text, &m.Time, &m.Direction, &m.Status, &m.Error,
			&m.RSSI, &m.SNR, &m.Hops, &m.PKI, &m.ReplyID, &m.Emoji, &m.Read); err != nil {
			return nil, err
		}
		m.fill()
		out = append(out, m)
	}
	return out, rows.Err()
}

// Conversation selects a chat: a channel index (DM false) or a direct conversation with Peer.
type Conversation struct {
	DM      bool
	Channel int
	Peer    uint32
}

func convWhere(me uint32, c Conversation) (string, []any) {
	if c.DM {
		return `to_num != 4294967295 AND ((from_num = ? AND to_num = ?) OR (from_num = ? AND to_num = ?))`, []any{c.Peer, me, me, c.Peer}
	}
	return `to_num = 4294967295 AND channel = ?`, []any{c.Channel}
}

// Messages returns a conversation's messages, oldest first, at most limit before beforeID (0 = newest).
func (s *Store) Messages(device string, me uint32, c Conversation, beforeID int64, limit int) ([]Message, error) {
	w, args := convWhere(me, c)
	q := `WHERE device = ? AND ` + w
	all := append([]any{device}, args...)
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if beforeID > 0 {
		q += ` AND id < ?`
		all = append(all, beforeID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	all = append(all, limit)
	ms, err := s.queryMessages(q, all...)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(ms)-1; i < j; i, j = i+1, j-1 {
		ms[i], ms[j] = ms[j], ms[i]
	}
	return ms, nil
}

// MarkRead marks a conversation's incoming messages read.
func (s *Store) MarkRead(device string, me uint32, c Conversation) error {
	w, args := convWhere(me, c)
	_, err := s.db.Exec(`UPDATE messages SET read = 1 WHERE device = ? AND direction = 'in' AND read = 0 AND `+w, append([]any{device}, args...)...)
	return err
}

type ConversationSummary struct {
	Key     string   `json:"key"` // ch:<index> or dm:<node id>
	Channel int      `json:"channel"`
	Peer    string   `json:"peer,omitempty"`
	Unread  int      `json:"unread"`
	Last    *Message `json:"last"`
}

// Conversations lists every conversation of a device with its last message and unread count.
func (s *Store) Conversations(device string, me uint32) ([]ConversationSummary, error) {
	rows, err := s.db.Query(`
		SELECT CASE WHEN to_num = 4294967295 THEN 'ch:' || channel
		            ELSE 'dm:' || CASE WHEN from_num = ? THEN to_num ELSE from_num END END AS k,
		       MAX(id), SUM(CASE WHEN direction = 'in' AND read = 0 THEN 1 ELSE 0 END)
		FROM messages WHERE device = ? GROUP BY k`, me, device)
	if err != nil {
		return nil, err
	}
	type agg struct {
		key    string
		last   int64
		unread int
	}
	var aggs []agg
	for rows.Next() {
		var a agg
		if err := rows.Scan(&a.key, &a.last, &a.unread); err != nil {
			rows.Close()
			return nil, err
		}
		aggs = append(aggs, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []ConversationSummary{}
	for _, a := range aggs {
		ms, err := s.queryMessages(`WHERE id = ?`, a.last)
		if err != nil || len(ms) == 0 {
			continue
		}
		cs := ConversationSummary{Unread: a.unread, Last: &ms[0]}
		var n uint64
		if _, err := fmt.Sscanf(a.key, "ch:%d", &n); err == nil {
			cs.Key, cs.Channel = a.key, int(n)
		} else if _, err := fmt.Sscanf(a.key, "dm:%d", &n); err == nil {
			cs.Peer = NodeID(uint32(n))
			cs.Key = "dm:" + cs.Peer
			cs.Channel = ms[0].Channel
		}
		out = append(out, cs)
	}
	return out, nil
}

// UnreadCount is the device's unread incoming messages.
func (s *Store) UnreadCount(device string) int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE device = ? AND direction = 'in' AND read = 0`, device).Scan(&n)
	return n
}

// ------------------------------------------------------------------ packets

// AddPacket stores a packet record (any JSON-able value) and returns its sequence number.
func (s *Store) AddPacket(device string, t time.Time, port, direction, fromID string, rec any) (int64, error) {
	b, err := json.Marshal(rec)
	if err != nil {
		return 0, err
	}
	r, err := s.db.Exec(`INSERT INTO packets (device, time, port, direction, from_id, json) VALUES (?, ?, ?, ?, ?, ?)`,
		device, t.UnixMilli(), port, direction, fromID, string(b))
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

type PacketQuery struct {
	Device string // "" = every device
	Before int64  // seq, 0 = newest
	Limit  int
	Port   string
	From   string
}

// Packets returns raw JSON records with their sequence numbers filled in, newest first.
func (s *Store) Packets(q PacketQuery) ([]json.RawMessage, error) {
	where, args := "WHERE 1=1", []any{}
	if q.Device != "" {
		where += " AND device = ?"
		args = append(args, q.Device)
	}
	if q.Before > 0 {
		where += " AND seq < ?"
		args = append(args, q.Before)
	}
	if q.Port != "" {
		where += " AND port = ?"
		args = append(args, q.Port)
	}
	if q.From != "" {
		where += " AND from_id = ?"
		args = append(args, q.From)
	}
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 200
	}
	rows, err := s.db.Query(`SELECT json_set(json, '$.seq', seq) FROM packets `+where+` ORDER BY seq DESC LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(j))
	}
	return out, rows.Err()
}

type PortCount struct {
	Port string `json:"port"`
	RX   int    `json:"rx"`
	TX   int    `json:"tx"`
}

// PortCounts counts packets by port since t.
func (s *Store) PortCounts(device string, since time.Time) ([]PortCount, error) {
	rows, err := s.db.Query(`SELECT port, SUM(direction = 'rx'), SUM(direction = 'tx') FROM packets
		WHERE device = ? AND time >= ? GROUP BY port ORDER BY COUNT(*) DESC`, device, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PortCount{}
	for rows.Next() {
		var p PortCount
		if err := rows.Scan(&p.Port, &p.RX, &p.TX); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type Bucket struct {
	Time int64 `json:"time"`
	RX   int   `json:"rx"`
	TX   int   `json:"tx"`
}

// PacketBuckets counts packets per bucket of width step since t.
func (s *Store) PacketBuckets(device string, since time.Time, step time.Duration) ([]Bucket, error) {
	ms := step.Milliseconds()
	rows, err := s.db.Query(`SELECT (time / ?) * ?, SUM(direction = 'rx'), SUM(direction = 'tx') FROM packets
		WHERE device = ? AND time >= ? GROUP BY 1 ORDER BY 1`, ms, ms, device, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bucket{}
	for rows.Next() {
		var b Bucket
		if err := rows.Scan(&b.Time, &b.RX, &b.TX); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

type TopSender struct {
	From  string `json:"from"`
	Count int    `json:"count"`
}

func (s *Store) TopSenders(device string, since time.Time, limit int) ([]TopSender, error) {
	rows, err := s.db.Query(`SELECT from_id, COUNT(*) FROM packets WHERE device = ? AND time >= ? AND direction = 'rx'
		GROUP BY from_id ORDER BY 2 DESC LIMIT ?`, device, since.UnixMilli(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopSender{}
	for rows.Next() {
		var t TopSender
		if err := rows.Scan(&t.From, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ nodes

const putNode = `INSERT INTO nodes (device, num, last_heard, json) VALUES (?, ?, ?, ?)
	ON CONFLICT(device, num) DO UPDATE SET last_heard = excluded.last_heard, json = excluded.json`

func (s *Store) PutNode(device string, num uint32, lastHeard int64, node any) error {
	b, err := json.Marshal(node)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(putNode, device, num, lastHeard, string(b))
	return err
}

// NodeRow is one node for ReplaceNodes.
type NodeRow struct {
	Num       uint32
	LastHeard int64
	Node      any
}

// ReplaceNodes swaps a device's whole node list in one go.
func (s *Store) ReplaceNodes(device string, nodes []NodeRow) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM nodes WHERE device = ?`, device); err != nil {
		return err
	}
	st, err := tx.Prepare(putNode)
	if err != nil {
		return err
	}
	defer st.Close()
	for _, n := range nodes {
		b, err := json.Marshal(n.Node)
		if err != nil {
			return err
		}
		if _, err := st.Exec(device, n.Num, n.LastHeard, string(b)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteNode(device string, num uint32) error {
	_, err := s.db.Exec(`DELETE FROM nodes WHERE device = ? AND num = ?`, device, num)
	return err
}

func (s *Store) DeleteNodes(device string) error {
	_, err := s.db.Exec(`DELETE FROM nodes WHERE device = ?`, device)
	return err
}

// Nodes returns a device's stored nodes as raw JSON.
func (s *Store) Nodes(device string) ([]json.RawMessage, error) {
	rows, err := s.db.Query(`SELECT json FROM nodes WHERE device = ? ORDER BY last_heard DESC`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(j))
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ samples

func (s *Store) AddSample(device string, t time.Time, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO samples (device, time, json) VALUES (?, ?, ?)`, device, t.UnixMilli(), string(b))
	return err
}

func (s *Store) Samples(device string, since time.Time) ([]json.RawMessage, error) {
	rows, err := s.db.Query(`SELECT json FROM samples WHERE device = ? AND time >= ? ORDER BY time`, device, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(j))
	}
	return out, rows.Err()
}

// Prune drops old packets and samples.
func (s *Store) Prune(now time.Time) error {
	if _, err := s.db.Exec(`DELETE FROM packets WHERE time < ?`, now.Add(-PacketRetention).UnixMilli()); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM packets WHERE seq <= (SELECT MAX(seq) FROM packets) - ?`, MaxPackets); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM samples WHERE time < ?`, now.Add(-SampleRetention).UnixMilli())
	return err
}

// ------------------------------------------------------------------ discovery scans

func (s *Store) PutDiscovery(id, device string, started int64, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO discoveries (id, device, started, json) VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET json = excluded.json`, id, device, started, string(b))
	return err
}

// Discoveries lists a device's scans, newest first.
func (s *Store) Discoveries(device string, limit int) ([]json.RawMessage, error) {
	rows, err := s.db.Query(`SELECT json FROM discoveries WHERE device = ? ORDER BY started DESC LIMIT ?`, device, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(j))
	}
	return out, rows.Err()
}

func (s *Store) Discovery(device, id string) (json.RawMessage, error) {
	var j string
	err := s.db.QueryRow(`SELECT json FROM discoveries WHERE device = ? AND id = ?`, device, id).Scan(&j)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(j), nil
}

func (s *Store) DeleteDiscovery(device, id string) error {
	_, err := s.db.Exec(`DELETE FROM discoveries WHERE device = ? AND id = ?`, device, id)
	return err
}

// ------------------------------------------------------------------ mesh beacons

func (s *Store) PutBeacon(device, key string, t int64, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO beacons (device, key, time, json) VALUES (?, ?, ?, ?)
		ON CONFLICT(device, key) DO UPDATE SET time = excluded.time, json = excluded.json`, device, key, t, string(b))
	return err
}

// Beacons lists the beacons a device has heard, newest first.
func (s *Store) Beacons(device string) ([]json.RawMessage, error) {
	rows, err := s.db.Query(`SELECT json FROM beacons WHERE device = ? ORDER BY time DESC LIMIT 100`, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var j string
		if err := rows.Scan(&j); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(j))
	}
	return out, rows.Err()
}

func (s *Store) DeleteBeacon(device, key string) error {
	_, err := s.db.Exec(`DELETE FROM beacons WHERE device = ? AND key = ?`, device, key)
	return err
}

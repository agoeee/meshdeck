package core

import (
	"fmt"
	"sync"
	"time"
)

// Event is one thing pushed to the browser's event stream.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// Bus fans events out to subscribers (the open event streams). Slow subscribers lose events
// rather than block the device loops.
type Bus struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewBus() *Bus { return &Bus{subs: map[chan Event]struct{}{}} }

func (b *Bus) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 512)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}

// Active reports whether anyone is listening.
func (b *Bus) Active() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs) > 0
}

func (b *Bus) Publish(typ string, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- Event{Type: typ, Data: data}:
		default:
		}
	}
}

// ------------------------------------------------------------------ logs

type LogLine struct {
	Seq     int64  `json:"seq"`
	Time    int64  `json:"time"`
	Level   string `json:"level"`
	Source  string `json:"source"` // "meshdeck" or a device id
	Message string `json:"message"`
}

// Logs keeps the newest lines in memory and publishes each one.
type Logs struct {
	mu    sync.Mutex
	lines []LogLine
	seq   int64
	bus   *Bus
	max   int
}

func NewLogs(bus *Bus, max int) *Logs { return &Logs{bus: bus, max: max} }

func (l *Logs) Add(level, source, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	l.mu.Lock()
	l.seq++
	line := LogLine{Seq: l.seq, Time: time.Now().UnixMilli(), Level: level, Source: source, Message: msg}
	l.lines = append(l.lines, line)
	if len(l.lines) > l.max {
		l.lines = append([]LogLine(nil), l.lines[len(l.lines)-l.max:]...)
	}
	l.mu.Unlock()
	fmt.Printf("%s %-5s [%s] %s\n", time.Now().Format(time.RFC3339), level, source, msg)
	l.bus.Publish("log", line)
}

func (l *Logs) Lines(limit int) []LogLine {
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit <= 0 || limit > len(l.lines) {
		limit = len(l.lines)
	}
	return append([]LogLine(nil), l.lines[len(l.lines)-limit:]...)
}

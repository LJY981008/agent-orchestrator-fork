package ladoselfwatch

import (
	"context"
	"log/slog"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	// tapQueueSize is how many events the Tap holds for the collector; a
	// record that finds it full is dropped and counted, never waited for.
	tapQueueSize = 1024
	// tapHTTPMessage is the message httpd logs each request with
	// (httpd/log.go); one with a 5xx status is an error event.
	tapHTTPMessage = "http request"
	// tapHTTPLocation is the Location of an HTTP 5xx event.
	tapHTTPLocation = "httpd"
)

// SelfLogAttr marks a logger, or one record, as self-watch's own: the Tap
// passes its records on but never makes events of them, so self-watch's
// warnings make no incident of their own. Every self-watch logger carries
// it; the analysis loop in ladotask, which cannot import this package, uses
// the same domain.LadoSelfWatchLogKey.
var SelfLogAttr = slog.Bool(domain.LadoSelfWatchLogKey, true)

// Tap sits between the daemon's loggers and their handlers. While it is on,
// it queues the records self-watch counts as daemon_log events: those at
// WARN or above, and 'http request' records with a status of 500 or more
// (error events). It never changes what the handlers inside write. A Tap is
// safe for concurrent use; it starts off.
type Tap struct {
	on      atomic.Bool
	queue   chan domain.LadoSelfEvent
	dropped atomic.Int64
}

// NewTap makes a Tap that is off.
func NewTap() *Tap {
	return &Tap{queue: make(chan domain.LadoSelfEvent, tapQueueSize)}
}

// SetEnabled turns the Tap on or off. The collector turns it on while
// self-watch and its daemon_log source are on in a LADO-mode project.
func (t *Tap) SetEnabled(on bool) { t.on.Store(on) }

// On reports whether the Tap queues events.
func (t *Tap) On() bool { return t.on.Load() }

// Events is the queue the collector reads.
func (t *Tap) Events() <-chan domain.LadoSelfEvent { return t.queue }

// TakeDropped returns how many events found the queue full since the last
// call, and starts the count over.
func (t *Tap) TakeDropped() int64 { return t.dropped.Swap(0) }

// tapOffer queues an event without blocking.
func (t *Tap) tapOffer(ev domain.LadoSelfEvent) {
	select {
	case t.queue <- ev:
	default:
		t.dropped.Add(1)
	}
}

// Handler wraps inner. The handler it returns is enabled for a level when
// inner is, or, while the Tap is on, for INFO and above (so it sees 'http
// request'). It hands a record to inner only when inner takes its level.
func (t *Tap) Handler(inner slog.Handler) slog.Handler {
	return &tapHandler{tap: t, inner: inner}
}

// tapHandler is one logger's view of the Tap: the handler inside, and what
// WithAttrs and WithGroup added to it.
type tapHandler struct {
	tap   *Tap
	inner slog.Handler
	// self is set once the attributes carry the self mark: no record of
	// this handler or of one derived from it becomes an event.
	self bool
	// prefix is the open groups, "a.b.", put before the later keys.
	prefix string
	// attrs are the attributes WithAttrs added, flattened.
	attrs []tapAttr
}

// tapAttr is one flattened attribute: key is its own key, full the key with
// its groups.
type tapAttr struct {
	key   string
	full  string
	value slog.Value
}

func (h *tapHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.inner.Enabled(ctx, level) {
		return true
	}
	return !h.self && level >= slog.LevelInfo && h.tap.on.Load()
}

func (h *tapHandler) Handle(ctx context.Context, r slog.Record) error {
	var err error
	if h.inner.Enabled(ctx, r.Level) {
		err = h.inner.Handle(ctx, r)
	}
	if h.self || !h.tap.on.Load() {
		return err
	}
	if ev, ok := h.tapEvent(r); ok {
		h.tap.tapOffer(ev)
	}
	return err
}

func (h *tapHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	next := *h
	next.inner = h.inner.WithAttrs(attrs)
	next.attrs = slices.Clip(h.attrs)
	for _, a := range attrs {
		next.attrs, next.self = tapFlatten(next.attrs, h.prefix, a, next.self)
	}
	return &next
}

func (h *tapHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.inner = h.inner.WithGroup(name)
	next.prefix = h.prefix + name + "."
	return &next
}

// tapFlatten appends a's leaves to out, under prefix, and reports whether
// self is set or one of them is the self mark.
func tapFlatten(out []tapAttr, prefix string, a slog.Attr, self bool) ([]tapAttr, bool) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		inner := prefix
		if a.Key != "" {
			inner = prefix + a.Key + "."
		}
		for _, g := range v.Group() {
			out, self = tapFlatten(out, inner, g, self)
		}
		return out, self
	}
	if a.Key == "" {
		return out, self
	}
	if a.Key == domain.LadoSelfWatchLogKey && v.Kind() == slog.KindBool && v.Bool() {
		return out, true
	}
	return append(out, tapAttr{key: a.Key, full: prefix + a.Key, value: v}), self
}

// tapEvent is the event a record makes, if any: false for a record below
// WARN that is not a 5xx 'http request', and for a record carrying the self
// mark.
func (h *tapHandler) tapEvent(r slog.Record) (domain.LadoSelfEvent, bool) {
	isHTTP := r.Level < slog.LevelWarn
	if isHTTP && (r.Message != tapHTTPMessage || r.Level < slog.LevelInfo) {
		return domain.LadoSelfEvent{}, false
	}
	attrs := slices.Clip(h.attrs)
	self := false
	r.Attrs(func(a slog.Attr) bool {
		attrs, self = tapFlatten(attrs, h.prefix, a, self)
		return !self
	})
	if self {
		return domain.LadoSelfEvent{}, false
	}
	at := r.Time
	if at.IsZero() {
		at = time.Now()
	}
	ev := domain.LadoSelfEvent{
		Source: domain.LadoSelfSourceDaemonLog,
		Level:  domain.LadoSelfLevelWarn,
		At:     at.UTC(),
	}
	var method, path string
	status := 0
	for _, a := range attrs {
		switch a.key {
		case "project", "projectId", "project_id":
			ev.ProjectID = domain.ProjectID(a.value.String())
		case "session", "sessionId", "session_id":
			ev.SessionID = domain.SessionID(a.value.String())
		case "task", "taskId", "task_id":
			ev.TaskID = domain.LadoTaskID(a.value.String())
		case "status":
			status = tapInt(a.value)
		case "method":
			method = a.value.String()
		case "path":
			path = a.value.String()
		}
	}
	fn, file := tapSource(r.PC)
	if isHTTP {
		if status < 500 {
			return domain.LadoSelfEvent{}, false
		}
		ev.Level = domain.LadoSelfLevelError
		ev.Kind = "http 5xx " + method + " " + path
		ev.Location = tapHTTPLocation
	} else {
		if r.Level >= slog.LevelError {
			ev.Level = domain.LadoSelfLevelError
		}
		ev.Kind = r.Message
		ev.Location = fn
	}
	ev.Detail = tapDetail(r, attrs, file)
	return ev, true
}

// tapInt reads an integer attribute value, such as an HTTP status; 0 when
// it is not one.
func tapInt(v slog.Value) int {
	switch v.Kind() {
	case slog.KindInt64:
		return int(v.Int64())
	case slog.KindUint64:
		if u := v.Uint64(); u <= math.MaxInt32 {
			return int(u)
		}
		return 0
	default:
		n, err := strconv.Atoi(strings.TrimSpace(v.String()))
		if err != nil {
			return 0
		}
		return n
	}
}

// tapSource is the function a record was logged from, without its module
// path ("ladoqueue.(*Dispatcher).tick"), and its file as "dir/file.go:line";
// both empty when the record has no PC.
func tapSource(pc uintptr) (fn, file string) {
	if pc == 0 {
		return "", ""
	}
	frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	fn = frame.Function
	if i := strings.LastIndex(fn, "/"); i >= 0 {
		fn = fn[i+1:]
	}
	if frame.File != "" {
		file = filepath.Base(filepath.Dir(frame.File)) + "/" + filepath.Base(frame.File) + ":" + strconv.Itoa(frame.Line)
	}
	return fn, file
}

// tapDetail is a record's evidence line: its level, message, where it was
// logged and its attributes, cut to domain.LadoSelfEventDetailMaxBytes. The
// place comes before the attributes so long ones do not cut it.
func tapDetail(r slog.Record, attrs []tapAttr, file string) string {
	var b strings.Builder
	b.WriteString(r.Level.String())
	b.WriteByte(' ')
	b.WriteString(r.Message)
	if file != "" {
		b.WriteString(" at ")
		b.WriteString(file)
	}
	for _, a := range attrs {
		if b.Len() > domain.LadoSelfEventDetailMaxBytes {
			break
		}
		b.WriteByte(' ')
		b.WriteString(a.full)
		b.WriteByte('=')
		b.WriteString(strconv.Quote(a.value.String()))
	}
	return tapClip(b.String(), domain.LadoSelfEventDetailMaxBytes)
}

// tapClip cuts s to at most limit bytes on a rune boundary.
func tapClip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}

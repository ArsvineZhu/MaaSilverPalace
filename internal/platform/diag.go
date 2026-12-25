package platform

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
)

type DiagRecord struct {
	TS        string         `json:"ts"`
	ElapsedMs int64          `json:"elapsed_ms"`
	TraceID   string         `json:"trace_id"`
	SpanID    string         `json:"span_id"`
	Layer     string         `json:"layer"`
	Event     string         `json:"event"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// DiagStream writes size-rotated structured JSONL telemetry under <UserDataDir>/debug/diag.jsonl.
type DiagStream struct {
	mu          sync.Mutex
	path        string
	maxBytes    int64
	backupCount int
	startedAt   time.Time
	traceID     string
	file        *os.File
	written     int64
}

func NewDiagStream(userDataDir string, cfg config.DiagConfig) (*DiagStream, error) {
	logPath := filepath.Join(userDataDir, "debug", "diag.jsonl")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, fmt.Errorf("mkdir diag dir: %w", err)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open diag stream %s: %w", logPath, err)
	}
	var size int64
	if st, statErr := f.Stat(); statErr == nil {
		size = st.Size()
	}
	return &DiagStream{
		path:        logPath,
		maxBytes:    max(cfg.MaxStreamBytes, 65536),
		backupCount: max(cfg.BackupCount, 1),
		startedAt:   time.Now(),
		traceID:     randomHexID(8),
		file:        f,
		written:     size,
	}, nil
}

// NewMemoryDiagStream returns a discard-safe DiagStream when file logging is disabled in unit tests.
func NewNopDiagStream() *DiagStream {
	return &DiagStream{
		startedAt: time.Now(),
		traceID:   "nop",
	}
}

func (d *DiagStream) Path() string {
	if d == nil {
		return ""
	}
	return d.path
}

func (d *DiagStream) Emit(layer, event string, fields map[string]any) {
	if d == nil {
		return
	}
	rec := DiagRecord{
		TS:        time.Now().UTC().Format(time.RFC3339Nano),
		ElapsedMs: time.Since(d.startedAt).Milliseconds(),
		TraceID:   d.traceID,
		SpanID:    randomHexID(4),
		Layer:     layer,
		Event:     event,
		Fields:    fields,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	line = append(line, '\n')

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file == nil {
		return
	}
	if d.written+int64(len(line)) > d.maxBytes {
		d.rotateLocked()
	}
	if d.file != nil {
		n, _ := d.file.Write(line)
		d.written += int64(n)
	}
}

func (d *DiagStream) RecordPanic(layer string, recovered any) {
	buf := make([]byte, 64*1024)
	n := runtime.Stack(buf, true)
	d.Emit(layer, "panic_recovered", map[string]any{
		"panic": fmt.Sprint(recovered),
		"stack": string(buf[:n]),
	})
	d.Sync()
}

func (d *DiagStream) Sync() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file != nil {
		_ = d.file.Sync()
	}
}

func (d *DiagStream) Close() error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file == nil {
		return nil
	}
	err := d.file.Close()
	d.file = nil
	return err
}

func (d *DiagStream) rotateLocked() {
	if d.file != nil {
		_ = d.file.Close()
		d.file = nil
	}
	for i := d.backupCount - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", d.path, i)
		dst := fmt.Sprintf("%s.%d", d.path, i+1)
		_ = os.Rename(src, dst)
	}
	_ = os.Rename(d.path, d.path+".1")
	f, err := os.OpenFile(d.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err == nil {
		d.file = f
		d.written = 0
	}
}

func randomHexID(numBytes int) string {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "00000000"
	}
	return hex.EncodeToString(b)
}

// PerfSpan 记录轻量级阶段耗时遥测，并以 layer="perf" 事件写入 diag.jsonl。
type PerfSpan struct {
	diag           *DiagStream
	phase          string
	started        time.Time
	frameCaptureMs float64
	ocrCalls       int
}

func StartPerfSpan(diag *DiagStream, phase string) *PerfSpan {
	if diag == nil || phase == "" {
		return nil
	}
	return &PerfSpan{
		diag:    diag,
		phase:   phase,
		started: time.Now(),
	}
}

func (d *DiagStream) StartPerfSpan(phase string) *PerfSpan {
	return StartPerfSpan(d, phase)
}

func (s *PerfSpan) AddCapture(d time.Duration) {
	if s == nil {
		return
	}
	s.frameCaptureMs += float64(d.Microseconds()) / 1000.0
}

func (s *PerfSpan) AddOCR(n int) {
	if s == nil || n <= 0 {
		return
	}
	s.ocrCalls += n
}

func (s *PerfSpan) End(result string, extra ...map[string]any) {
	if s == nil || s.diag == nil {
		return
	}
	durMs := float64(time.Since(s.started).Microseconds()) / 1000.0
	fields := map[string]any{
		"phase":            s.phase,
		"dur_ms":           durMs,
		"frame_capture_ms": s.frameCaptureMs,
		"ocr_calls":        s.ocrCalls,
		"result":           result,
	}
	for _, m := range extra {
		for k, v := range m {
			fields[k] = v
		}
	}
	s.diag.Emit("perf", s.phase, fields)
}

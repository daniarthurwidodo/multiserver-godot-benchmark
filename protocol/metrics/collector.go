package metrics

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	SourceServer    = "server"
	SourceLoadgen   = "loadgen"
	FlushInterval   = time.Second
	metricsFileMode = 0o644
)

var errBucketIndex = errors.New("histogram bucket index out of range")

// Line is one JSON line of the metrics file. See SPEC.md section 4.
type Line struct {
	TsMs           int64    `json:"ts_ms"`
	IntervalMs     int64    `json:"interval_ms"`
	Source         string   `json:"source"`
	Lang           string   `json:"lang"`
	Scenario       string   `json:"scenario"`
	Transport      string   `json:"transport,omitempty"`
	Step           int64    `json:"step,omitempty"`
	Clients        int64    `json:"clients"`
	PacketsIn      uint64   `json:"packets_in"`
	PacketsOut     uint64   `json:"packets_out"`
	BytesIn        uint64   `json:"bytes_in"`
	BytesOut       uint64   `json:"bytes_out"`
	FanoutIn       uint64   `json:"fanout_in"`
	Desyncs        uint64   `json:"desyncs"`
	Errors         uint64   `json:"errors"`
	Disconnects    uint64   `json:"disconnects"`
	CPUUsec        uint64   `json:"cpu_usec"`
	MemBytes       uint64   `json:"mem_bytes"`
	MemSource      string   `json:"mem_source"`
	HeapBytes      uint64   `json:"heap_bytes"`
	GCCount        uint64   `json:"gc_count"`
	GCPauseMaxUs   uint64   `json:"gc_pause_max_us"`
	GCPauseTotalUs uint64   `json:"gc_pause_total_us"`
	RTTUs          *Summary `json:"rtt_us,omitempty"`
	ProcUs         *Summary `json:"proc_us,omitempty"`
	TickUs         *Summary `json:"tick_us,omitempty"`
}

// Labels name the source of a metrics file.
type Labels struct {
	Source    string
	Lang      string
	Scenario  string
	Transport string
}

// Collector gathers counters and histograms. Every method is safe for concurrent use.
type Collector struct {
	labels      Labels
	step        atomic.Int64
	clients     atomic.Int64
	packetsIn   atomic.Uint64
	packetsOut  atomic.Uint64
	bytesIn     atomic.Uint64
	bytesOut    atomic.Uint64
	fanoutIn    atomic.Uint64
	desyncs     atomic.Uint64
	errors      atomic.Uint64
	disconnects atomic.Uint64
	rtt         Histogram
	proc        Histogram
	tick        Histogram
	sampler     Sampler
	lastFlush   time.Time
}

func NewCollector(labels Labels) *Collector {
	collector := &Collector{labels: labels, lastFlush: time.Now()}
	collector.sampler.useCgroup = labels.Source == SourceServer
	collector.sampler.Sample()
	return collector
}

func (collector *Collector) SetStep(step int64)     { collector.step.Store(step) }
func (collector *Collector) AddClients(delta int64) { collector.clients.Add(delta) }
func (collector *Collector) AddError()              { collector.errors.Add(1) }
func (collector *Collector) AddDisconnect()         { collector.disconnects.Add(1) }
func (collector *Collector) RecordRTT(us int64)     { collector.rtt.Record(us) }
func (collector *Collector) RecordProc(us int64)    { collector.proc.Record(us) }
func (collector *Collector) RecordTick(us int64)    { collector.tick.Record(us) }

func (collector *Collector) AddPacketIn(byteCount int) {
	collector.packetsIn.Add(1)
	collector.bytesIn.Add(uint64(byteCount))
}

// AddFanoutIn counts a room message from another player. It is not a reply to a packet that this source sent.
func (collector *Collector) AddFanoutIn() { collector.fanoutIn.Add(1) }

// AddDesync counts a checksum or result mismatch between two players of a fighting match.
func (collector *Collector) AddDesync() { collector.desyncs.Add(1) }

func (collector *Collector) AddPacketOut(byteCount int) {
	collector.packetsOut.Add(1)
	collector.bytesOut.Add(uint64(byteCount))
}

// Flush returns the values since the previous Flush and resets them.
func (collector *Collector) Flush() Line {
	now := time.Now()
	sample := collector.sampler.Sample()
	line := Line{
		TsMs:           now.UnixMilli(),
		IntervalMs:     now.Sub(collector.lastFlush).Milliseconds(),
		Source:         collector.labels.Source,
		Lang:           collector.labels.Lang,
		Scenario:       collector.labels.Scenario,
		Transport:      collector.labels.Transport,
		Step:           collector.step.Load(),
		Clients:        collector.clients.Load(),
		PacketsIn:      collector.packetsIn.Swap(0),
		PacketsOut:     collector.packetsOut.Swap(0),
		BytesIn:        collector.bytesIn.Swap(0),
		BytesOut:       collector.bytesOut.Swap(0),
		FanoutIn:       collector.fanoutIn.Swap(0),
		Desyncs:        collector.desyncs.Swap(0),
		Errors:         collector.errors.Swap(0),
		Disconnects:    collector.disconnects.Swap(0),
		CPUUsec:        sample.CPUUsec,
		MemBytes:       sample.MemBytes,
		MemSource:      sample.MemSource,
		HeapBytes:      sample.HeapBytes,
		GCCount:        sample.GCCount,
		GCPauseMaxUs:   sample.GCPauseMaxUs,
		GCPauseTotalUs: sample.GCPauseTotalUs,
		RTTUs:          drainIfUsed(&collector.rtt),
		ProcUs:         drainIfUsed(&collector.proc),
		TickUs:         drainIfUsed(&collector.tick),
	}
	collector.lastFlush = now
	return line
}

func drainIfUsed(histogram *Histogram) *Summary {
	summary := histogram.Drain()
	if summary.Total() == 0 {
		return nil
	}
	return &summary
}

// Run flushes every FlushInterval until ctx ends, then flushes once more.
// It writes each line to writer (if not nil) and passes it to onLine (if not nil).
func (collector *Collector) Run(ctx context.Context, writer *LineWriter, onLine func(Line)) {
	ticker := time.NewTicker(FlushInterval)
	defer ticker.Stop()
	for {
		stopped := false
		select {
		case <-ctx.Done():
			stopped = true
		case <-ticker.C:
		}
		line := collector.Flush()
		if writer != nil {
			if err := writer.Write(line); err != nil {
				slog.Error("write metrics line failed", "error", err)
			}
		}
		if onLine != nil {
			onLine(line)
		}
		if stopped {
			return
		}
	}
}

// LineWriter appends JSON lines to a file.
type LineWriter struct {
	mutex sync.Mutex
	file  *os.File
	out   *bufio.Writer
}

func NewLineWriter(path string) (*LineWriter, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, metricsFileMode)
	if err != nil {
		return nil, err
	}
	return &LineWriter{file: file, out: bufio.NewWriter(file)}, nil
}

func (writer *LineWriter) Write(line Line) error {
	encoded, err := json.Marshal(line)
	if err != nil {
		return err
	}
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if _, err := writer.out.Write(append(encoded, '\n')); err != nil {
		return err
	}
	return writer.out.Flush()
}

func (writer *LineWriter) Close() error {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if err := writer.out.Flush(); err != nil {
		return err
	}
	return writer.file.Close()
}

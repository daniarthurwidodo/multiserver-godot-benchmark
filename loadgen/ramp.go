package loadgen

import (
	"context"
	"log/slog"
	"runtime"
	"sync"
	"time"

	"mpbench/loadgen/report"
	"mpbench/loadgen/scenario"
	"mpbench/protocol/metrics"
)

// flushGrace lets the last line of a step reach the recorder before the runner judges the step.
const flushGrace = metrics.FlushInterval + 200*time.Millisecond

type lineRecorder struct {
	mutex sync.Mutex
	lines []metrics.Line
}

func (recorder *lineRecorder) add(line metrics.Line) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.lines = append(recorder.lines, line)
}

func (recorder *lineRecorder) snapshot() []metrics.Line {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]metrics.Line(nil), recorder.lines...)
}

// RampOptions are the outputs of a ramp.
type RampOptions struct {
	// Writer gets one metrics line each second. It may be nil.
	Writer *metrics.LineWriter
	// OnStep runs when a step starts. clients is the target number of clients of the step. It may be nil.
	OnStep func(step int64, clients int)
	// OnLine runs for every metrics line, after the ramp has stored it. It may be nil.
	OnLine func(line metrics.Line)
}

// RunRamp adds clients step by step until a limit fails or max_clients is reached.
// It writes one metrics line each second to options.Writer.
func RunRamp(ctx context.Context, config scenario.Config, options RampOptions) error {
	collector := metrics.NewCollector(metrics.Labels{
		Source: metrics.SourceLoadgen, Lang: config.Lang, Scenario: config.Scenario, Transport: config.Transport,
	})
	recorder := &lineRecorder{}
	collectCtx, stopCollect := context.WithCancel(context.Background())
	var collecting sync.WaitGroup
	collecting.Go(func() {
		collector.Run(collectCtx, options.Writer, func(line metrics.Line) {
			recorder.add(line)
			if options.OnLine != nil {
				options.OnLine(line)
			}
		})
	})

	runner := &ramp{
		config: config, swarm: NewSwarm(ctx, config, collector), collector: collector, recorder: recorder, onStep: options.OnStep,
	}
	err := runner.run(ctx)
	// Flush the last line before the bots stop: closing the links would count false disconnects.
	stopCollect()
	collecting.Wait()
	runner.swarm.Stop()
	return err
}

type ramp struct {
	config    scenario.Config
	swarm     *Swarm
	collector *metrics.Collector
	recorder  *lineRecorder
	onStep    func(step int64, clients int)
}

// beginStep starts a step: it sets the step of the metrics, adds the new bots and tells the observer.
func (runner *ramp) beginStep(step int64, clients, added int) {
	runner.collector.SetStep(step)
	runner.swarm.Add(added)
	if runner.onStep != nil {
		runner.onStep(step, clients)
	}
}

func (runner *ramp) run(ctx context.Context) error {
	config := runner.config
	clients := config.Load.StartClients
	runner.beginStep(1, clients, clients)
	for step := int64(1); ; step++ {
		stepTime := time.Duration(config.Load.StepSeconds)*time.Second + flushGrace
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(stepTime):
		}
		summary := runner.judge(step)
		slog.Info("step done", "step", step, "clients", summary.Clients, "p99_us", summary.RTTP99Us,
			"loss", summary.LossRate, "passed", summary.Passed, "reasons", summary.Reasons)
		if !summary.Passed || clients >= config.Load.MaxClients {
			return nil
		}
		next := min(config.Load.StepClients, config.Load.MaxClients-clients)
		clients += next
		runner.beginStep(step+1, clients, next)
	}
}

// judge uses the load generator lines only: the ramp runs while the server writes
// its own file, so it has no server lines. The report adds the server data later.
func (runner *ramp) judge(step int64) report.StepSummary {
	data := report.RunData{Load: runner.recorder.snapshot(), CPUCount: runtime.NumCPU()}
	return report.JudgeStep(runner.config, data, step)
}

package loadgen

import (
	"context"
	"sync"
	"time"

	"mpbench/loadgen/scenario"
	"mpbench/protocol"
	"mpbench/protocol/metrics"
)

// Swarm is a growing group of bots that share one collector.
type Swarm struct {
	config  scenario.Config
	metrics *metrics.Collector
	ctx     context.Context
	cancel  context.CancelFunc
	bots    sync.WaitGroup
	started int
	// joinLock makes the two joins of a fighting pair follow each other.
	joinLock sync.Mutex
}

func NewSwarm(ctx context.Context, config scenario.Config, collector *metrics.Collector) *Swarm {
	swarmCtx, cancel := context.WithCancel(ctx)
	return &Swarm{config: config, metrics: collector, ctx: swarmCtx, cancel: cancel}
}

// Add starts count more bots. Bot number N uses target N mod the number of targets.
func (swarm *Swarm) Add(count int) {
	scenarioID, _ := protocol.ParseScenario(swarm.config.Scenario)
	if scenarioID == protocol.ScenarioFighting {
		swarm.addPairs(count / protocol.FightingPlayers)
		return
	}
	for range count {
		settings := botConfig{
			transport:    swarm.config.Transport,
			target:       swarm.config.Targets[swarm.started%len(swarm.config.Targets)],
			interval:     time.Second / time.Duration(swarm.config.Load.MsgPerSec),
			payloadBytes: swarm.config.Load.PayloadBytes,
			scenarioID:   scenarioID,
		}
		newcomer := newBot(settings, swarm.metrics, swarm.started)
		swarm.started++
		swarm.bots.Go(func() { newcomer.run(swarm.ctx) })
	}
}

// addPairs starts count pairs of fighting bots. A pair uses the target of its number.
// The clients of a fighting scenario are players: the scenario file allows an even number only.
func (swarm *Swarm) addPairs(count int) {
	for range count {
		settings := botConfig{
			transport:  swarm.config.Transport,
			target:     swarm.config.Targets[swarm.started/protocol.FightingPlayers%len(swarm.config.Targets)],
			scenarioID: protocol.ScenarioFighting,
		}
		pair := newPairRunner(settings, swarm.metrics, &swarm.joinLock)
		swarm.started += protocol.FightingPlayers
		swarm.bots.Go(func() { pair.run(swarm.ctx) })
	}
}

// Stop ends all bots and waits for them.
func (swarm *Swarm) Stop() {
	swarm.cancel()
	swarm.bots.Wait()
}

import { BenchmarkCostTable } from "../components/BenchmarkCostTable";
import { ProviderEgressTable } from "../components/ProviderEgressTable";
import { PlayerCostChart } from "../components/PlayerCostChart";
import { PlayerCostTable } from "../components/PlayerCostTable";
import { ProviderTable } from "../components/ProviderTable";
import type { PricesFile, Run } from "../data/types";
import { useCostModel } from "../hooks/useViewModels";
import { BANDWIDTH_NOTE, COST_DISCLAIMER, COST_SCENARIO, COST_TRANSPORT, COST_VCPU, SCENARIO_LABELS, TRANSPORT_LABELS } from "../logic/constants";

export function CostView({ runs, prices }: { runs: Run[]; prices: PricesFile }) {
  const model = useCostModel(runs, prices);
  const basis = `${SCENARIO_LABELS[COST_SCENARIO]}, ${TRANSPORT_LABELS[COST_TRANSPORT]}, ${COST_VCPU} vCPU`;

  return (
    <section aria-labelledby="cost-title">
      <h2 id="cost-title">Cost</h2>
      <p className="notice" role="note">
        {COST_DISCLAIMER} Prices updated {prices.updated_at}. They come from third-party lists, not from a quote.
      </p>
      <ProviderTable prices={prices} />
      <ProviderEgressTable prices={prices} />
      <h3>Hosting 1,000 players</h3>
      <p>
        Basis: {basis}. Every language runs this scenario, so the cost is comparable. Capacity is the best valid run of
        each language. Invalid, dirty and development runs are not used. A language or provider without data shows n/a.
        A provider with a hardware label uses only runs of that hardware.{" "}
        {model.hasGenericHardware && "A provider without a label uses any valid run: its numbers are not hardware-specific."}
      </p>
      <p className="notice" role="note">{BANDWIDTH_NOTE}</p>
      <PlayerCostChart rows={model.rows} prices={prices} />
      <PlayerCostTable rows={model.rows} prices={prices} />
      <h3>Cost of the benchmark</h3>
      <BenchmarkCostTable rows={model.benchmarkRows} prices={prices} />
    </section>
  );
}

import { PROCESS_MEMORY_NOTE } from "../logic/constants";
import type { RunMemory } from "../logic/memory";
import { formatKibOrNa, formatMibOrNa, withUnit } from "../logic/units";

export function RunMemoryBlock({ memory }: { memory: RunMemory }) {
  const peakLabel = memory.capacityClients === null ? "Peak memory at the capacity step" : `Peak memory at capacity (${memory.capacityClients} clients)`;
  return (
    <section className="memory-block" aria-labelledby="memory-title">
      <h3 id="memory-title">Memory (RAM)</h3>
      <dl>
        <dt>Idle memory</dt>
        <dd>{withUnit(formatMibOrNa(memory.idleBytes), "MiB")}</dd>
        <dt>{peakLabel}</dt>
        <dd>{withUnit(formatMibOrNa(memory.peakBytes), "MiB")}</dd>
        <dt>Memory per client</dt>
        <dd>{withUnit(formatKibOrNa(memory.perClientBytes), "KiB")}</dd>
      </dl>
      {memory.isProcessSource && <p className="notice">{PROCESS_MEMORY_NOTE}</p>}
    </section>
  );
}

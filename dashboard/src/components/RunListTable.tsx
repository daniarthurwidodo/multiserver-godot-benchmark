import type { Run } from "../data/types";
import { SCENARIO_LABELS, TRANSPORT_LABELS } from "../logic/constants";
import { languageLabel, vcpuLabel } from "../logic/language";
import { runHref } from "../logic/route";
import { formatInteger } from "../logic/units";
import { RunBadges } from "./Badges";

interface RunListTableProps {
  caption: string;
  runs: Run[];
}

export function RunListTable({ caption, runs }: RunListTableProps) {
  return (
    <div className="table-scroll">
      <table>
        <caption>{caption}</caption>
        <thead>
          <tr>
            <th scope="col">Run</th>
            <th scope="col">Language</th>
            <th scope="col">Scenario</th>
            <th scope="col">Transport</th>
            <th scope="col">CPU size</th>
            <th scope="col" className="num">Capacity (clients)</th>
            <th scope="col">Status</th>
          </tr>
        </thead>
        <tbody>
          {runs.map((run) => (
            <tr key={run.run_name}>
              <th scope="row">
                <a href={runHref(run.run_name)}>{run.run_name}</a>
              </th>
              <td>{languageLabel(run.lang)}</td>
              <td>{SCENARIO_LABELS[run.scenario]}</td>
              <td>{TRANSPORT_LABELS[run.transport]}</td>
              <td>{vcpuLabel(run.vcpu)}</td>
              <td className="num">{formatInteger(run.capacity_clients)}</td>
              <td>
                <RunBadges run={run} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

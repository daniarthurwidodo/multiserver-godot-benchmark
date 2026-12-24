import { formatBuildTime, type BuildRow } from "../logic/builds";
import { languageColor, languageLabel } from "../logic/language";
import { formatMib } from "../logic/units";
import { ReasonBadges } from "./Badges";

const NO_BUILD_TEXT = "no build recorded";
const BUILD_COLUMN_COUNT = 5;

function BuildRowView({ row }: { row: BuildRow }) {
  const { latest } = row;
  return (
    <tr>
      <th scope="row">
        <span className="swatch" style={{ backgroundColor: languageColor(row.lang) }} aria-hidden="true" />
        {languageLabel(row.lang)}
      </th>
      {latest === null ? (
        <td colSpan={BUILD_COLUMN_COUNT}>{NO_BUILD_TEXT}</td>
      ) : (
        <>
          <td className="num">{formatBuildTime(latest.build_seconds)}</td>
          <td className="num">{formatMib(latest.image_bytes)}</td>
          <td>{latest.built_at}</td>
          <td>
            {row.flags.length === 0 ? (
              "none"
            ) : (
              <span className="badge-list">
                <ReasonBadges reasons={row.flags} />
              </span>
            )}
          </td>
          <td className="num">{row.buildCount}</td>
        </>
      )}
    </tr>
  );
}

export function BuildTable({ rows }: { rows: BuildRow[] }) {
  return (
    <div className="table-scroll">
      <table>
        <caption>Builds (latest build of each language, all scenarios)</caption>
        <thead>
          <tr>
            <th scope="col">Language</th>
            <th scope="col" className="num">Build time (m:ss)</th>
            <th scope="col" className="num">Image size (MiB)</th>
            <th scope="col">Built at</th>
            <th scope="col">Flags</th>
            <th scope="col" className="num">Builds</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <BuildRowView key={row.lang} row={row} />
          ))}
        </tbody>
      </table>
    </div>
  );
}

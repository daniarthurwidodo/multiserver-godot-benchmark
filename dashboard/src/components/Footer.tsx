import type { RunsFile } from "../data/types";
import { SAMPLE_BANNER_TEXT } from "../logic/constants";

export function Footer({ file }: { file: RunsFile | null }) {
  if (file === null) return <footer />;
  return (
    <footer>
      Data generated at {file.generated_at}. {file.runs.length} runs.
      {file.sample ? ` ${SAMPLE_BANNER_TEXT}.` : ""}
    </footer>
  );
}

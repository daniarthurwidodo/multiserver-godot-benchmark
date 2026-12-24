export function RunCostLine({ text }: { text: string | null }) {
  if (text === null) return null;
  return <p className="run-cost">{text}</p>;
}

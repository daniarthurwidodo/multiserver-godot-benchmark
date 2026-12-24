import { COMPARE_HREF, COST_HREF, OVERVIEW_HREF, type Route } from "../logic/route";

export function Nav({ route, showCost }: { route: Route; showCost: boolean }) {
  return (
    <nav aria-label="Main">
      <a href={OVERVIEW_HREF} aria-current={route.name === "overview" ? "page" : undefined}>
        Overview
      </a>
      <a href={COMPARE_HREF} aria-current={route.name === "compare" ? "page" : undefined}>
        Compare
      </a>
      {showCost && (
        <a href={COST_HREF} aria-current={route.name === "cost" ? "page" : undefined}>
          Cost
        </a>
      )}
    </nav>
  );
}

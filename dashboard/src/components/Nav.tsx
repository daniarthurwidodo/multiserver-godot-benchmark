import { COMPARE_HREF, OVERVIEW_HREF, type Route } from "../logic/route";

export function Nav({ route }: { route: Route }) {
  return (
    <nav aria-label="Main">
      <a href={OVERVIEW_HREF} aria-current={route.name === "overview" ? "page" : undefined}>
        Overview
      </a>
      <a href={COMPARE_HREF} aria-current={route.name === "compare" ? "page" : undefined}>
        Compare
      </a>
    </nav>
  );
}

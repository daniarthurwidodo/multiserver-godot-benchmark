import { useEffect, useState } from "react";
import { fetchPrices } from "../data/fetchPrices";
import type { PricesFile } from "../data/types";

export type PricesState =
  | { status: "loading" }
  | { status: "missing" }
  | { status: "error"; message: string }
  | { status: "ready"; prices: PricesFile };

export function usePrices(): PricesState {
  const [state, setState] = useState<PricesState>({ status: "loading" });

  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      try {
        const prices = await fetchPrices(controller.signal);
        setState(prices === null ? { status: "missing" } : { status: "ready", prices });
      } catch (error) {
        if (controller.signal.aborted) return;
        setState({ status: "error", message: error instanceof Error ? error.message : String(error) });
      }
    }
    void load();
    return () => controller.abort();
  }, []);

  return state;
}

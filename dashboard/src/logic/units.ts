import {
  AXIS_INTEGER_FROM,
  BYTES_PER_KIB,
  BYTES_PER_MIB,
  CPU_DECIMALS,
  KIB_DECIMALS,
  MONEY_DECIMALS,
  NOT_AVAILABLE_TEXT,
  MIB_DECIMALS,
  MICROSECONDS_PER_MILLISECOND,
  MS_DECIMALS,
  PERCENT_DECIMALS,
  PERCENT_FACTOR,
} from "./constants";

export const usToMs = (microseconds: number): number => microseconds / MICROSECONDS_PER_MILLISECOND;
export const bytesToMib = (bytes: number): number => bytes / BYTES_PER_MIB;
export const bytesToKib = (bytes: number): number => bytes / BYTES_PER_KIB;
export const fractionToPercent = (fraction: number): number => fraction * PERCENT_FACTOR;

export const formatMs = (microseconds: number): string => usToMs(microseconds).toFixed(MS_DECIMALS);
export const formatMibValue = (mib: number): string => mib.toFixed(MIB_DECIMALS);
export const formatMib = (bytes: number): string => formatMibValue(bytesToMib(bytes));
export const formatFractionAsPercent = (fraction: number): string =>
  fractionToPercent(fraction).toFixed(PERCENT_DECIMALS);
export const formatPercent = (percent: number): string => percent.toFixed(CPU_DECIMALS);
export const formatInteger = (value: number): string => Math.round(value).toLocaleString("en-US");

// Short axis labels: whole numbers for large values, 2 decimals for small ones.
export const formatAxisValue = (value: number): string =>
  Math.abs(value) >= AXIS_INTEGER_FROM ? formatInteger(value) : value.toFixed(MS_DECIMALS);

// A memory value of 0 or a missing value means "unknown", never "zero memory".
export const isKnownBytes = (bytes: number | undefined | null): bytes is number =>
  typeof bytes === "number" && Number.isFinite(bytes) && bytes > 0;

export const formatMibOrNa = (bytes: number | undefined | null): string =>
  isKnownBytes(bytes) ? formatMib(bytes) : NOT_AVAILABLE_TEXT;

export const formatKibOrNa = (bytes: number | undefined | null): string =>
  isKnownBytes(bytes) ? bytesToKib(bytes).toFixed(KIB_DECIMALS) : NOT_AVAILABLE_TEXT;

export const withUnit = (text: string, unit: string): string => (text === NOT_AVAILABLE_TEXT ? text : `${text} ${unit}`);

interface MoneyOptions {
  currency: string;
  decimals?: number;
}

// Null means "price not set": show n/a, never 0.
export function formatMoney(amount: number | null, { currency, decimals = MONEY_DECIMALS }: MoneyOptions): string {
  if (amount === null || !Number.isFinite(amount)) return NOT_AVAILABLE_TEXT;
  return amount.toLocaleString("en-US", { style: "currency", currency, minimumFractionDigits: decimals, maximumFractionDigits: decimals });
}

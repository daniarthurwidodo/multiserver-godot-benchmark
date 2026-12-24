import {
  AXIS_INTEGER_FROM,
  BYTES_PER_MIB,
  CPU_DECIMALS,
  MIB_DECIMALS,
  MICROSECONDS_PER_MILLISECOND,
  MS_DECIMALS,
  PERCENT_DECIMALS,
  PERCENT_FACTOR,
} from "./constants";

export const usToMs = (microseconds: number): number => microseconds / MICROSECONDS_PER_MILLISECOND;
export const bytesToMib = (bytes: number): number => bytes / BYTES_PER_MIB;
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

import { FALLBACK_LANGUAGE_COLOR, LANGUAGE_COLORS, LANGUAGE_LABELS, UNKNOWN_VCPU_LABEL } from "./constants";

export const languageLabel = (lang: string): string => LANGUAGE_LABELS[lang] ?? lang;
export const languageColor = (lang: string): string => LANGUAGE_COLORS[lang] ?? FALLBACK_LANGUAGE_COLOR;
export const vcpuLabel = (vcpu: number): string => (vcpu > 0 ? `${vcpu} vCPU` : UNKNOWN_VCPU_LABEL);

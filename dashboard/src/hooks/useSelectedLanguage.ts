import { useState } from "react";

export interface SelectedLanguageState {
  requestedLang: string | null;
  setRequestedLang: (lang: string) => void;
}

export function useSelectedLanguage(): SelectedLanguageState {
  const [requestedLang, setRequestedLang] = useState<string | null>(null);
  return { requestedLang, setRequestedLang };
}

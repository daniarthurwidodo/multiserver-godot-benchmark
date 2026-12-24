import { useState } from "react";

export interface LogScaleState {
  isLogScale: boolean;
  setLogScale: (isLogScale: boolean) => void;
}

export function useLogScale(): LogScaleState {
  const [isLogScale, setLogScale] = useState(false);
  return { isLogScale, setLogScale };
}

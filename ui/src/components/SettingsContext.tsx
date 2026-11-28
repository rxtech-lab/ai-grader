import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "../api/client";
import type { Settings } from "../api/types";

const Context = createContext<{ settings: Settings | null; setSettings: (s: Settings) => void; refresh: () => void }>({
  settings: null, setSettings: () => {}, refresh: () => {},
});

export function SettingsProvider({ children }: { children: ReactNode }) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const refresh = useCallback(() => {
    api.settings().then(setSettings).catch(() => {});
  }, []);
  useEffect(refresh, [refresh]);
  return <Context.Provider value={{ settings, setSettings, refresh }}>{children}</Context.Provider>;
}

export const useSettings = () => useContext(Context).settings;
export const useSettingsContext = () => useContext(Context);

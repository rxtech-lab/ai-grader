import { useContext } from "react";
import { UsageContext, type UsageContextValue } from "../context/usage-context";

export function useUsageContext(): UsageContextValue {
  const context = useContext(UsageContext);
  if (!context) {
    throw new Error("useUsageContext must be used within a UsageProvider");
  }
  return context;
}

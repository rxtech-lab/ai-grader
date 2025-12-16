import { useContext } from "react";
import { ViewContext, type ViewContextValue } from "../context/view-context";

export function useViewContext(): ViewContextValue {
  const context = useContext(ViewContext);
  if (!context) {
    throw new Error("useViewContext must be used within a ViewProvider");
  }
  return context;
}

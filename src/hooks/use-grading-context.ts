import { useContext } from "react";
import {
  GradingContext,
  type GradingContextValue,
} from "../context/grading-context";

export function useGradingContext(): GradingContextValue {
  const context = useContext(GradingContext);
  if (!context) {
    throw new Error("useGradingContext must be used within a GradingProvider");
  }
  return context;
}

import { useState, type PointerEvent } from "react";
import { Box } from "@mui/material";

/** Pane width persisted in localStorage, clamped to [min, max]. */
export function usePaneWidth(key: string, initial: number, min: number, max: number) {
  const storageKey = `grader.pane.${key}`;
  const clamp = (w: number) => Math.round(Math.max(min, Math.min(max, w)));
  const [width, setWidth] = useState(() => {
    const saved = Number(localStorage.getItem(storageKey));
    return saved ? clamp(saved) : initial;
  });
  const update = (w: number) => {
    const next = clamp(w);
    setWidth(next);
    localStorage.setItem(storageKey, String(next));
  };
  return [width, update, () => update(initial)] as const;
}

/**
 * Thin vertical drag handle placed on a pane's edge. `side` is the edge the handle sits on:
 * "right" grows the pane when dragged right, "left" grows it when dragged left.
 */
export function ResizeHandle({ side, width, onResize, onReset }: {
  side: "left" | "right"; width: number; onResize: (w: number) => void; onReset: () => void;
}) {
  const [dragging, setDragging] = useState(false);
  const start = (e: PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    const x0 = e.clientX;
    const w0 = width;
    const el = e.currentTarget;
    el.setPointerCapture(e.pointerId);
    setDragging(true);
    const move = (ev: globalThis.PointerEvent) => onResize(w0 + (side === "right" ? ev.clientX - x0 : x0 - ev.clientX));
    const up = () => {
      setDragging(false);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
      el.removeEventListener("pointercancel", up);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
    el.addEventListener("pointercancel", up);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
  };
  return (
    <Box role="separator" aria-orientation="vertical" aria-valuenow={width} tabIndex={0} title="Drag to resize · double-click to reset"
      onPointerDown={start} onDoubleClick={onReset}
      onKeyDown={(e) => {
        if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
        e.preventDefault();
        e.stopPropagation();
        const dir = e.key === "ArrowRight" ? 1 : -1;
        onResize(width + (side === "right" ? dir : -dir) * 16);
      }}
      sx={{
        position: "absolute", top: 0, bottom: 0, [side]: -3, width: 6, zIndex: 2, cursor: "col-resize", outline: "none",
        "&::after": { content: '""', position: "absolute", top: 0, bottom: 0, left: 2, width: 2, bgcolor: dragging ? "primary.main" : "transparent", transition: "background-color .15s" },
        "&:hover::after, &:focus-visible::after": { bgcolor: "primary.main" },
      }} />
  );
}

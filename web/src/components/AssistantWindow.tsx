import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type PointerEvent, type ReactNode, type RefObject } from "react";
import { Box, Fab, IconButton, Paper, Portal, Tooltip } from "@mui/material";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import KeyboardArrowDownRounded from "@mui/icons-material/KeyboardArrowDownRounded";
import OpenInFullRounded from "@mui/icons-material/OpenInFullRounded";
import { useLocation, useMatch } from "react-router-dom";
import { api } from "../api/client";
import { AssistantChat } from "./AssistantChat";

const AssistantLauncher = createContext<() => void>(() => {});
export const useOpenAssistant = () => useContext(AssistantLauncher);

const launcherSize = 48;
const windowGap = 8;
const launcherPositionKey = "grader.assistant.launcherPosition";
const windowOffsetKey = "grader.assistant.windowOffset";
const legacyWindowPositionKey = "grader.assistant.windowPosition";
type Position = { x: number; y: number };

function loadPosition(key: string, normalized = true): Position | undefined {
  try {
    const { x, y } = JSON.parse(sessionStorage.getItem(key) || "{}");
    if (Number.isFinite(x) && Number.isFinite(y) && (!normalized || (x >= 0 && x <= 1 && y >= 0 && y <= 1))) return { x, y };
  } catch { /* Use the default position when the saved position is unavailable. */ }
}

function saveGeometry(key: string, value: Position | WindowSize) {
  try {
    sessionStorage.setItem(key, JSON.stringify(value));
  } catch { /* The geometry remains available for this mount. */ }
}

function positionWithin(bounds: DOMRect, { width, height }: WindowSize, left: number, top: number): Position {
  const travelX = Math.max(1, bounds.width - width);
  const travelY = Math.max(1, bounds.height - height);
  return {
    x: Math.min(1, Math.max(0, (left - bounds.left) / travelX)),
    y: Math.min(1, Math.max(0, (top - bounds.top) / travelY)),
  };
}

function positionStyle({ x, y }: Position) {
  return { left: `${x * 100}%`, top: `${y * 100}%`, transform: `translate(${-x * 100}%, ${-y * 100}%)` };
}

function clampWindowPosition(bounds: DOMRect, size: WindowSize, left: number, top: number): Position {
  return {
    x: Math.max(bounds.left, Math.min(left, bounds.right - size.width)),
    y: Math.max(bounds.top, Math.min(top, bounds.bottom - size.height)),
  };
}

function dockedWindowPosition(bounds: DOMRect, button: DOMRect, size: WindowSize): Position {
  const above = button.top - bounds.top - windowGap;
  const below = bounds.bottom - button.bottom - windowGap;
  const left = button.left - bounds.left - windowGap;
  const right = bounds.right - button.right - windowGap;
  if (size.height > above && size.height > below && size.width <= Math.max(left, right)) {
    return { x: left >= right ? button.left - windowGap - size.width : button.right + windowGap, y: button.top };
  }
  const placeAbove = size.height <= above || above >= below;
  return { x: button.right - size.width, y: placeAbove ? button.top - windowGap - size.height : button.bottom + windowGap };
}

function AssistantButton({ launcher, reposition, open, onToggle }: {
  launcher: RefObject<HTMLButtonElement | null>;
  reposition: RefObject<(() => void) | null>;
  open: boolean;
  onToggle: (button: HTMLButtonElement) => void;
}) {
  const [position, setPosition] = useState(() => loadPosition(launcherPositionKey) ?? { x: 1, y: 1 });
  const [preview, setPreview] = useState<Position | null>(null);
  const drag = useRef<{ pointerId: number; startX: number; startY: number; offsetX: number; offsetY: number; moved: boolean } | null>(null);
  const suppressClick = useRef(false);
  const label = open ? "Hide assistant" : "Open assistant";
  const placement = preview ?? position;
  useLayoutEffect(() => { reposition.current?.(); }, [placement, reposition]);

  const dragTo = (event: PointerEvent<HTMLButtonElement>) => {
    const start = drag.current;
    const button = event.currentTarget;
    if (!start || event.pointerId !== start.pointerId || !button.parentElement) return;
    if (!start.moved && Math.hypot(event.clientX - start.startX, event.clientY - start.startY) < 5) return;

    start.moved = true;
    suppressClick.current = true;
    const bounds = button.parentElement.getBoundingClientRect();
    return positionWithin(bounds, button.getBoundingClientRect(), event.clientX - start.offsetX, event.clientY - start.offsetY);
  };

  const clearDrag = (event: PointerEvent<HTMLButtonElement>) => {
    if (event.pointerId !== drag.current?.pointerId) return;
    drag.current = null;
    setPreview(null);
  };

  return (
    <Tooltip title={preview ? "" : `${label} · Drag to move`} placement="left">
      <Fab ref={launcher} size="medium" color="primary" aria-label={label}
        aria-haspopup="dialog" aria-expanded={open} aria-controls={open ? "assistant-window" : undefined}
        onPointerDown={(event) => {
          if (!event.isPrimary || event.button !== 0) return;
          const button = event.currentTarget;
          const { left, top } = button.getBoundingClientRect();
          suppressClick.current = false;
          drag.current = {
            pointerId: event.pointerId, startX: event.clientX, startY: event.clientY,
            offsetX: event.clientX - left, offsetY: event.clientY - top, moved: false,
          };
          button.setPointerCapture(event.pointerId);
        }}
        onPointerMove={(event) => {
          const next = dragTo(event);
          if (next) setPreview(next);
        }}
        onPointerUp={(event) => {
          const next = dragTo(event);
          clearDrag(event);
          if (!next) return;
          setPosition(next);
          saveGeometry(launcherPositionKey, next);
        }}
        onLostPointerCapture={clearDrag}
        onClick={(event) => {
          if (event.detail !== 0 && suppressClick.current) return;
          onToggle(event.currentTarget);
        }}
        style={positionStyle(placement)}
        sx={{ position: "absolute", width: launcherSize, height: launcherSize, pointerEvents: "auto",
          touchAction: "none", userSelect: "none", cursor: preview ? "grabbing" : "grab" }}>
        {open ? <KeyboardArrowDownRounded /> : <AutoAwesomeRounded />}
      </Fab>
    </Tooltip>
  );
}

export function AssistantProvider({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const standalone = useMatch("/assistant");
  const [openPath, setOpenPath] = useState<string | null>(null);
  const open = openPath === pathname;
  const launcher = useRef<HTMLButtonElement>(null);
  const reposition = useRef<(() => void) | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  useEffect(() => { setOpenPath(null); }, [pathname]);

  const show = (from: Element | null = document.activeElement) => {
    opener.current = from instanceof HTMLElement && from !== document.body ? from : launcher.current;
    setOpenPath(pathname);
  };
  const close = () => {
    setOpenPath(null);
    (opener.current?.isConnected ? opener.current : launcher.current)?.focus({ preventScroll: true });
  };
  return (
    <AssistantLauncher.Provider value={() => show()}>
      {children}
      {!standalone && <Portal>
        <Box sx={{ position: "fixed", inset: { xs: 12, sm: 24 }, zIndex: (t) => t.zIndex.modal - 1, pointerEvents: "none" }}>
          {open && <AssistantWindow launcher={launcher} reposition={reposition} onClose={close} />}
          <AssistantButton launcher={launcher} reposition={reposition} open={open} onToggle={(button) => open ? close() : show(button)} />
        </Box>
      </Portal>}
    </AssistantLauncher.Provider>
  );
}

function useAssistantScope() {
  const { search } = useLocation();
  const classesOverview = useMatch("/");
  const classParam = useMatch("/classes/:cid/*")?.params.cid;
  const classId = classParam === undefined ? undefined : Number(classParam);
  const homeworkId = useMatch("/classes/:cid/homeworks/:hid/*")?.params.hid;
  const [workspace, setWorkspace] = useState<Awaited<ReturnType<typeof api.classWorkspace>> | null>(null);
  useEffect(() => {
    if (!classId) return;
    const controller = new AbortController();
    // The route IDs also identify the offering while its display labels load.
    api.classWorkspace(classId, controller.signal).then(setWorkspace).catch(() => {});
    return () => controller.abort();
  }, [classId]);

  if (classId === undefined) {
    return classesOverview
      ? { historyKey: "grader.assistant.classes", scopeLabel: "Classes", context: "Viewing the Classes overview.", placeholder: "Ask about your classes" }
      : { historyKey: "grader.assistant", context: "" };
  }
  const classLabel = workspace?.class.label || (classId === 0 ? "Legacy homework" : `Class ${classId}`);
  const homework = workspace?.homeworks.find(({ homework }) => homework.id === homeworkId)?.homework;
  const scopeLabel = homeworkId ? `${classLabel} · ${homework?.name || homeworkId}` : classLabel;
  const context = JSON.stringify({
    classId, className: workspace?.class.name, courseNumber: workspace?.class.courseNumber, term: workspace?.class.term,
    year: workspace?.class.year, homeworkId, homeworkTitle: homework?.name,
    studentId: homeworkId ? new URLSearchParams(search).get("student") ?? undefined : undefined,
  });
  const historyKey = ["grader.assistant.classes", classId, homeworkId].filter((v) => v !== undefined).join("/");
  return { historyKey, scopeLabel, context, placeholder: homeworkId ? "Ask about this homework" : "Ask about this class" };
}

const sizeKey = "grader.assistant.windowSize";
type WindowSize = { width: number; height: number };
const minimum = { width: 320, height: 300 };

function initialSize(): WindowSize {
  try {
    const saved = JSON.parse(sessionStorage.getItem(sizeKey) || "null");
    if (Number.isFinite(saved?.width) && Number.isFinite(saved?.height)) {
      return { width: Math.max(minimum.width, saved.width), height: Math.max(minimum.height, saved.height) };
    }
  } catch { /* Use the initial window size when a saved preference is unreadable. */ }
  return { width: 440, height: 580 };
}

function applySize(panel: HTMLDivElement, { width, height }: WindowSize) {
  panel.style.width = `${width}px`;
  panel.style.height = `${height}px`;
}

const resizeSteps: Record<string, [number, number]> = {
  ArrowLeft: [16, 0], ArrowRight: [-16, 0], ArrowUp: [0, 16], ArrowDown: [0, -16],
};

function AssistantWindow({ launcher, reposition, onClose }: {
  launcher: RefObject<HTMLButtonElement | null>;
  reposition: RefObject<(() => void) | null>;
  onClose: () => void;
}) {
  const scope = useAssistantScope();
  const panel = useRef<HTMLDivElement>(null);
  const offset = useRef<Position | undefined>(undefined);
  const moveDrag = useRef<{ pointerId: number; x: number; y: number; left: number; top: number; original?: Position } | null>(null);
  const resizeDrag = useRef<(WindowSize & { pointerId: number; x: number; y: number }) | null>(null);
  useLayoutEffect(() => {
    const element = panel.current;
    const boundsElement = element?.parentElement;
    const button = launcher.current;
    if (!element || !boundsElement || !button) return;
    applySize(element, initialSize());
    offset.current = loadPosition(windowOffsetKey, false);
    const previous = offset.current ? undefined : loadPosition(legacyWindowPositionKey);
    if (previous) {
      const bounds = boundsElement.getBoundingClientRect();
      const anchor = button.getBoundingClientRect();
      const size = element.getBoundingClientRect();
      const next = {
        x: bounds.left + (bounds.width - size.width) * previous.x - anchor.left,
        y: bounds.top + (bounds.height - size.height) * previous.y - anchor.top,
      };
      offset.current = next;
      saveGeometry(windowOffsetKey, next);
    }
    const layout = () => {
      const bounds = boundsElement.getBoundingClientRect();
      const anchor = button.getBoundingClientRect();
      const size = element.getBoundingClientRect();
      const preferred = offset.current
        ? { x: anchor.left + offset.current.x, y: anchor.top + offset.current.y }
        : dockedWindowPosition(bounds, anchor, size);
      const next = clampWindowPosition(bounds, size, preferred.x, preferred.y);
      element.style.left = `${next.x - bounds.left}px`;
      element.style.top = `${next.y - bounds.top}px`;
    };
    reposition.current = layout;
    layout();
    const observer = new ResizeObserver(layout);
    observer.observe(boundsElement);
    return () => {
      observer.disconnect();
      reposition.current = null;
    };
  }, [launcher, reposition]);

  const moveWindow = (element: HTMLDivElement, left: number, top: number) => {
    if (!element.parentElement || !launcher.current) return;
    const bounds = element.parentElement.getBoundingClientRect();
    const anchor = launcher.current.getBoundingClientRect();
    const next = clampWindowPosition(bounds, element.getBoundingClientRect(), left, top);
    offset.current = { x: next.x - anchor.left, y: next.y - anchor.top };
    reposition.current?.();
    return offset.current;
  };

  const moveTo = (event: PointerEvent<HTMLDivElement>) => {
    const start = moveDrag.current;
    const element = panel.current;
    if (!start || event.pointerId !== start.pointerId || !element?.parentElement) return;
    const dx = event.clientX - start.x;
    const dy = event.clientY - start.y;
    if (offset.current === start.original && Math.hypot(dx, dy) < 5) return;
    return moveWindow(element, start.left + dx, start.top + dy);
  };

  const moveHandle = {
    title: "Drag to move the assistant window",
    onPointerDown: (event: PointerEvent<HTMLDivElement>) => {
      if (!event.isPrimary || event.button !== 0 || moveDrag.current || resizeDrag.current || !panel.current) return;
      const { left, top } = panel.current.getBoundingClientRect();
      moveDrag.current = { pointerId: event.pointerId, x: event.clientX, y: event.clientY, left, top, original: offset.current };
      event.currentTarget.setPointerCapture(event.pointerId);
    },
    onPointerMove: moveTo,
    onPointerUp: (event: PointerEvent<HTMLDivElement>) => {
      if (event.pointerId !== moveDrag.current?.pointerId) return;
      const next = moveTo(event);
      moveDrag.current = null;
      if (next) saveGeometry(windowOffsetKey, next);
    },
    onLostPointerCapture: (event: PointerEvent<HTMLDivElement>) => {
      const start = moveDrag.current;
      if (!start || event.pointerId !== start.pointerId || !panel.current) return;
      moveDrag.current = null;
      offset.current = start.original;
      reposition.current?.();
    },
  };

  const resize = (width: number, height: number, save: boolean) => {
    const element = panel.current;
    if (!element?.parentElement) return;
    const rect = element.getBoundingClientRect();
    const bounds = element.parentElement.getBoundingClientRect();
    const next = {
      width: Math.min(rect.right - bounds.left, Math.max(minimum.width, width)),
      height: Math.min(rect.bottom - bounds.top, Math.max(minimum.height, height)),
    };
    // Resize the panel directly so dragging does not re-render the conversation.
    applySize(element, next);
    if (offset.current) {
      // Keep the bottom-right corner anchored when resizing from the top-left handle.
      const actual = element.getBoundingClientRect();
      const nextOffset = moveWindow(element, rect.right - actual.width, rect.bottom - actual.height);
      if (save && nextOffset) saveGeometry(windowOffsetKey, nextOffset);
    } else reposition.current?.();
    if (save) saveGeometry(sizeKey, next);
  };
  const resizeTo = (e: PointerEvent<HTMLButtonElement>, save: boolean) => {
    const start = resizeDrag.current;
    if (!start || e.pointerId !== start.pointerId) return;
    resize(start.width + start.x - e.clientX, start.height + start.y - e.clientY, save);
  };
  const resizeHandle = (
    <Tooltip describeChild title="Drag to resize or use the arrow keys">
      <IconButton size="small" aria-label="Resize chat window"
        sx={{ cursor: "nwse-resize", touchAction: "none", width: 32, height: 32, color: "text.secondary" }}
        onPointerDown={(e) => {
          if (!e.isPrimary || e.button !== 0 || resizeDrag.current || moveDrag.current || !panel.current) return;
          const { width, height } = panel.current.getBoundingClientRect();
          resizeDrag.current = { width, height, x: e.clientX, y: e.clientY, pointerId: e.pointerId };
          e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => resizeTo(e, false)}
        onPointerUp={(e) => resizeTo(e, true)}
        onLostPointerCapture={() => { resizeDrag.current = null; }}
        onKeyDown={(e) => {
          const step = resizeSteps[e.key];
          if (!step || moveDrag.current || !panel.current) return;
          e.preventDefault();
          e.stopPropagation();
          const { width, height } = panel.current.getBoundingClientRect();
          resize(width + step[0], height + step[1], true);
        }}>
        <OpenInFullRounded sx={{ fontSize: 18, transform: "scaleX(-1)" }} />
      </IconButton>
    </Tooltip>
  );
  return (
    <Paper ref={panel} id="assistant-window" role="dialog" aria-modal="false" aria-label={scope.scopeLabel ? `Assistant for ${scope.scopeLabel}` : "Assistant"}
      elevation={12} onKeyDown={(e) => {
        if (e.key === "Escape" && e.currentTarget.contains(e.target as Node)) {
          e.stopPropagation();
          onClose();
        }
      }}
      sx={{ position: "absolute", maxWidth: "100%", maxHeight: `calc(100% - ${launcherSize + windowGap}px)`,
        pointerEvents: "auto", display: "flex", overflow: "hidden", border: 1, borderColor: "divider" }}>
      <AssistantChat key={scope.historyKey} {...scope} moveHandle={moveHandle} resizeHandle={resizeHandle} onClose={onClose} />
    </Paper>
  );
}

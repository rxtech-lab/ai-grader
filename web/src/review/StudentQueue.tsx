import { useMemo, useState, type MouseEvent, type KeyboardEvent } from "react";
import {
  Box, Checkbox, Chip, CircularProgress, IconButton, ListItemButton, ListItemIcon, Menu, MenuItem, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography,
} from "@mui/material";
import TerminalRounded from "@mui/icons-material/TerminalRounded";
import { ContainerLogDialog } from "../components/ContainerLogDialog";
import ErrorRounded from "@mui/icons-material/ErrorRounded";
import ScheduleRounded from "@mui/icons-material/ScheduleRounded";
import PlayArrowRounded from "@mui/icons-material/PlayArrowRounded";
import ReplayRounded from "@mui/icons-material/ReplayRounded";
import StopRounded from "@mui/icons-material/StopRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import FactCheckOutlined from "@mui/icons-material/FactCheckOutlined";
import VisibilityOutlined from "@mui/icons-material/VisibilityOutlined";
import PersonOffRounded from "@mui/icons-material/PersonOffRounded";
import { AnimatePresence, motion } from "motion/react";
import type { HomeworkSession, Job } from "../api/types";
import { SearchField, fmt, scoreColor } from "../components/common";
import { scoreOf, viewRow, type RowView } from "./useHomeworkSession";

type RowMenu = { rowId: string } & ({ anchor: HTMLElement } | { position: { left: number; top: number } });

type Filter = "all" | "todo" | "graded" | "issues";

export function StudentQueue({ session, jobs, selected, onSelect, onViewGrades, onViewSubmission, checked, onCheck, onGrade, onCancel }: {
  session: HomeworkSession; jobs: Record<number, Job>; selected: string | null; onSelect: (id: string) => void; onViewGrades: (id: string) => void;
  onViewSubmission: (id: string) => void;
  checked: Set<number>; onCheck: (queue: number, on: boolean) => void; onGrade: (view: RowView) => void; onCancel: (queue: number) => void;
}) {
  const [attempt, setAttempt] = useState<{ id: string; title: string } | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [menu, setMenu] = useState<RowMenu | null>(null);
  const views = useMemo(() => session.rows.map((r) => viewRow(session, jobs, r)), [session, jobs]);
  const shown = views.filter((v) => {
    const q = query.trim().toLowerCase();
    if (q && !`${v.row.name} ${v.row.displayId}`.toLowerCase().includes(q)) return false;
    switch (filter) {
      case "todo": return v.row.queue >= 0 && !v.record?.complete;
      case "graded": return !!v.record?.complete;
      case "issues": return v.job?.status === "error" || (!!v.record && !v.record.complete && v.grades.length > 0);
      default: return true;
    }
  });
  const target = menu && shown.find(({ row }) => row.id === menu.rowId);
  const anchor = menu && "anchor" in menu ? menu.anchor : null;
  const position = menu && "position" in menu ? menu.position : undefined;
  const close = () => setMenu(null);
  return (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }}>
      <Box sx={{ p: 1.5, pb: 1, display: "flex", flexDirection: "column", gap: 1 }}>
        <SearchField value={query} onChange={setQuery} placeholder="Search students" />
        <ToggleButtonGroup size="small" exclusive value={filter} onChange={(_, v) => v && setFilter(v)} fullWidth>
          <ToggleButton value="all">All</ToggleButton>
          <ToggleButton value="todo">To grade</ToggleButton>
          <ToggleButton value="graded">Graded</ToggleButton>
          <ToggleButton value="issues">Issues</ToggleButton>
        </ToggleButtonGroup>
      </Box>
      <Box sx={{ flex: 1, overflow: "auto", px: 1, pb: 1 }}>
        <AnimatePresence initial={false}>
          {shown.map((v) => (
            <motion.div key={v.row.id} layout initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.15 }}>
              <QueueRow session={session} view={v} selected={selected === v.row.id} onSelect={() => onSelect(v.row.id)}
                checked={v.row.queue >= 0 && checked.has(v.row.queue)} onCheck={(on) => onCheck(v.row.queue, on)}
                menuOpen={target?.row.id === v.row.id}
                onLog={id => setAttempt({ id, title: v.row.name })}
                onMenu={(anchor) => setMenu({ rowId: v.row.id, anchor })}
                onContext={(position) => setMenu({ rowId: v.row.id, position })} />
            </motion.div>
          ))}
        </AnimatePresence>
        {shown.length === 0 && <Typography color="text.secondary" sx={{ p: 3, textAlign: "center" }}>No students.</Typography>}
      </Box>
      <ContainerLogDialog attempt={attempt} onClose={() => setAttempt(null)} />
      {target && (
        <Menu anchorEl={anchor} anchorReference={position ? "anchorPosition" : "anchorEl"} anchorPosition={position}
          open onClose={close} slotProps={{ list: { "aria-label": `Actions for ${target.row.name}` } }}>
          {target.row.queue >= 0 && (target.grading || target.job?.status === "queued" ? (
            <MenuItem disabled={target.job?.status === "canceling"} onClick={() => { close(); onCancel(target.row.queue); }}>
              <ListItemIcon><StopRounded fontSize="small" /></ListItemIcon>
              {target.job?.status === "canceling" ? "Canceling grading…" : "Cancel grading"}
            </MenuItem>
          ) : (
            <MenuItem aria-haspopup={target.record?.complete ? "dialog" : undefined}
              onClick={() => { close(); onGrade(target); }}>
              <ListItemIcon>{target.record?.complete ? <ReplayRounded fontSize="small" /> : <PlayArrowRounded fontSize="small" />}</ListItemIcon>
              {target.record?.complete ? "Regrade" : "Grade"}
            </MenuItem>
          ))}
          <MenuItem aria-haspopup="dialog" disabled={target.row.kind === "roster" || target.row.kind === "group"} onClick={() => { close(); onViewSubmission(target.row.id); }}>
            <ListItemIcon><VisibilityOutlined fontSize="small" /></ListItemIcon>View submissions
          </MenuItem>
          <MenuItem onClick={() => { close(); onViewGrades(target.row.id); }}>
            <ListItemIcon><FactCheckOutlined fontSize="small" /></ListItemIcon>View grades
          </MenuItem>
        </Menu>
      )}
    </Box>
  );
}

function QueueRow({ session, view, selected, onSelect, checked, onCheck, menuOpen, onMenu, onContext, onLog }: {
  session: HomeworkSession; view: RowView; selected: boolean; onSelect: () => void;
  checked: boolean; onCheck: (on: boolean) => void; menuOpen: boolean; onLog: (id: string) => void;
  onMenu: (anchor: HTMLElement) => void; onContext: (position: { left: number; top: number }) => void;
}) {
  const hw = session.homework;
  const { final } = scoreOf(session, view.grades);
  const status = view.job?.status;
  const attemptId = view.job?.attemptId;
  const openContext = (e: MouseEvent<HTMLElement>) => {
    e.preventDefault();
    onContext({ left: e.clientX, top: e.clientY });
  };
  const openFromKeyboard = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "ContextMenu" && !(e.shiftKey && e.key === "F10")) return;
    e.preventDefault();
    onMenu(e.currentTarget);
  };
  const progress = view.grading ? Math.round((view.grades.length / Math.max(1, hw.questions.length)) * 100) : 0;
  return (
    <ListItemButton selected={selected} onClick={onSelect} onContextMenu={openContext} onKeyDown={openFromKeyboard}
      sx={{ py: 0.75, pl: 0.5, pr: 0.5, mb: 0.25, gap: 0.5 }}>
      {view.row.queue >= 0 ? (
        <Checkbox size="small" checked={checked} onClick={(e) => e.stopPropagation()} onChange={(e) => onCheck(e.target.checked)} />
      ) : <Box sx={{ width: 38, display: "grid", placeItems: "center", color: "text.disabled" }}>{view.row.kind === "roster" && <PersonOffRounded fontSize="small" />}</Box>}
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
          <Typography sx={{ fontWeight: 600 }} variant="body2" noWrap>{view.row.name}</Typography>
          {view.row.late && <Chip size="small" label="Late" color="warning" variant="outlined" />}
        </Stack>
        <Typography variant="caption" color="text.secondary" noWrap component="div">
          {view.row.kind === "roster" ? "No submission" : view.row.kind === "group" ? "Group hand-in · ungraded" : view.row.displayId || "—"}
        </Typography>
      </Box>
      <Stack direction="row" sx={{ alignItems: "center", minWidth: 56, justifyContent: "flex-end" }}>
        {view.grading ? (
          <Box sx={{ position: "relative", display: "grid", placeItems: "center" }}>
            <CircularProgress size={26} variant={progress ? "determinate" : "indeterminate"} value={progress} />
            {progress > 0 && <Typography sx={{ position: "absolute", fontSize: 9, fontWeight: 700 }}>{view.grades.length}</Typography>}
          </Box>
        ) : status === "queued" ? (
          <Tooltip title="Queued"><ScheduleRounded color="action" fontSize="small" /></Tooltip>
        ) : status === "error" ? (
          <Tooltip title={view.job?.error ?? "Error"}><ErrorRounded color="error" fontSize="small" /></Tooltip>
        ) : view.grades.length > 0 ? (
          <Chip size="small" variant={view.record?.complete ? "filled" : "outlined"} color={scoreColor(final, hw.totalPoints)} label={fmt(final)} sx={{ minWidth: 44 }} />
        ) : null}
      </Stack>
      {attemptId && <Tooltip title="Container log"><IconButton size="small" aria-label={`Container log for ${view.row.name}`} aria-haspopup="dialog"
        onClick={e => { e.stopPropagation(); onLog(attemptId); }}><TerminalRounded fontSize="small" /></IconButton></Tooltip>}
      <IconButton size="small" aria-label={`Actions for ${view.row.name}`} aria-haspopup="menu" aria-expanded={menuOpen}
        onClick={(e) => { e.stopPropagation(); onMenu(e.currentTarget); }}>
        <MoreVertRounded fontSize="small" />
      </IconButton>
    </ListItemButton>
  );
}

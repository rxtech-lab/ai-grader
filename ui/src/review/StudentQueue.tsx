import { useMemo, useState } from "react";
import {
  Box, Checkbox, Chip, CircularProgress, IconButton, ListItemButton, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography,
} from "@mui/material";
import ErrorRounded from "@mui/icons-material/ErrorRounded";
import ScheduleRounded from "@mui/icons-material/ScheduleRounded";
import PlayArrowRounded from "@mui/icons-material/PlayArrowRounded";
import ReplayRounded from "@mui/icons-material/ReplayRounded";
import StopRounded from "@mui/icons-material/StopRounded";
import PersonOffRounded from "@mui/icons-material/PersonOffRounded";
import { AnimatePresence, motion } from "motion/react";
import type { HomeworkSession, Job } from "../api/types";
import { SearchField, fmt, scoreColor } from "../components/common";
import { scoreOf, viewRow, type RowView } from "./useHomeworkSession";

type Filter = "all" | "todo" | "graded" | "issues";

export function StudentQueue({ session, jobs, selected, onSelect, checked, onCheck, onGrade, onCancel }: {
  session: HomeworkSession; jobs: Record<number, Job>; selected: string | null; onSelect: (id: string) => void;
  checked: Set<number>; onCheck: (queue: number, on: boolean) => void; onGrade: (view: RowView) => void; onCancel: (queue: number) => void;
}) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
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
                onGrade={() => onGrade(v)} onCancel={() => onCancel(v.row.queue)} />
            </motion.div>
          ))}
        </AnimatePresence>
        {shown.length === 0 && <Typography color="text.secondary" sx={{ p: 3, textAlign: "center" }}>No students.</Typography>}
      </Box>
    </Box>
  );
}

function QueueRow({ session, view, selected, onSelect, checked, onCheck, onGrade, onCancel }: {
  session: HomeworkSession; view: RowView; selected: boolean; onSelect: () => void;
  checked: boolean; onCheck: (on: boolean) => void; onGrade: () => void; onCancel: () => void;
}) {
  const hw = session.homework;
  const { final } = scoreOf(session, view.grades);
  const status = view.job?.status;
  const gradeAction = view.record?.complete ? "Regrade" : "Grade";
  const progress = view.grading ? Math.round((view.grades.length / Math.max(1, hw.questions.length)) * 100) : 0;
  return (
    <ListItemButton selected={selected} onClick={onSelect} sx={{ py: 0.75, pl: 0.5, pr: 1, mb: 0.25, gap: 0.5,
      "&:hover .row-action, &:focus-within .row-action": { opacity: 1 } }}>
      {view.row.queue >= 0 ? (
        <Checkbox size="small" checked={checked} onClick={(e) => e.stopPropagation()} onChange={(e) => onCheck(e.target.checked)} />
      ) : <Box sx={{ width: 38, display: "grid", placeItems: "center", color: "text.disabled" }}>{view.row.kind === "roster" && <PersonOffRounded fontSize="small" />}</Box>}
      <Box sx={{ flex: 1, minWidth: 0 }}>
        <Typography sx={{ fontWeight: 600 }} variant="body2" noWrap>{view.row.name}</Typography>
        <Typography variant="caption" color="text.secondary" noWrap component="div">
          {view.row.kind === "roster" ? "No submission" : view.row.kind === "group" ? "Group hand-in · ungraded" : view.row.displayId || "—"}
        </Typography>
      </Box>
      {view.row.queue >= 0 && (
        <Box className="row-action" sx={{ opacity: view.grading ? 1 : 0, transition: "opacity .15s" }}>
          {view.grading || status === "queued" ? (
            <Tooltip title="Cancel"><IconButton size="small" onClick={(e) => { e.stopPropagation(); onCancel(); }}><StopRounded fontSize="small" /></IconButton></Tooltip>
          ) : session.prepared ? (
            <Tooltip title={gradeAction}>
              <IconButton size="small" aria-label={`${gradeAction} ${view.row.name}`} aria-haspopup={view.record?.complete ? "dialog" : undefined}
                onClick={(e) => { e.stopPropagation(); onGrade(); }}>
                {view.record?.complete ? <ReplayRounded fontSize="small" /> : <PlayArrowRounded fontSize="small" />}
              </IconButton>
            </Tooltip>
          ) : null}
        </Box>
      )}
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
    </ListItemButton>
  );
}

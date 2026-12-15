import { useEffect, useMemo, useState, type MouseEvent, type KeyboardEvent } from "react";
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
import EditRounded from "@mui/icons-material/EditRounded";
import { EditStudentDialog, useDeleteStudent } from "../components/StudentDialogs";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import FactCheckOutlined from "@mui/icons-material/FactCheckOutlined";
import VisibilityOutlined from "@mui/icons-material/VisibilityOutlined";
import PersonOffRounded from "@mui/icons-material/PersonOffRounded";
import ExpandMoreRounded from "@mui/icons-material/ExpandMoreRounded";
import ChevronRightRounded from "@mui/icons-material/ChevronRightRounded";
import CheckCircleRounded from "@mui/icons-material/CheckCircleRounded";
import { AnimatePresence, motion } from "motion/react";
import { RenameGroupDialog } from "./RenameGroupDialog";
import type { HomeworkSession, Job, Student, SubmissionGroup } from "../api/types";
import { SearchField, fmt, scoreColor } from "../components/common";
import { scoreOf, viewRow, type RowView } from "./useHomeworkSession";
import { reviewQueue, type QueueEntry, type Filter } from "./groups";

type RowMenu = { rowId: string; group?: boolean } & ({ anchor: HTMLElement } | { position: { left: number; top: number } });

export function StudentQueue({ session, jobs, selected, onSelect, onViewGrades, onViewSubmission, checked, onCheck, onGrade, onCancel }: {
  session: HomeworkSession; jobs: Record<number, Job>; selected: string | null; onSelect: (id: string) => void; onViewGrades: (id: string) => void;
  onViewSubmission: (id: string) => void;
  checked: Set<number>; onCheck: (queue: number, on: boolean) => void; onGrade: (view: RowView, groupName?: string) => void; onCancel: (queue: number) => void;
}) {
  const removeStudent = useDeleteStudent(session.class?.id);
  const [rename, setRename] = useState<{ group: SubmissionGroup; generation: number } | null>(null);
  const [editing, setEditing] = useState<Student | null>(null);
  const [attempt, setAttempt] = useState<{ id: string; title: string } | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [menu, setMenu] = useState<RowMenu | null>(null);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const grouped = !!session.homework.groupWork && !!session.groups;
  const shown = useMemo(() => reviewQueue(session, session.rows.map(r => viewRow(session, jobs, r)), query, filter),
    [session, jobs, query, filter]);
  const targetEntry = menu && shown.find(e => e.rows.some(v => v.row.id === menu.rowId));
  const target = targetEntry && targetEntry.rows.find(v => v.row.id === menu!.rowId);
  const targetGroup = menu?.group && targetEntry?.group;
  const gradeTarget = targetGroup ? targetEntry.rows.find(v => v.grades.length) ?? target : target;
  const regrade = gradeTarget && (gradeTarget.record?.complete || (targetGroup && gradeTarget.grades.length > 0));
  const anchor = menu && "anchor" in menu ? menu.anchor : null;
  const position = menu && "position" in menu ? menu.position : undefined;
  const close = () => setMenu(null);
  const containsSelection = (e: QueueEntry) => e.rows.some(v => v.row.id === selected);
  const keyOf = (e: QueueEntry) => e.unassigned ? "unassigned" : e.group?.id ?? e.rows[0].row.id;
  const open = (e: QueueEntry) => e.expandMatch || (expanded[keyOf(e)] ?? containsSelection(e));
  const toggle = (e: QueueEntry) => setExpanded({ ...expanded, [keyOf(e)]: !open(e) });

  // Move through visible members, stopping once per collapsed hand-in.
  useEffect(() => {
    const onKey = (event: globalThis.KeyboardEvent) => {
      if (event.defaultPrevented || (event.target as HTMLElement).closest("input, textarea, [role=dialog], [role=menu]")) return;
      if (!["ArrowDown", "ArrowUp", "j", "k"].includes(event.key)) return;
      const rows = shown.flatMap(e => open(e) ? e.rows : [e.rows.find(v => v.row.id === selected) ?? e.rows[0]]);
      const index = rows.findIndex(v => v.row.id === selected);
      const next = rows[index + (event.key === "ArrowDown" || event.key === "j" ? 1 : -1)];
      if (next) { event.preventDefault(); onSelect(next.row.id); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [shown, selected, expanded, onSelect]);

  const renderRow = (view: RowView, header?: QueueEntry) => {
    const { row } = view;
    const group = header?.group;
    const member = grouped && !group;
    const name = group?.name ?? row.name;
    const menuKey = { rowId: row.id, group: !!group };
    return (
      <QueueRow key={group?.id ?? row.id} session={session} view={view} header={header} member={member}
        expanded={header && open(header)} onToggle={() => header && toggle(header)}
        selected={header ? containsSelection(header) : selected === row.id}
        onSelect={() => {
          if (header && !open(header)) toggle(header);
          if (!header || !containsSelection(header)) onSelect(row.id);
        }}
        checked={row.queue >= 0 && checked.has(row.queue)} onCheck={on => onCheck(row.queue, on)}
        menuOpen={target?.row.id === row.id && !!menu?.group === !!group}
        onLog={id => setAttempt({ id, title: name })}
        onMenu={anchor => setMenu({ ...menuKey, anchor })}
        onContext={position => setMenu({ ...menuKey, position })} />
    );
  };
  return (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%", minHeight: 0 }}>
      <Box sx={{ p: 1.5, pb: 1, display: "flex", flexDirection: "column", gap: 1 }}>
        <SearchField value={query} onChange={setQuery} placeholder={grouped ? "Search groups or members" : "Search students"} />
        <ToggleButtonGroup size="small" exclusive value={filter} onChange={(_, v) => v && setFilter(v)} fullWidth>
          <ToggleButton value="all">All</ToggleButton>
          <ToggleButton value="todo">To grade</ToggleButton>
          <ToggleButton value="graded">Graded</ToggleButton>
          <ToggleButton value="issues">Issues</ToggleButton>
        </ToggleButtonGroup>
      </Box>
      <Box sx={{ flex: 1, overflow: "auto", px: 1, pb: 1 }}>
        <AnimatePresence initial={false}>
          {shown.map(e => (
            <motion.div key={keyOf(e)} layout initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }} transition={{ duration: 0.15 }}>
              {e.unassigned ? (
                <ListItemButton aria-expanded={open(e)} onClick={() => toggle(e)} sx={{ gap: 1, px: 1, mt: 1 }}>
                  {open(e) ? <ExpandMoreRounded fontSize="small" /> : <ChevronRightRounded fontSize="small" />}
                  <Typography variant="subtitle2">Unassigned ({e.rows.length})</Typography>
                </ListItemButton>
              ) : renderRow(e.rows[0], e.group ? e : undefined)}
              {(e.group || e.unassigned) && open(e) && e.rows[0].row.kind !== "group" && (
                <Box role="group" aria-label={e.group?.name ?? "Unassigned"} sx={{ ml: 2.25, pl: 0.75, borderLeft: 1, borderColor: "divider", mb: 1 }}>
                  {e.rows.map(v => renderRow(v))}
                </Box>
              )}
            </motion.div>
          ))}
        </AnimatePresence>
        {shown.length === 0 && <Typography color="text.secondary" sx={{ p: 3, textAlign: "center" }}>{grouped ? "No groups." : "No students."}</Typography>}
      </Box>
      <ContainerLogDialog attempt={attempt} onClose={() => setAttempt(null)} />
      {session.class && <EditStudentDialog classId={session.class.id} student={editing}
        onClose={() => setEditing(null)} onSaved={() => setEditing(null)} />}
      {rename && <RenameGroupDialog homework={session.homework} {...rename} onClose={() => setRename(null)} />}
      {target && (
        <Menu anchorEl={anchor} anchorReference={position ? "anchorPosition" : "anchorEl"} anchorPosition={position}
          open onClose={close} slotProps={{ list: { "aria-label": `Actions for ${targetGroup ? targetGroup.name : target.row.name}` } }}>
          {gradeTarget && (!grouped || targetGroup) && target.row.queue >= 0 && (target.grading || target.job?.status === "queued" ? (
            <MenuItem disabled={target.job?.status === "canceling"} onClick={() => { close(); onCancel(target.row.queue); }}>
              <ListItemIcon><StopRounded fontSize="small" /></ListItemIcon>
              {target.job?.status === "canceling" ? "Canceling…" : target.job?.identifyOnly ? "Cancel identification" : "Cancel grading"}
            </MenuItem>
          ) : (
            <MenuItem aria-haspopup={regrade ? "dialog" : undefined}
              onClick={() => { close(); onGrade(gradeTarget, targetGroup ? targetGroup.name : undefined); }}>
              <ListItemIcon>{regrade ? <ReplayRounded fontSize="small" /> : <PlayArrowRounded fontSize="small" />}</ListItemIcon>
              {regrade ? "Regrade" : "Grade"}{targetGroup && " group"}
            </MenuItem>
          ))}
          {targetGroup && (
            <MenuItem aria-haspopup="dialog" onClick={() => { close(); setRename({ group: targetGroup, generation: session.generation }); }}>
              <ListItemIcon><EditRounded fontSize="small" /></ListItemIcon>Rename group
            </MenuItem>
          )}
          {targetGroup ? (
            <MenuItem onClick={() => { close(); onViewGrades(target.row.id); setExpanded({ ...expanded, [targetGroup.id]: true }); }}>
              <ListItemIcon><VisibilityOutlined fontSize="small" /></ListItemIcon>View shared submission
            </MenuItem>
          ) : [
            session.class && target.row.rosterStudent && (
              <MenuItem key="edit" aria-haspopup="dialog" onClick={() => { close(); setEditing(target.row.rosterStudent!); }}>
                <ListItemIcon><EditRounded fontSize="small" /></ListItemIcon>Edit student
              </MenuItem>
            ),
            <MenuItem key="submissions" aria-haspopup="dialog" disabled={target.row.kind === "roster" || target.row.kind === "group"} onClick={() => { close(); onViewSubmission(target.row.id); }}>
              <ListItemIcon><VisibilityOutlined fontSize="small" /></ListItemIcon>View submissions
            </MenuItem>,
            <MenuItem key="grades" onClick={() => { close(); onViewGrades(target.row.id); }}>
              <ListItemIcon><FactCheckOutlined fontSize="small" /></ListItemIcon>View grades
            </MenuItem>,
            session.class && target.row.rosterStudent && (
              <MenuItem key="remove" aria-haspopup="dialog" sx={{ color: "error.main" }} onClick={() => {
                close();
                void removeStudent(target.row.rosterStudent!);
              }}>
                <ListItemIcon><PersonOffRounded color="error" fontSize="small" /></ListItemIcon>Remove student from class
              </MenuItem>
            ),
          ]}
        </Menu>
      )}
    </Box>
  );
}

function QueueRow({ session, view, header, member, expanded, onToggle, selected, onSelect, checked, onCheck, menuOpen, onMenu, onContext, onLog }: {
  session: HomeworkSession; view: RowView; selected: boolean; onSelect: () => void;
  header?: QueueEntry; member: boolean; expanded?: boolean; onToggle: () => void;
  checked: boolean; onCheck: (on: boolean) => void; menuOpen: boolean; onLog: (id: string) => void;
  onMenu: (anchor: HTMLElement) => void; onContext: (position: { left: number; top: number }) => void;
}) {
  const hw = session.homework;
  const { final } = scoreOf(session, view.grades, view.record?.adjustment);
  const group = header?.group;
  const name = group?.name ?? view.row.name;
  const unresolved = view.row.kind === "group";
  const complete = header?.rows.filter(v => v.record?.complete).length ?? 0;
  const count = header?.rows.length ?? 0;
  const subtitle = group ? unresolved ? "Members pending" : `${count} ${count === 1 ? "member" : "members"} · ${complete}/${count} graded`
    : view.row.kind === "roster" ? (member ? "Unassigned" : "No submission") : unresolved ? "Group hand-in · ungraded" : view.row.displayId || "—";
  const status = !member && view.job?.status;
  const attemptId = !member && view.job?.attemptId;
  const openContext = (e: MouseEvent<HTMLElement>) => {
    e.preventDefault();
    onContext({ left: e.clientX, top: e.clientY });
  };
  const openFromKeyboard = (e: KeyboardEvent<HTMLElement>) => {
    if (e.key !== "ContextMenu" && !(e.shiftKey && e.key === "F10")) return;
    e.preventDefault();
    onMenu(e.currentTarget);
  };
  const progress = !group && view.grading ? Math.round((view.grades.length / Math.max(1, hw.questions.length)) * 100) : 0;
  return (
    <ListItemButton selected={selected && !(group && expanded && !unresolved)} onClick={onSelect} onContextMenu={openContext} onKeyDown={openFromKeyboard}
      sx={{ py: 0.75, pl: member ? 1.25 : 0.5, pr: 0.5, mb: 0.25, gap: 0.5 }}>
      {group && (unresolved ? <Box sx={{ width: 28 }} /> :
        <IconButton size="small" aria-label={`${expanded ? "Collapse" : "Expand"} ${name}`} aria-expanded={expanded}
          onClick={e => { e.stopPropagation(); onToggle(); }}>
          {expanded ? <ExpandMoreRounded fontSize="small" /> : <ChevronRightRounded fontSize="small" />}
        </IconButton>)}
      {!member && (view.row.queue >= 0 ? (
        <Checkbox size="small" sx={group ? { p: 0.5 } : undefined} slotProps={{ input: { "aria-label": `Select ${name}` } }}
          checked={checked} onClick={(e) => e.stopPropagation()} onChange={(e) => onCheck(e.target.checked)} />
      ) : <Box sx={{ width: 38, display: "grid", placeItems: "center", color: "text.disabled" }}>{view.row.kind === "roster" && <PersonOffRounded fontSize="small" />}</Box>)}
      <Box title={group?.file ?? name} sx={{ flex: 1, minWidth: 0 }}>
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
          <Typography sx={{ fontWeight: group ? 700 : 600 }} variant="body2" noWrap>{name}</Typography>
          {view.row.late && !member && <Chip size="small" label="Late" color="warning" variant="outlined" />}
        </Stack>
        <Typography variant="caption" color="text.secondary" noWrap component="div">
          {group && view.job?.identifyOnly && view.grading ? "Identifying members…" : subtitle}
        </Typography>
      </Box>
      <Stack direction="row" sx={{ alignItems: "center", minWidth: group ? 0 : 56, justifyContent: "flex-end" }}>
        {!member && view.grading ? (
          <Box sx={{ position: "relative", display: "grid", placeItems: "center" }}>
            <CircularProgress size={26} variant={progress ? "determinate" : "indeterminate"} value={progress} />
            {progress > 0 && <Typography sx={{ position: "absolute", fontSize: 9, fontWeight: 700 }}>{view.grades.length}</Typography>}
          </Box>
        ) : status === "queued" ? (
          <Tooltip title="Queued"><ScheduleRounded color="action" fontSize="small" /></Tooltip>
        ) : status === "error" ? (
          <Tooltip title={view.job?.error ?? "Error"}><ErrorRounded color="error" fontSize="small" /></Tooltip>
        ) : group ? (
          complete === count && <CheckCircleRounded fontSize="small" color="success" />
        ) : view.grades.length > 0 ? (
          <Chip size="small" variant={view.record?.complete ? "filled" : "outlined"} color={scoreColor(final, hw.totalPoints)} label={fmt(final)} sx={{ minWidth: 44 }} />
        ) : member && view.record ? <Typography color="text.secondary">—</Typography> : null}
      </Stack>
      {attemptId && <Tooltip title="Container log"><IconButton size="small" aria-label={`Container log for ${name}`} aria-haspopup="dialog"
        onClick={e => { e.stopPropagation(); onLog(attemptId); }}><TerminalRounded fontSize="small" /></IconButton></Tooltip>}
      <IconButton size="small" aria-label={`Actions for ${name}`} aria-haspopup="menu" aria-expanded={menuOpen}
        onClick={(e) => { e.stopPropagation(); onMenu(e.currentTarget); }}>
        <MoreVertRounded fontSize="small" />
      </IconButton>
    </ListItemButton>
  );
}

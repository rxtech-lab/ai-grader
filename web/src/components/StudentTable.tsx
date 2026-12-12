import { useMemo, useState } from "react";
import {
  Avatar, Box, IconButton, ListItemIcon, Menu, MenuItem, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography,
} from "@mui/material";
import EditRounded from "@mui/icons-material/EditRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import TimelineRounded from "@mui/icons-material/TimelineRounded";
import type { Student } from "../api/types";
import { SearchField } from "./common";
import { EditStudentDialog, StudentHistoryDialog, useDeleteStudent } from "./StudentDialogs";

const initials = (name: string) => name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0]?.toUpperCase()).join("");

export function StudentTable({ students, classId, onChanged }: { students: Student[]; classId?: number; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<Student | null>(null);
  const [history, setHistory] = useState<Student | null>(null);
  const [menu, setMenu] = useState<{ student: Student; top: number; left: number } | null>(null);
  const remove = useDeleteStudent(classId);
  const removeLabel = classId === undefined ? "Delete student" : "Remove student from class";
  const deleteRow = async (student: Student) => {
    setMenu(null);
    if (await remove(student)) onChanged();
  };
  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return students.filter((s) => !q || [s.name, s.firstName, s.lastName, s.displayId, s.email].join(" ").toLowerCase().includes(q));
  }, [students, query]);
  return (
    <Box>
      <Box sx={{ mb: 2 }}><SearchField value={query} onChange={setQuery} /></Box>
      <TableContainer sx={{ border: 1, borderColor: "divider", borderRadius: 3 }}>
        <Table size="small">
          <TableHead>
            <TableRow>
              <TableCell>Name</TableCell>
              <TableCell>Student ID</TableCell>
              <TableCell>Email</TableCell>
              <TableCell align="right" />
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.map((s, i) => (
              <TableRow key={s.studentId || i} hover sx={{ cursor: "pointer" }} onClick={() => setHistory(s)}
                onContextMenu={(event) => {
                  event.preventDefault();
                  setMenu({ student: s, top: event.clientY, left: event.clientX });
                }}>
                <TableCell>
                  <Box sx={{ display: "flex", alignItems: "center", gap: 1.5 }}>
                    <Avatar sx={{ width: 30, height: 30, fontSize: 13, bgcolor: "primary.main", color: "primary.contrastText" }}>{initials(s.name)}</Avatar>
                    <Typography sx={{ fontWeight: 600 }} variant="body2">{s.name}</Typography>
                  </Box>
                </TableCell>
                <TableCell sx={{ fontFamily: "ui-monospace, monospace" }}>{s.displayId}</TableCell>
                <TableCell>{s.email}</TableCell>
                <TableCell align="right" onClick={(e) => e.stopPropagation()} sx={{ whiteSpace: "nowrap" }}>
                  <Tooltip title="Grade history"><IconButton size="small" onClick={() => setHistory(s)}
                onContextMenu={(event) => {
                  event.preventDefault();
                  setMenu({ student: s, top: event.clientY, left: event.clientX });
                }}><TimelineRounded fontSize="small" /></IconButton></Tooltip>
                  <Tooltip title="Edit student"><IconButton aria-label={`Edit ${s.name}`} disabled={!s.displayId} size="small" onClick={() => setEditing(s)}><EditRounded fontSize="small" /></IconButton></Tooltip>
                  <Tooltip title={removeLabel}><IconButton aria-label={removeLabel} size="small" onClick={() => deleteRow(s)}><DeleteOutlineRounded fontSize="small" /></IconButton></Tooltip>
                </TableCell>
              </TableRow>
            ))}
            {rows.length === 0 && <TableRow><TableCell colSpan={4} align="center" sx={{ py: 5, color: "text.secondary" }}>No matching students.</TableCell></TableRow>}
          </TableBody>
        </Table>
      </TableContainer>
      {menu && <Menu open onClose={() => setMenu(null)} anchorReference="anchorPosition" anchorPosition={{ top: menu.top, left: menu.left }}>
        <MenuItem disabled={!menu.student.displayId} onClick={() => { setEditing(menu.student); setMenu(null); }}>
          <ListItemIcon><EditRounded fontSize="small" /></ListItemIcon>Edit student
        </MenuItem>
        <MenuItem disabled={!menu.student.displayId} sx={{ color: "error.main" }} onClick={() => deleteRow(menu.student)}>
          <ListItemIcon><DeleteOutlineRounded color="error" fontSize="small" /></ListItemIcon>{removeLabel}
        </MenuItem>
      </Menu>}
      <EditStudentDialog classId={classId} student={editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); onChanged(); }} />
      <StudentHistoryDialog student={history} onClose={() => setHistory(null)} />
    </Box>
  );
}

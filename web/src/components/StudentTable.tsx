import { useMemo, useState } from "react";
import {
  Avatar, Box, IconButton, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Tooltip, Typography,
} from "@mui/material";
import EditRounded from "@mui/icons-material/EditRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import TimelineRounded from "@mui/icons-material/TimelineRounded";
import type { Student } from "../api/types";
import { SearchField } from "./common";
import { EditStudentDialog, StudentHistoryDialog, useDeleteStudent } from "./StudentDialogs";

const initials = (name: string) => name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => w[0]?.toUpperCase()).join("");

export function StudentTable({ students, onChanged }: { students: Student[]; onChanged: () => void }) {
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<Student | null>(null);
  const [history, setHistory] = useState<Student | null>(null);
  const remove = useDeleteStudent();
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
              <TableRow key={s.studentId || i} hover sx={{ cursor: "pointer" }} onClick={() => setHistory(s)}>
                <TableCell>
                  <Box sx={{ display: "flex", alignItems: "center", gap: 1.5 }}>
                    <Avatar sx={{ width: 30, height: 30, fontSize: 13, bgcolor: "primary.main", color: "primary.contrastText" }}>{initials(s.name)}</Avatar>
                    <Typography sx={{ fontWeight: 600 }} variant="body2">{s.name}</Typography>
                  </Box>
                </TableCell>
                <TableCell sx={{ fontFamily: "ui-monospace, monospace" }}>{s.displayId}</TableCell>
                <TableCell>{s.email}</TableCell>
                <TableCell align="right" onClick={(e) => e.stopPropagation()} sx={{ whiteSpace: "nowrap" }}>
                  <Tooltip title="Grade history"><IconButton size="small" onClick={() => setHistory(s)}><TimelineRounded fontSize="small" /></IconButton></Tooltip>
                  <Tooltip title="Edit"><IconButton size="small" onClick={() => setEditing(s)}><EditRounded fontSize="small" /></IconButton></Tooltip>
                  <Tooltip title="Delete"><IconButton size="small" onClick={async () => (await remove(s)) && onChanged()}><DeleteOutlineRounded fontSize="small" /></IconButton></Tooltip>
                </TableCell>
              </TableRow>
            ))}
            {rows.length === 0 && <TableRow><TableCell colSpan={4} align="center" sx={{ py: 5, color: "text.secondary" }}>No matching students.</TableCell></TableRow>}
          </TableBody>
        </Table>
      </TableContainer>
      <EditStudentDialog student={editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); onChanged(); }} />
      <StudentHistoryDialog student={history} onClose={() => setHistory(null)} />
    </Box>
  );
}

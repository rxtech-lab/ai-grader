import { useEffect, useState } from "react";
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItemButton, Typography,
} from "@mui/material";
import ChevronRightRounded from "@mui/icons-material/ChevronRightRounded";
import { useNavigate } from "react-router-dom";
import { api, errorText } from "../api/client";
import type { GradeRecord, Homework } from "../api/types";
import { fmt, scoreColor } from "../components/common";

type Entry = { homework: Homework; record: GradeRecord };

/** Every homework a student has handed in; clicking one opens that homework with the student selected. */
export function StudentSubmissionsDialog({ student, current, onClose }: {
  student: { id: string; name: string; displayId: string }; current: { classId: number; id: string }; onClose: () => void;
}) {
  const navigate = useNavigate();
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    setEntries(null);
    setError("");
    api.studentHistory(student.id).then(setEntries).catch((e) => setError(errorText(e)));
  }, [student.id]);

  const open = (hw: Homework) => {
    onClose();
    navigate(`/classes/${hw.classId}/homeworks/${encodeURIComponent(hw.id)}?student=${encodeURIComponent(student.id)}`);
  };

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="student-submissions-title">
      <DialogTitle id="student-submissions-title">
        {student.name}
        <Typography color="text.secondary">{student.displayId ? `${student.displayId} · ` : ""}Submissions</Typography>
      </DialogTitle>
      <DialogContent sx={{ px: 1.5 }}>
        {error && <Alert severity="error" sx={{ mx: 1.5 }}>{error}</Alert>}
        {!entries && !error && <Box sx={{ display: "grid", placeItems: "center", py: 6 }}><CircularProgress /></Box>}
        {entries?.length === 0 && <Typography color="text.secondary" sx={{ py: 6, textAlign: "center" }}>No submissions yet.</Typography>}
        {entries && entries.length > 0 && (
          <List disablePadding>
            {entries.map(({ homework: hw, record }) => {
              const isCurrent = hw.classId === current.classId && hw.id === current.id;
              const graded = record.grades.length > 0;
              return (
                <ListItemButton key={`${hw.classId}/${hw.id}`} onClick={() => open(hw)} sx={{ gap: 1.5, py: 1.25 }}>
                  <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Typography sx={{ fontWeight: 600 }} noWrap>{hw.name}</Typography>
                    <Typography variant="body2" color="text.secondary" noWrap>
                      {hw.courseNumber ? `${hw.year} ${hw.term} ${hw.courseNumber}` : "Legacy"}
                    </Typography>
                  </Box>
                  {isCurrent && <Chip size="small" label="Current" variant="outlined" />}
                  {graded ? (
                    <Chip size="small" variant={record.complete ? "filled" : "outlined"} color={scoreColor(record.final, hw.totalPoints)}
                      label={`${fmt(record.final)} / ${fmt(hw.totalPoints)}`} />
                  ) : <Typography variant="body2" color="text.secondary">Ungraded</Typography>}
                  <ChevronRightRounded color="action" />
                </ListItemButton>
              );
            })}
          </List>
        )}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}><Button onClick={onClose}>Close</Button></DialogActions>
    </Dialog>
  );
}

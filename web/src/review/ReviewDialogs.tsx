import { useEffect, useMemo, useState } from "react";
import {
  Alert, Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, FormControlLabel,
  IconButton, InputAdornment, MenuItem, Radio, RadioGroup, Stack, Table, TableBody, TableCell, TableHead, TableRow,
  TextField, Typography,
} from "@mui/material";
import FolderOpenRounded from "@mui/icons-material/FolderOpenRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import type { Annotation, Bounds, HomeworkSession, Student, SubmissionFile } from "../api/types";
import { usePicker } from "../components/FilePicker";
import { fmt } from "../components/common";

export function RegradeDialog({ title, description, onClose, onRegrade }: {
  title: string; description?: string; onClose: () => void; onRegrade: (instruction?: string) => void;
}) {
  const [instruction, setInstruction] = useState("");
  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="regrade-title">
      <DialogTitle id="regrade-title">{title}</DialogTitle>
      <DialogContent>
        {description && <DialogContentText sx={{ mb: 1 }}>{description}</DialogContentText>}
        <TextField autoFocus fullWidth multiline minRows={3} maxRows={8} label="Regrade instructions (optional)"
          value={instruction} onChange={(e) => setInstruction(e.target.value)} sx={{ mt: 1 }} />
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={() => onRegrade(instruction.trim() || undefined)}>Regrade</Button>
      </DialogActions>
    </Dialog>
  );
}

export function ScoreDialog({ open, title, subtitle, score, max, onClose, onSave }: {
  open: boolean; title: string; subtitle: string; score?: number; max: number; onClose: () => void; onSave: (score: number) => void;
}) {
  const [value, setValue] = useState(String(score ?? ""));
  useEffect(() => { if (open) setValue(String(score ?? "")); }, [open, score]);
  const n = Number(value);
  const valid = value.trim() !== "" && Number.isFinite(n) && n >= 0 && n <= max;
  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>{title}<Typography color="text.secondary">{subtitle}</Typography></DialogTitle>
      <DialogContent>
        <TextField autoFocus type="number" label="Score" value={value} onChange={(e) => setValue(e.target.value)} sx={{ mt: 1 }}
          error={!valid} helperText={valid ? "PDF mark deductions stay as they are." : `Enter a score between 0 and ${fmt(max)}.`}
          onKeyDown={(e) => e.key === "Enter" && valid && onSave(n)}
          slotProps={{ input: { endAdornment: <InputAdornment position="end">/ {fmt(max)}</InputAdornment> }, htmlInput: { min: 0, max, step: "any" } }} />
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!valid || n === score} onClick={() => onSave(n)}>Save score</Button>
      </DialogActions>
    </Dialog>
  );
}

export interface AnnotationTarget {
  question: number | null; // null lets the instructor choose (new marks).
  position: number; // -1 adds a mark.
  original: Annotation | null;
  file: string;
  page: number;
  bounds?: Bounds;
  textStart?: number;
  quote?: string;
}

export function AnnotationDialog({ target, session, pagedFiles, scores, onClose, onSave, onDelete }: {
  target: AnnotationTarget; session: HomeworkSession; pagedFiles: SubmissionFile[]; scores: Map<number, number>;
  onClose: () => void; onSave: (question: number, annotation: Annotation, adjustScore: boolean) => void;
  onDelete: (adjustScore: boolean) => void;
}) {
  const [question, setQuestion] = useState(target.question ?? [...scores.keys()][0] ?? 0);
  const [file, setFile] = useState(target.file);
  const [page, setPage] = useState(target.page);
  const [part, setPart] = useState(target.original?.part ?? "");
  const [note, setNote] = useState(target.original?.note ?? "");
  const [deducted, setDeducted] = useState(target.original?.deducted?.toString() ?? "");
  const [adjust, setAdjust] = useState(false);
  const textStart = target.textStart ?? target.original?.textStart;
  const quote = target.quote ?? target.original?.quote;
  const q = session.homework.questions[question];
  const score = scores.get(question);
  const d = deducted.trim() === "" ? 0 : Number(deducted);
  const validDeduction = Number.isFinite(d) && d >= 0 && d <= (q?.totalPoints ?? 0);
  const before = target.original?.deducted ?? 0;
  const delta = before - d;
  const nextScore = score != null ? Math.max(0, Math.min(q.totalPoints, score + delta)) : null;
  const save = () => onSave(question, {
    ...target.original, file, page, part: part.trim(), note: note.trim(),
    bounds: target.bounds ?? target.original?.bounds, textStart, quote, deducted: d > 0 ? d : undefined,
  }, adjust);

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{target.position < 0 ? "Add mark" : "Edit mark"}</DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <TextField select label="Question" value={question} disabled={target.question !== null} onChange={(e) => setQuestion(Number(e.target.value))}
            helperText={scores.size === 0 ? "Marks attach to a graded question." : undefined}>
            {session.homework.questions.map((qq, i) => (
              <MenuItem key={i} value={i} disabled={!scores.has(i)}>Q{i + 1} · {qq.title}{scores.has(i) ? ` (${fmt(scores.get(i)!)}/${fmt(qq.totalPoints)})` : " — awaiting grade"}</MenuItem>
            ))}
          </TextField>
          {textStart != null ? (
            <TextField label="Selected text" value={quote ?? ""} multiline maxRows={4} slotProps={{ input: { readOnly: true } }} />
          ) : (
            <Stack direction="row" spacing={2}>
              <TextField select label="File" value={file} onChange={(e) => setFile(e.target.value)} disabled={!!target.bounds}>
                {pagedFiles.map((f) => <MenuItem key={f.key} value={f.key}>{f.name}</MenuItem>)}
              </TextField>
              <TextField label="Page" type="number" value={page} onChange={(e) => setPage(Number(e.target.value))} sx={{ width: 110 }} disabled={!!target.bounds} />
            </Stack>
          )}
          <TextField label="Part" placeholder="(b)(ii)" value={part} onChange={(e) => setPart(e.target.value)} />
          <TextField label="Comment" multiline minRows={3} value={note} onChange={(e) => setNote(e.target.value)} autoFocus />
          <TextField label="Points deducted for this mark" type="number" value={deducted} onChange={(e) => setDeducted(e.target.value)}
            error={!validDeduction} helperText={validDeduction ? "Leave empty when the mark carries no separate deduction." : `Between 0 and ${fmt(q?.totalPoints ?? 0)}`}
            slotProps={{ input: { startAdornment: <InputAdornment position="start">−</InputAdornment> }, htmlInput: { min: 0, step: "any" } }} />
          <Box sx={{ p: 1.5, borderRadius: 3, bgcolor: "action.hover" }}>
            <FormControlLabel control={<Checkbox checked={adjust} onChange={(e) => setAdjust(e.target.checked)} />}
              label={<Typography sx={{ fontWeight: 600 }}>Also apply the change to the question score</Typography>} />
            <Typography variant="body2" color="text.secondary" sx={{ pl: 4 }}>
              {adjust && nextScore != null && Math.abs(delta) > 1e-9
                ? `Q${question + 1} will change from ${fmt(score!)} to ${fmt(nextScore)} of ${fmt(q.totalPoints)}.`
                : `Off: the mark's deduction changes on its own and Q${question + 1} keeps its score${score != null ? ` (${fmt(score)}/${fmt(q.totalPoints)})` : ""}.`}
            </Typography>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        {target.position >= 0 && (
          <Button color="error" startIcon={<DeleteOutlineRounded />} onClick={() => onDelete(adjust)} sx={{ mr: "auto" }}>Delete mark</Button>
        )}
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!validDeduction || !file || !scores.has(question)} onClick={save}>Save</Button>
      </DialogActions>
    </Dialog>
  );
}

export function SourceDialog({ open, session, grading, onClose, onSubmit }: {
  open: boolean; session: HomeworkSession; grading: boolean; onClose: () => void; onSubmit: (path: string, reference: string, identifyGroups: boolean) => void;
}) {
  const pick = usePicker();
  const [path, setPath] = useState("");
  const [reference, setReference] = useState("");
  const [identify, setIdentify] = useState(false);
  const group = !!session.homework.groupWork;
  const identifyOnly = group && !grading && identify;
  useEffect(() => {
    if (open) { setPath(session.source); setReference(session.reference); setIdentify(false); }
  }, [open, session.source, session.reference]);
  const browse = async () => {
    const p = await pick({ title: "Choose submissions", mode: "any", initialPath: path, action: "Use this" });
    if (p) setPath(p);
  };
  const browseReference = async () => {
    const p = await pick({ title: "Choose group formation file", mode: "file" });
    if (p) setReference(p);
  };
  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle>{group ? "Group submissions" : "Submissions"}</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{ mb: 2 }}>
          {group ? "Choose a folder, archive or report. The agent looks for team members in each hand-in and can cross-check a group formation file."
            : <>Choose a folder (searched recursively), an archive, or a single file. Name uploads <code>Name_StudentID.ext</code>. Files sharing a student ID are graded together.</>}
        </DialogContentText>
        <Stack spacing={2}>
          <TextField label="Submissions folder or file" value={path} onChange={(e) => setPath(e.target.value)} autoFocus
            slotProps={{ input: { endAdornment: <IconButton aria-label="Browse submissions" onClick={browse}><FolderOpenRounded /></IconButton>, sx: { fontFamily: "ui-monospace, monospace", fontSize: 14 } } }} />
          {group && (
            <TextField label="Group formation file (optional)" value={reference} onChange={(e) => setReference(e.target.value)}
              helperText="Choose a team CSV or document, or paste an HTTPS download link."
              slotProps={{ input: { endAdornment: <IconButton aria-label="Browse group formation files" onClick={browseReference}><FolderOpenRounded /></IconButton> } }} />
          )}
          {group && !grading && (
            <Box>
              <FormControlLabel control={<Checkbox checked={identify} onChange={(_, on) => setIdentify(on)} />} label="Identify groups with agent" />
              <Typography variant="body2" color="text.secondary" sx={{ pl: 4 }}>
                Review members before scoring. This skips graded hand-ins and leaves scores blank. Otherwise the agent identifies members during grading.
              </Typography>
            </Box>
          )}
          {session.class && !group && <Alert severity="info">Hand-ins are matched to the {session.class.label} roster. You'll review any uncertain matches.</Alert>}
        </Stack>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" disabled={!path.trim()} onClick={() => onSubmit(path.trim(), reference.trim(), identifyOnly)}>
          {identifyOnly ? "Identify groups" : "Load submissions"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

/** Reviews hand-ins whose identity could not be matched to the roster with certainty. */
export function MatchDialog({ session, onClose, onConfirm }: {
  session: HomeworkSession; onClose: () => void; onConfirm: (matches: Record<string, number>) => void;
}) {
  const match = session.match!;
  const [choices, setChoices] = useState<Record<string, number>>({});
  useEffect(() => setChoices({}), [match]);
  const taken = useMemo(() => new Set([...Object.values(match.matches ?? {}), ...Object.values(choices)]), [match, choices]);
  return (
    <Dialog open onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>Match students to the roster</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{ mb: 2 }}>
          These names or IDs could belong to more than one roster student, or none. Choose the official student, or keep the recorded name for someone outside the class.
        </DialogContentText>
        <Table size="small">
          <TableHead><TableRow><TableCell>Submitted as</TableCell><TableCell>Roster student</TableCell></TableRow></TableHead>
          <TableBody>
            {match.unresolved.map((st: Student) => (
              <TableRow key={st.studentId}>
                <TableCell><Typography sx={{ fontWeight: 600 }}>{st.name}</Typography><Typography variant="caption" color="text.secondary">{st.displayId}</Typography></TableCell>
                <TableCell sx={{ width: "55%" }}>
                  <TextField select size="small" value={choices[st.studentId] ?? -1} onChange={(e) => setChoices({ ...choices, [st.studentId]: Number(e.target.value) })}>
                    <MenuItem value={-1}><em>Keep recorded name</em></MenuItem>
                    {match.members.map((m, i) => (
                      <MenuItem key={i} value={i} disabled={taken.has(i) && choices[st.studentId] !== i}>{m.name}{m.displayId ? ` · ${m.displayId}` : ""}</MenuItem>
                    ))}
                  </TextField>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={() => onConfirm(choices)}>Confirm matches</Button>
      </DialogActions>
    </Dialog>
  );
}

export function UsageDialog({ open, session, onClose }: { open: boolean; session: HomeworkSession; onClose: () => void }) {
  const rows = session.records.filter((r) => r.hasUsage);
  const sum = (k: "inputTokens" | "outputTokens" | "cacheReadTokens" | "cacheCreationTokens" | "totalCostUsd") => rows.reduce((n, r) => n + r.usage[k], 0);
  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>Model usage</DialogTitle>
      <DialogContent>
        {rows.length === 0 ? <Typography color="text.secondary" sx={{ py: 4, textAlign: "center" }}>No usage recorded for this homework.</Typography> : (
          <Table size="small" stickyHeader>
            <TableHead><TableRow>
              <TableCell>Student</TableCell><TableCell>Model</TableCell><TableCell align="right">Input</TableCell><TableCell align="right">Output</TableCell>
              <TableCell align="right">Cached</TableCell><TableCell align="right">Cache writes</TableCell><TableCell align="right">Cost</TableCell>
            </TableRow></TableHead>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.student.studentId} hover>
                  <TableCell>{r.student.name}</TableCell><TableCell>{r.usage.model}</TableCell>
                  <TableCell align="right">{r.usage.inputTokens.toLocaleString()}</TableCell><TableCell align="right">{r.usage.outputTokens.toLocaleString()}</TableCell>
                  <TableCell align="right">{r.usage.cacheReadTokens.toLocaleString()}</TableCell><TableCell align="right">{r.usage.cacheCreationTokens.toLocaleString()}</TableCell>
                  <TableCell align="right">{r.usage.totalCostUsd > 0 ? `$${r.usage.totalCostUsd.toFixed(4)}` : "—"}</TableCell>
                </TableRow>
              ))}
              <TableRow sx={{ "& td": { fontWeight: 700 } }}>
                <TableCell colSpan={2}>Total · {rows.length} students</TableCell>
                <TableCell align="right">{sum("inputTokens").toLocaleString()}</TableCell><TableCell align="right">{sum("outputTokens").toLocaleString()}</TableCell>
                <TableCell align="right">{sum("cacheReadTokens").toLocaleString()}</TableCell><TableCell align="right">{sum("cacheCreationTokens").toLocaleString()}</TableCell>
                <TableCell align="right">{sum("totalCostUsd") > 0 ? `$${sum("totalCostUsd").toFixed(4)}` : "—"}</TableCell>
              </TableRow>
            </TableBody>
          </Table>
        )}
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2 }}><Button onClick={onClose}>Close</Button></DialogActions>
    </Dialog>
  );
}

export function ExportScopeDialog({ open, onClose, onExport }: { open: boolean; onClose: () => void; onExport: (gradedOnly: boolean) => void }) {
  const [scope, setScope] = useState("graded");
  return (
    <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
      <DialogTitle>Export grades</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{ mb: 1 }}>One row per student with a column for each question. Choose .csv or .xlsx when saving.</DialogContentText>
        <RadioGroup value={scope} onChange={(e) => setScope(e.target.value)}>
          <FormControlLabel value="graded" control={<Radio />} label="Graded students only" />
          <FormControlLabel value="all" control={<Radio />} label="All students, including ungraded" />
        </RadioGroup>
      </DialogContent>
      <DialogActions sx={{ px: 3, pb: 2.5 }}>
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="contained" onClick={() => onExport(scope === "graded")}>Choose destination…</Button>
      </DialogActions>
    </Dialog>
  );
}

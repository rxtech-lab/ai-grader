import { useEffect, useMemo, useState } from "react";
import {
  Box, Button, Card, Chip, Collapse, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle,
  FormControlLabel, IconButton, InputAdornment, Skeleton, Stack, Switch, TextField, Tooltip, Typography,
} from "@mui/material";
import ArrowBackRounded from "@mui/icons-material/ArrowBackRounded";
import AddRounded from "@mui/icons-material/AddRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import ArrowUpwardRounded from "@mui/icons-material/ArrowUpwardRounded";
import ArrowDownwardRounded from "@mui/icons-material/ArrowDownwardRounded";
import SubdirectoryArrowRightRounded from "@mui/icons-material/SubdirectoryArrowRightRounded";
import FileOpenRounded from "@mui/icons-material/FileOpenRounded";
import ExpandMoreRounded from "@mui/icons-material/ExpandMoreRounded";
import SaveRounded from "@mui/icons-material/SaveRounded";
import { AnimatePresence, motion } from "motion/react";
import { useNavigate, useParams } from "react-router-dom";
import { ApiError, api, errorText } from "../api/client";
import type { Homework, Question } from "../api/types";
import { Page, PageHeader } from "../components/AppShell";
import { useFeedback } from "../components/Feedback";
import { usePicker } from "../components/FilePicker";
import { fmt, PromptDialog } from "../components/common";

type Draft = Pick<Homework, "id" | "title" | "description" | "totalPoints" | "groupWork" | "questions">;

const blankQuestion = (): Question => ({ title: "", description: "", totalPoints: 1 });
const blank = (): Draft => ({ id: "", title: "", description: "", totalPoints: 10, groupWork: false, questions: [blankQuestion()] });

function clean(q: Question): Question {
  const out: Question = { title: q.title.trim(), description: q.description ?? "", totalPoints: Number(q.totalPoints) || 0 };
  if (q.answer?.trim()) out.answer = q.answer;
  if (q.options?.length) out.options = q.options.filter((o) => o.trim());
  if (q.questions?.length) out.questions = q.questions.map(clean);
  return out;
}

export function RubricEditorPage() {
  const { cid, hid } = useParams();
  const classId = Number(cid);
  const editing = hid !== undefined;
  const navigate = useNavigate();
  const feedback = useFeedback();
  const pick = usePicker();
  const [draft, setDraft] = useState<Draft | null>(editing ? null : blank());
  const [original, setOriginal] = useState("");
  const [conflict, setConflict] = useState<string | null>(null);
  const [copying, setCopying] = useState(false);

  useEffect(() => {
    if (!editing) { setOriginal(JSON.stringify(blank())); return; }
    api.homework(classId, hid!).then((s) => {
      const hw = s.homework;
      const d: Draft = { id: hw.id, title: hw.title, description: hw.description, totalPoints: hw.totalPoints, groupWork: !!hw.groupWork, questions: hw.questions };
      setDraft(d);
      setOriginal(JSON.stringify(d));
    }).catch((err) => feedback.toast(errorText(err), "error"));
  }, [classId, hid, editing, feedback]);

  const dirty = draft && JSON.stringify(draft) !== original;
  const questionPoints = useMemo(() => draft?.questions.reduce((n, q) => n + (Number(q.totalPoints) || 0), 0) ?? 0, [draft]);
  const backPath = editing ? `/classes/${classId}/homeworks/${encodeURIComponent(hid!)}` : `/classes/${classId}`;
  const leave = async () => {
    if (dirty && !(await feedback.confirm({ title: "Discard changes?", message: "Your rubric edits have not been saved.", confirm: "Discard", destructive: true }))) return;
    navigate(backPath);
  };

  const payload = () => ({ ...draft!, id: draft!.id.trim(), title: draft!.title.trim(), totalPoints: Number(draft!.totalPoints), questions: draft!.questions.map(clean) });

  const save = async (mode: "update" | "replace" | "copy" = "update", newId = "") => {
    if (!draft) return;
    if (!editing) {
      const hw = await feedback.run("Saving homework…", () => api.createHomework(classId, payload()), "Homework created");
      if (hw) navigate(`/classes/${classId}/homeworks/${encodeURIComponent(hw.id)}`, { replace: true });
      return;
    }
    let conflictMessage = "";
    const hw = await feedback.run("Saving rubric…", async () => {
      try {
        return await api.saveRubric(classId, hid!, payload(), mode, newId);
      } catch (err) {
        if (err instanceof ApiError && err.status === 409 && mode === "update" && /stored grading data/.test(err.message)) {
          conflictMessage = err.message;
          return null;
        }
        throw err;
      }
    }, (r) => (r ? (mode === "copy" ? `Saved as ${r.id}` : "Rubric saved") : ""));
    if (conflictMessage) { setConflict(conflictMessage); return; }
    if (!hw) return;
    setOriginal(JSON.stringify(draft));
    navigate(`/classes/${classId}/homeworks/${encodeURIComponent(hw.id)}`, { replace: mode === "copy" });
  };

  const loadFile = async () => {
    const path = await pick({ title: "Load rubric from file", mode: "file", extensions: [".yaml", ".yml", ".json"] });
    if (!path) return;
    const hw = await feedback.run("Reading rubric…", () => api.readHomeworkFile(path), "Rubric loaded");
    if (hw) setDraft({ id: editing ? draft!.id : hw.id, title: hw.title, description: hw.description, totalPoints: hw.totalPoints, groupWork: !!hw.groupWork, questions: hw.questions });
  };

  const set = (patch: Partial<Draft>) => setDraft((d) => (d ? { ...d, ...patch } : d));
  const valid = draft && draft.id.trim() && draft.title.trim() && draft.questions.length > 0 && draft.questions.every(function ok(q: Question): boolean {
    return !!q.title.trim() && (q.questions ?? []).every(ok);
  });

  return (
    <Page>
      <PageHeader back={<IconButton onClick={leave} sx={{ mt: 0.5 }}><ArrowBackRounded /></IconButton>}
        title={editing ? "Edit rubric" : "New homework"}
        subtitle="Each top-level question receives one score. The final grade scales awarded points to the homework total."
        actions={<>
          <Button startIcon={<FileOpenRounded />} onClick={loadFile}>Load from file</Button>
          <Button variant="contained" startIcon={<SaveRounded />} disabled={!valid || (editing && !dirty)} onClick={() => save()}>Save</Button>
        </>} />
      {!draft ? <Skeleton variant="rounded" height={400} /> : (
        <Stack spacing={3}>
          <Card sx={{ p: 3 }}>
            <Stack spacing={2.5}>
              <Stack direction="row" spacing={2}>
                <TextField label="Homework ID" value={draft.id} onChange={(e) => set({ id: e.target.value })} disabled={editing} sx={{ maxWidth: 260 }}
                  helperText={editing ? "Use “Save as copy” to change the ID" : "Short and stable, e.g. hw1"} />
                <TextField label="Title" value={draft.title} onChange={(e) => set({ title: e.target.value })} />
                <TextField label="Total points" type="number" value={draft.totalPoints} onChange={(e) => set({ totalPoints: Number(e.target.value) })} sx={{ maxWidth: 160 }}
                  helperText={`Questions sum to ${fmt(questionPoints)}`} />
              </Stack>
              <TextField label="Description" multiline minRows={2} value={draft.description} onChange={(e) => set({ description: e.target.value })} />
              <FormControlLabel control={<Switch checked={!!draft.groupWork} onChange={(e) => set({ groupWork: e.target.checked })} />}
                label={<Box><Typography sx={{ fontWeight: 600 }}>Group work</Typography><Typography variant="body2" color="text.secondary">One shared hand-in is graded once and credited to each identified member.</Typography></Box>} />
            </Stack>
          </Card>
          <Box>
            <Stack direction="row" sx={{ alignItems: "center", mb: 1.5 }}>
              <Typography variant="h6" sx={{ flex: 1 }}>Questions</Typography>
              {editing && <Button onClick={() => setCopying(true)} disabled={!valid}>Save as copy…</Button>}
            </Stack>
            <QuestionList questions={draft.questions} onChange={(questions) => set({ questions })} prefix="Q" />
            <Button startIcon={<AddRounded />} sx={{ mt: 1.5 }} onClick={() => set({ questions: [...draft.questions, blankQuestion()] })}>Add question</Button>
          </Box>
        </Stack>
      )}
      <Dialog open={!!conflict} onClose={() => setConflict(null)} maxWidth="sm">
        <DialogTitle>Graded questions changed</DialogTitle>
        <DialogContent>
          <DialogContentText>{conflict}</DialogContentText>
          <DialogContentText sx={{ mt: 2 }}>
            Save the revision as a new homework ID to keep existing grades, or replace this rubric and reset the grades of the changed questions.
          </DialogContentText>
        </DialogContent>
        <DialogActions sx={{ px: 3, pb: 2.5 }}>
          <Button onClick={() => setConflict(null)}>Cancel</Button>
          <Button color="error" onClick={() => { setConflict(null); save("replace"); }}>Replace and reset</Button>
          <Button variant="contained" onClick={() => { setConflict(null); setCopying(true); }}>Save as new ID</Button>
        </DialogActions>
      </Dialog>
      <PromptDialog open={copying} title="Save as a new homework" label="New homework ID" action="Save copy"
        onClose={() => setCopying(false)} onSubmit={(id) => { setCopying(false); save("copy", id); }} />
    </Page>
  );
}

function QuestionList({ questions, onChange, prefix, depth = 0 }: { questions: Question[]; onChange: (q: Question[]) => void; prefix: string; depth?: number }) {
  const update = (i: number, q: Question) => onChange(questions.map((x, j) => (j === i ? q : x)));
  const move = (i: number, d: number) => {
    const next = [...questions];
    [next[i], next[i + d]] = [next[i + d], next[i]];
    onChange(next);
  };
  return (
    <Stack spacing={1.5}>
      <AnimatePresence initial={false}>
        {questions.map((q, i) => (
          <motion.div key={i} layout initial={{ opacity: 0, y: -6 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, height: 0 }}>
            <QuestionCard question={q} label={`${prefix}${i + 1}`} depth={depth}
              onChange={(nq) => update(i, nq)} onDelete={() => onChange(questions.filter((_, j) => j !== i))}
              onUp={i > 0 ? () => move(i, -1) : undefined} onDown={i < questions.length - 1 ? () => move(i, 1) : undefined} />
          </motion.div>
        ))}
      </AnimatePresence>
    </Stack>
  );
}

function QuestionCard({ question: q, label, depth, onChange, onDelete, onUp, onDown }: {
  question: Question; label: string; depth: number; onChange: (q: Question) => void; onDelete: () => void; onUp?: () => void; onDown?: () => void;
}) {
  const [open, setOpen] = useState(true);
  const [option, setOption] = useState("");
  const set = (patch: Partial<Question>) => onChange({ ...q, ...patch });
  return (
    <Card sx={{ p: 2, bgcolor: depth ? "action.hover" : undefined }}>
      <Stack sx={{ alignItems: "flex-start" }} direction="row" spacing={1.5}>
        <Chip label={label} color="primary" sx={{ mt: 1 }} />
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <Stack direction="row" spacing={1.5}>
            <TextField size="small" label="Title" value={q.title} onChange={(e) => set({ title: e.target.value })} error={!q.title.trim()} />
            <TextField size="small" label="Points" type="number" value={q.totalPoints} onChange={(e) => set({ totalPoints: Number(e.target.value) })} sx={{ width: 120 }}
              slotProps={{ input: { endAdornment: <InputAdornment position="end">pts</InputAdornment> } }} />
          </Stack>
          <Collapse in={open}>
            <Stack spacing={1.5} sx={{ mt: 1.5 }}>
              <TextField size="small" label="Prompt" multiline minRows={2} value={q.description} onChange={(e) => set({ description: e.target.value })} />
              <TextField size="small" label="Answer key / grading notes" multiline minRows={1} value={q.answer ?? ""} onChange={(e) => set({ answer: e.target.value })} />
              <Box>
                <Stack sx={{ alignItems: "center", flexWrap: "wrap" }} direction="row" spacing={1} useFlexGap>
                  {(q.options ?? []).map((o, i) => (
                    <Chip key={i} label={o} onDelete={() => set({ options: q.options!.filter((_, j) => j !== i) })} />
                  ))}
                  <TextField size="small" placeholder="Add choice and press Enter" value={option} onChange={(e) => setOption(e.target.value)} sx={{ width: 240 }}
                    onKeyDown={(e) => { if (e.key === "Enter" && option.trim()) { set({ options: [...(q.options ?? []), option.trim()] }); setOption(""); } }} />
                </Stack>
              </Box>
              {q.questions?.length ? (
                <Box sx={{ pl: 1 }}>
                  <QuestionList questions={q.questions} onChange={(questions) => set({ questions })} prefix={`${label}.`} depth={depth + 1} />
                </Box>
              ) : null}
              <Box>
                <Button size="small" startIcon={<SubdirectoryArrowRightRounded />} onClick={() => set({ questions: [...(q.questions ?? []), blankQuestion()] })}>Add subquestion</Button>
              </Box>
            </Stack>
          </Collapse>
        </Box>
        <Stack direction="row">
          <Tooltip title="Move up"><span><IconButton size="small" disabled={!onUp} onClick={onUp}><ArrowUpwardRounded fontSize="small" /></IconButton></span></Tooltip>
          <Tooltip title="Move down"><span><IconButton size="small" disabled={!onDown} onClick={onDown}><ArrowDownwardRounded fontSize="small" /></IconButton></span></Tooltip>
          <Tooltip title="Delete"><IconButton size="small" onClick={onDelete}><DeleteOutlineRounded fontSize="small" /></IconButton></Tooltip>
          <IconButton size="small" onClick={() => setOpen(!open)} sx={{ transform: open ? "rotate(180deg)" : "none", transition: "transform .2s" }}><ExpandMoreRounded fontSize="small" /></IconButton>
        </Stack>
      </Stack>
    </Card>
  );
}

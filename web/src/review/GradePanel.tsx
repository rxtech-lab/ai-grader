import { useEffect, useRef, useState } from "react";
import { Alert, Box, Button, Card, Chip, CircularProgress, IconButton, LinearProgress, Stack, Tooltip, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import EditRounded from "@mui/icons-material/EditRounded";
import PlaceRounded from "@mui/icons-material/PlaceRounded";
import AddCommentRounded from "@mui/icons-material/AddCommentRounded";
import PsychologyRounded from "@mui/icons-material/PsychologyRounded";
import ChatBubbleOutlineRounded from "@mui/icons-material/ChatBubbleOutlineRounded";
import CheckCircleRounded from "@mui/icons-material/CheckCircleRounded";
import RemoveCircleRounded from "@mui/icons-material/RemoveCircleRounded";
import BrushRounded from "@mui/icons-material/BrushRounded";
import InfoOutlined from "@mui/icons-material/InfoOutlined";
import CancelRounded from "@mui/icons-material/CancelRounded";
import DoNotDisturbOnRounded from "@mui/icons-material/DoNotDisturbOnRounded";
import DescriptionOutlined from "@mui/icons-material/DescriptionOutlined";
import { animate, motion, useMotionValue, useTransform } from "motion/react";
import type { Annotation, HomeworkSession, LogLine } from "../api/types";
import { fmt, ScoreBar, scoreColor } from "../components/common";
import { AdjustmentDialog, signedPoints } from "./AdjustmentDialog";
import { scoreOf, type RowView } from "./useHomeworkSession";

function AnimatedNumber({ value }: { value: number }) {
  const mv = useMotionValue(value);
  const text = useTransform(mv, (v) => fmt(Math.round(v * 100) / 100));
  useEffect(() => {
    const controls = animate(mv, value, { duration: 0.6, ease: [0.2, 0, 0, 1] });
    return () => controls.stop();
  }, [mv, value]);
  return <motion.span>{text}</motion.span>;
}

export function GradePanel({ session, view, canEdit, onEditScore, onJump, onEditMark, onAddMark, onViewQuestion, onIdentify, onChooseSource }: {
  session: HomeworkSession; view: RowView; canEdit: boolean;
  onIdentify: () => void;
  onChooseSource: () => void;
  onViewQuestion: (question: number) => void;
  onEditScore: (question: number) => void;
  onJump: (mark: Annotation) => void;
  onEditMark: (question: number, position: number) => void;
  onAddMark: (question: number) => void;
}) {
  const [adjusting, setAdjusting] = useState(false);
  const hw = session.homework;
  const { final, raw, possible } = scoreOf(session, view.grades, view.record?.adjustment);
  const graded = view.grades.length;
  const live = view.grading ? view.job : null;
  if (view.row.kind === "group") {
    const pending = live || (view.job?.status === "queued" ? view.job : null);
    return (
      <Stack spacing={2} sx={{ p: 2.5, alignItems: "flex-start" }}>
        {live && <LinearProgress sx={{ width: "100%" }} />}
        {view.job?.status === "error" && <Alert severity="error" sx={{ whiteSpace: "pre-wrap" }}>{view.job.error}</Alert>}
        <Typography variant="body2" color="text.secondary">
          {pending ? (pending.identifyOnly ? "Identifying members…" : "Grading the group submission…")
            : "Find members in this report and any group formation file without assigning scores."}
        </Typography>
        {!pending && <Box sx={{ display: "flex", flexWrap: "wrap", gap: 1 }}>
          <Button variant="contained" onClick={onIdentify}>Identify group members</Button>
          {!session.running && !session.queued && <Button onClick={onChooseSource}>Group submissions…</Button>}
        </Box>}
      </Stack>
    );
  }
  return (
    <Box sx={{ p: 2.5, display: "flex", flexDirection: "column", gap: 2 }}>
      <Card sx={{ p: 2.5, background: (t) => `linear-gradient(135deg, ${alpha(t.palette.primary.main, 0.14)}, ${alpha(t.palette.primary.main, 0.03)})`, borderColor: "transparent" }}>
        <Typography variant="overline" color="text.secondary">{hw.groupWork ? "Individual score" : "Final score"}</Typography>
        <Stack sx={{ alignItems: "baseline" }} direction="row" spacing={1}>
          <Typography sx={{ fontWeight: 700 }} variant="h3">{hw.groupWork && !graded ? "—" : <AnimatedNumber key={view.row.id} value={final} />}</Typography>
          <Typography variant="h6" color="text.secondary">/ {fmt(hw.totalPoints)}</Typography>
        </Stack>
        <Stack direction="row" spacing={1} sx={{ alignItems: "center", mt: 1 }}>
          <Typography variant="body2" color="text.secondary">{hw.groupWork && !graded ? "Awaiting individual scores" : `${fmt(raw)} of ${fmt(possible)} points · ${graded}/${hw.questions.length} questions`}</Typography>
          {view.record?.complete && !view.grading && <Chip size="small" color="success" label="Complete" />}
          {graded > 0 && !view.record?.complete && !view.grading && <Chip size="small" color="warning" label="Partial" />}
          {view.grading && <Chip size="small" color="primary" label={live?.identifyOnly ? "Identifying…" : "Grading…"} />}
        </Stack>
      </Card>
      {view.record && (
        <Card sx={{ px: 2, py: 1.5 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
            <Typography variant="subtitle2" sx={{ flex: 1 }}>Adjustment</Typography>
            {!!view.record.adjustment && (
              <Chip size="small" color={view.record.adjustment > 0 ? "success" : "warning"} label={signedPoints(view.record.adjustment)} />
            )}
            <Button size="small" disabled={!canEdit || !!session.running || !!session.queued} onClick={() => setAdjusting(true)}>
              {view.record.adjustment ? "Edit adjustment" : "Adjust points"}
            </Button>
          </Stack>
          {view.record.adjustmentReason && <Typography variant="body2" color="text.secondary" sx={{ overflowWrap: "anywhere" }}>{view.record.adjustmentReason}</Typography>}
          {adjusting && <AdjustmentDialog key={view.row.id} session={session} current={view.row} onClose={() => setAdjusting(false)} />}
        </Card>
      )}
      {view.job?.status === "error" && <Alert severity="error" sx={{ whiteSpace: "pre-wrap" }}>{view.job.error}</Alert>}
      {view.record?.memberEvidence && (
        <Alert severity="info" icon={<InfoOutlined />}><b>Group membership</b><br />{view.record.memberEvidence}</Alert>
      )}
      {view.record?.feedback && (
        <Box sx={{ px: 0.5 }}>
          <Typography variant="overline" color="text.secondary">Overall feedback</Typography>
          <Typography sx={{ whiteSpace: "pre-wrap" }}>{view.record.feedback}</Typography>
        </Box>
      )}
      {hw.questions.map((q, i) => {
        const g = view.grades.find((x) => x.index === i);
        const assessing = live?.question === i && !live.grades.some((x) => x.index === i);
        const pending = live?.drawings?.[i];
        const marks = pending ?? g?.annotations ?? [];
        const lost = g ? q.totalPoints - g.score : 0;
        return (
          <motion.div key={i} layout>
            <Card sx={{ p: 2, borderColor: assessing ? "primary.main" : undefined, borderWidth: assessing ? 2 : 1, position: "relative", overflow: "hidden" }}>
              {assessing && <LinearProgress sx={{ position: "absolute", inset: "0 0 auto", borderRadius: 0, height: 3 }} />}
              <Stack sx={{ alignItems: "flex-start" }} direction="row" spacing={1}>
                <Box sx={{ flex: 1, minWidth: 0 }}>
                  <Typography sx={{ fontWeight: 700 }} variant="subtitle2">Q{i + 1} · {q.title}</Typography>
                  <Typography variant="caption" color="text.secondary">{g ? `${fmt(g.score)} of ${fmt(q.totalPoints)} points` : assessing ? "Grading now" : "Awaiting grade"}</Typography>
                </Box>
                <Tooltip title="View question"><IconButton size="small" aria-label={`View question ${i + 1}`} aria-haspopup="dialog" onClick={() => onViewQuestion(i)}><DescriptionOutlined fontSize="small" /></IconButton></Tooltip>
                {g && <Chip size="small" color={scoreColor(g.score, q.totalPoints)} label={`${fmt(g.score)}/${fmt(q.totalPoints)}`} />}
                {(g || hw.groupWork) && canEdit && (
                  <Tooltip title={g ? "Edit score" : "Enter score"}><IconButton aria-label={`${g ? "Edit" : "Enter"} score for question ${i + 1}`} size="small" onClick={() => onEditScore(i)}><EditRounded fontSize="small" /></IconButton></Tooltip>
                )}
              </Stack>
              {g && <Box sx={{ mt: 1 }}><ScoreBar score={g.score} total={q.totalPoints} /></Box>}
              {g && lost > 1e-9 && (
                <Typography variant="body2" color="warning.main" sx={{ fontWeight: 600, mt: 1 }}>{fmt(lost)} {lost === 1 ? "point" : "points"} deducted</Typography>
              )}
              {g?.feedback && <Typography variant="body2" sx={{ mt: 0.5, whiteSpace: "pre-wrap" }}>{g.feedback}</Typography>}
              {marks.length > 0 && (
                <Stack spacing={0.5} sx={{ mt: 1.5 }}>
                  {marks.map((m, position) => (
                    <Box key={position} sx={{ display: "flex", alignItems: "center", gap: 1, p: 0.75, pl: 1, borderRadius: 2, bgcolor: "action.hover",
                      opacity: pending ? 0.75 : 1, "&:hover .mark-actions": { opacity: 1 } }}>
                      {m.deducted && m.deducted > 0 ? <RemoveCircleRounded fontSize="small" color="warning" /> : <CheckCircleRounded fontSize="small" color="success" />}
                      <Box sx={{ flex: 1, minWidth: 0, cursor: "pointer" }} onClick={() => onJump(m)}>
                        <Typography variant="body2" noWrap>
                          {m.deducted && m.deducted > 0 ? <b>−{fmt(m.deducted)} </b> : null}
                          {m.part && <b>{m.part} </b>}{m.note || "Marked answer"}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" noWrap component="div">
                          {m.file.split("/").pop()}{m.textStart != null ? "" : ` · page ${m.page}`}
                        </Typography>
                      </Box>
                      <Box className="mark-actions" sx={{ opacity: 0.4, transition: "opacity .15s", display: "flex" }}>
                        <Tooltip title="Show in submission"><IconButton size="small" onClick={() => onJump(m)}><PlaceRounded fontSize="small" /></IconButton></Tooltip>
                        {!pending && canEdit && g && <Tooltip title="Edit mark and deduction"><IconButton size="small" onClick={() => onEditMark(i, position)}><EditRounded fontSize="small" /></IconButton></Tooltip>}
                      </Box>
                    </Box>
                  ))}
                </Stack>
              )}
              {g && canEdit && session.files.some((f) => f.submission === view.row.submission && (f.kind === "pdf" || f.kind === "document")) && (
                <Button size="small" startIcon={<AddCommentRounded />} sx={{ mt: 1 }} onClick={() => onAddMark(i)}>Add mark</Button>
              )}
            </Card>
          </motion.div>
        );
      })}
    </Box>
  );
}

const lineStyle: Record<LogLine["kind"], { icon: React.ReactNode; color?: string }> = {
  status: { icon: <InfoOutlined fontSize="small" />, color: "text.secondary" },
  tool: { icon: <InfoOutlined fontSize="small" />, color: "text.secondary" },
  summary: { icon: <PsychologyRounded fontSize="small" />, color: "text.secondary" },
  message: { icon: <ChatBubbleOutlineRounded fontSize="small" /> },
  question: { icon: <PlaceRounded fontSize="small" />, color: "primary.main" },
  mark: { icon: <BrushRounded fontSize="small" />, color: "info.main" },
  grade: { icon: <CheckCircleRounded fontSize="small" />, color: "success.main" },
  deduction: { icon: <RemoveCircleRounded fontSize="small" />, color: "warning.main" },
};

/** Steps show a spinner while running and a check once finished. Progress
 * lines carry no result, so the newest one is the step in flight. */
function stepIcon(line: LogLine, isLast: boolean, jobStatus: string, active: boolean) {
  let state = line.status;
  if (state === "running" && !active) state = "canceled";
  if (!state) {
    state = !isLast ? "succeeded" : active ? "running" : jobStatus === "error" ? "failed" : jobStatus === "canceled" ? "canceled" : "succeeded";
  }
  switch (state) {
    case "running": return <CircularProgress size={14} thickness={5} sx={{ m: "3px" }} />;
    case "failed": return <CancelRounded fontSize="small" color="error" />;
    case "canceled": return <DoNotDisturbOnRounded fontSize="small" color="disabled" />;
    default: return <CheckCircleRounded fontSize="small" color="success" />;
  }
}

/** Live agent activity for one hand-in. Follows new output unless scrolled up. */
export function ActivityLog({ view }: { view: RowView }) {
  const ref = useRef<HTMLDivElement>(null);
  const [follow, setFollow] = useState(true);
  const log = view.job?.log ?? [];
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!view.grading) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [view.grading]);
  useEffect(() => {
    if (follow && ref.current) ref.current.scrollTop = ref.current.scrollHeight;
  }, [log, follow]);
  const elapsed = view.job?.startedAt ? Math.round(((view.job.finishedAt || now) - view.job.startedAt) / 1000) : 0;
  if (!view.job || view.job.status === "idle") {
    return <Typography color="text.secondary" sx={{ p: 4, textAlign: "center" }}>No activity for this hand-in yet.</Typography>;
  }
  return (
    <Box sx={{ height: "100%", display: "flex", flexDirection: "column", minHeight: 0 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: "center", px: 2.5, py: 1.25, borderBottom: 1, borderColor: "divider" }}>
        <Chip size="small" label={view.job.status} color={view.job.status === "error" ? "error" : view.job.status === "done" ? "success" : "primary"} />
        {elapsed > 0 && <Typography variant="caption" color="text.secondary">{Math.floor(elapsed / 60)}:{String(elapsed % 60).padStart(2, "0")}</Typography>}
        <Box sx={{ flex: 1 }} />
        {!follow && <Button size="small" onClick={() => setFollow(true)}>Follow</Button>}
      </Stack>
      <Box ref={ref} onScroll={(e) => { const el = e.currentTarget; setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 40); }}
        sx={{ flex: 1, overflow: "auto", px: 2, py: 1.5 }}>
        {log.map((line, i) => {
          const style = lineStyle[line.kind] ?? lineStyle.status;
          const step = line.kind === "status" || line.kind === "tool";
          const icon = step ? stepIcon(line, i === log.length - 1, view.job!.status, view.grading) : style.icon;
          return (
            <motion.div key={i} initial={{ opacity: 0, x: -6 }} animate={{ opacity: 1, x: 0 }} transition={{ duration: 0.2 }}>
              <Box sx={{ display: "flex", gap: 1.25, py: 0.75, color: style.color }}>
                <Box sx={{ mt: 0.25, display: "flex" }}>{icon}</Box>
                <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word", fontStyle: line.kind === "summary" ? "italic" : undefined,
                  fontWeight: line.kind === "grade" || line.kind === "deduction" ? 600 : undefined }}>{line.text}</Typography>
              </Box>
            </motion.div>
          );
        })}
        {view.grading && <LinearProgress sx={{ my: 1.5 }} />}
      </Box>
    </Box>
  );
}

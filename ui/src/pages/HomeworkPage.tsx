import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  Alert, Badge, Box, Button, ButtonGroup, Chip, CircularProgress, IconButton, ListItemIcon, Menu, MenuItem, Tab,
  Tabs, Tooltip, Typography,
} from "@mui/material";
import ArrowBackRounded from "@mui/icons-material/ArrowBackRounded";
import FolderOpenRounded from "@mui/icons-material/FolderOpenRounded";
import PlayArrowRounded from "@mui/icons-material/PlayArrowRounded";
import StopRounded from "@mui/icons-material/StopRounded";
import IosShareRounded from "@mui/icons-material/IosShareRounded";
import RuleRounded from "@mui/icons-material/RuleRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import DataUsageRounded from "@mui/icons-material/DataUsageRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import ReplayRounded from "@mui/icons-material/ReplayRounded";
import BoltRounded from "@mui/icons-material/BoltRounded";
import { useNavigate, useParams } from "react-router-dom";
import { api } from "../api/client";
import type { Annotation } from "../api/types";
import { Page } from "../components/AppShell";
import { useOpenAssistant } from "../components/AssistantWindow";
import { useFeedback } from "../components/Feedback";
import { usePicker } from "../components/FilePicker";
import { useSettingsContext } from "../components/SettingsContext";
import { fmt, slug, today, useExportFlow } from "../components/common";
import { ActivityLog, GradePanel } from "../review/GradePanel";
import { AnnotationDialog, ExportScopeDialog, MatchDialog, RegradeDialog, ScoreDialog, SourceDialog, UsageDialog, type AnnotationTarget } from "../review/ReviewDialogs";
import { StudentQueue } from "../review/StudentQueue";
import { SubmissionViewer, type Focus } from "../review/SubmissionViewer";
import { ACTIVE, useHomeworkSession, viewRow } from "../review/useHomeworkSession";

export function HomeworkPage() {
  const { cid, hid } = useParams();
  const classId = Number(cid);
  const id = hid!;
  const navigate = useNavigate();
  const openAssistant = useOpenAssistant();
  const feedback = useFeedback();
  const pick = usePicker();
  const exportFlow = useExportFlow(pick);
  const { settings, setSettings } = useSettingsContext();
  const { session, jobs, error } = useHomeworkSession(classId, id);
  const [selected, setSelected] = useState<string | null>(null);
  const [checked, setChecked] = useState<Set<number>>(new Set());
  const [pane, setPane] = useState(0);
  const [focus, setFocus] = useState<Focus | null>(null);
  const [sourceOpen, setSourceOpen] = useState(false);
  const [scoreQ, setScoreQ] = useState<number | null>(null);
  const [markTarget, setMarkTarget] = useState<AnnotationTarget | null>(null);
  const [usageOpen, setUsageOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [regrade, setRegrade] = useState<{ indices: number[]; title: string; description?: string } | null>(null);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const [parallelMenu, setParallelMenu] = useState<HTMLElement | null>(null);
  const afterSource = useRef<null | (() => void)>(null);
  const afterMatch = useRef<null | (() => void)>(null);
  const [dismissedMatch, setDismissedMatch] = useState("");

  useEffect(() => {
    if (session && (!selected || !session.rows.some((r) => r.id === selected))) setSelected(session.rows[0]?.id ?? null);
  }, [session, selected]);

  const view = useMemo(() => {
    const row = session?.rows.find((r) => r.id === selected);
    return session && row ? viewRow(session, jobs, row) : null;
  }, [session, jobs, selected]);

  const stats = useMemo(() => {
    if (!session) return null;
    const total = session.submissions.length;
    let done = 0, active = 0, queued = 0, failed = 0;
    for (const r of session.rows) {
      if (r.queue < 0) continue;
      const j = jobs[r.queue];
      if (j && ACTIVE.has(j.status)) active++;
      else if (j?.status === "queued") queued++;
      else if (j?.status === "error") failed++;
    }
    for (const r of session.records) if (r.complete) done++;
    return { total, done, active, queued, failed };
  }, [session, jobs]);

  // Keyboard navigation between students.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!session || e.defaultPrevented || (e.target as HTMLElement).closest("input, textarea, [role=dialog], [role=menu]")) return;
      if (e.key !== "ArrowDown" && e.key !== "ArrowUp" && e.key !== "j" && e.key !== "k") return;
      const i = session.rows.findIndex((r) => r.id === selected);
      const next = session.rows[i + (e.key === "ArrowDown" || e.key === "j" ? 1 : -1)];
      if (next) { e.preventDefault(); setSelected(next.id); }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [session, selected]);

  const prepare = useCallback(async (path: string, reference: string, then?: () => void) => {
    const result = await feedback.run("Loading submissions…", () => api.setSource(classId, id, path, reference));
    if (!result) return;
    if (result.needsMatch) {
      afterMatch.current = then ?? null;
      setDismissedMatch("");
      return;
    }
    feedback.toast("Submissions ready");
    then?.();
  }, [classId, id, feedback]);

  const grade = (indices: number[], skipCompleted: boolean, instruction?: string) => {
    if (!session) return;
    const enqueue = async () => {
      const r = await feedback.run("Queuing…", () => api.grade(classId, id, indices, skipCompleted, instruction));
      if (r) {
        if (r.queued) feedback.toast(`Queued ${r.queued} ${r.queued === 1 ? "submission" : "submissions"}`);
        else feedback.toast(skipCompleted ? "Nothing to grade — every submission is complete" : "No submissions queued", "info");
      }
      setChecked(new Set());
    };
    if (session.prepared) return enqueue();
    if (session.source) return prepare(session.source, session.reference, enqueue);
    if (!skipCompleted && indices.length === 0) afterSource.current = enqueue;
    setSourceOpen(true);
  };
  const cancel = (indices: number[] = []) => feedback.run("Canceling…", () => api.cancel(classId, id, indices), indices.length ? "Canceled" : "Canceled all grading");
  const setParallel = async (n: number) => {
    setParallelMenu(null);
    if (!settings) return;
    const next = await feedback.run("Saving…", () => api.saveSettings(settings.model, n), `Grading ${n} at a time`);
    if (next) setSettings(next);
  };

  if (error) return <Page><Alert severity="error">{error}</Alert></Page>;
  if (!session || !stats) return <Box sx={{ height: "100%", display: "grid", placeItems: "center" }}><CircularProgress /></Box>;
  const hw = session.homework;
  const canEdit = !!view && !view.grading && !!view.record;
  const busy = stats.active + stats.queued > 0;
  const selectionIncludesGraded = session.rows.some((r) => checked.has(r.queue) && session.records[r.record]?.complete);
  const pdfs = view ? session.files.filter((f) => f.submission === view.row.submission && f.kind === "pdf") : [];
  const scores = new Map((view?.grades ?? []).map((g) => [g.index, g.score]));

  const saveScore = async (score: number) => {
    if (!view || scoreQ === null) return;
    const q = scoreQ;
    setScoreQ(null);
    await feedback.run("Saving score…", () => api.saveScore(classId, id, view.row.id, q, score), `Q${q + 1} set to ${fmt(score)}`);
  };
  const saveMark = async (question: number, annotation: Annotation | null, adjustScore: boolean) => {
    if (!view || !markTarget) return;
    const t = markTarget;
    setMarkTarget(null);
    await feedback.run(annotation ? "Saving mark…" : "Deleting mark…", () => api.saveAnnotation(classId, id, {
      studentId: view.row.id, index: question, position: t.position, expected: t.original, annotation, adjustScore,
    }), annotation ? (t.position < 0 ? "Mark added" : "Mark updated") : "Mark deleted");
  };
  const editMark = (question: number, position: number) => {
    const mark = view?.grades.find((g) => g.index === question)?.annotations?.[position];
    if (mark) setMarkTarget({ question, position, original: mark, file: mark.file, page: mark.page, bounds: mark.bounds });
  };
  const jump = (m: Annotation) => setFocus({ file: m.file, page: m.page, nonce: Date.now() });
  const exportGrades = (gradedOnly: boolean) => {
    setExportOpen(false);
    exportFlow(`${slug(hw.name)}_grades_${today()}.xlsx`, (path, overwrite) => api.exportHomework(classId, id, path, gradedOnly, overwrite));
  };
  const sourceName = session.source ? session.source.split(/[\\/]/).filter(Boolean).pop() : "";
  const backTo = classId ? `/classes/${classId}` : "/";

  return (
    <Page full>
      <Box sx={{ px: 2.5, py: 1.5, display: "flex", alignItems: "center", gap: 1.5, borderBottom: 1, borderColor: "divider", flexWrap: "wrap" }}>
        <IconButton onClick={() => navigate(backTo)}><ArrowBackRounded /></IconButton>
        <Box sx={{ minWidth: 0, mr: 1 }}>
          <Typography variant="h6" noWrap>{hw.name}</Typography>
          <Typography variant="caption" color="text.secondary" noWrap component="div">
            {session.class?.label ?? "Legacy workspace"} · {hw.questions.length} questions · {fmt(hw.totalPoints)} pts{hw.groupWork ? " · group work" : ""}
          </Typography>
        </Box>
        <Tooltip title={session.source || "Choose the submissions to grade"}>
          <Chip icon={<FolderOpenRounded />} label={sourceName ? `${sourceName} · ${stats.total} hand-ins` : "Choose submissions"} onClick={() => setSourceOpen(true)}
            color={session.source ? "default" : "primary"} variant={session.source ? "outlined" : "filled"} disabled={busy} />
        </Tooltip>
        <Chip size="small" label={`${stats.done} graded`} color="success" variant="outlined" />
        {stats.active > 0 && <Chip size="small" icon={<CircularProgress size={12} color="inherit" />} label={`${stats.active} grading`} color="primary" />}
        {stats.queued > 0 && <Chip size="small" label={`${stats.queued} queued`} />}
        {stats.failed > 0 && <Chip size="small" label={`${stats.failed} failed`} color="error" />}
        <Box sx={{ flex: 1 }} />
        <Tooltip title="Submissions graded in parallel">
          <Button size="small" startIcon={<BoltRounded />} onClick={(e) => setParallelMenu(e.currentTarget)}>{session.concurrency} parallel</Button>
        </Tooltip>
        {busy ? (
          <Button variant="contained" color="error" startIcon={<StopRounded />} onClick={() => cancel()}>Stop all</Button>
        ) : checked.size > 0 ? (
          <Button variant="contained" startIcon={selectionIncludesGraded ? <ReplayRounded /> : <PlayArrowRounded />}
            aria-haspopup={selectionIncludesGraded ? "dialog" : undefined} onClick={() => {
              if (selectionIncludesGraded) setRegrade({ indices: [...checked], title: `Regrade ${checked.size} selected` });
              else grade([...checked], false);
            }}>{selectionIncludesGraded ? "Regrade" : "Grade"} {checked.size} selected</Button>
        ) : (
          <ButtonGroup variant="contained" disableElevation sx={{ borderRadius: 99, "& .MuiButton-root": { borderRadius: 99 } }}>
            <Button startIcon={<PlayArrowRounded />} onClick={() => grade([], true)} disabled={stats.total === 0 && !!session.source}>Grade ungraded</Button>
          </ButtonGroup>
        )}
        <Button variant="outlined" startIcon={<IosShareRounded />} onClick={() => setExportOpen(true)}>Export</Button>
        <IconButton aria-label="Homework actions" aria-haspopup="menu" onClick={(e) => setMenu(e.currentTarget)}><MoreVertRounded /></IconButton>
      </Box>
      <Menu anchorEl={parallelMenu} open={!!parallelMenu} onClose={() => setParallelMenu(null)}>
        {[1, 2, 3, 4, 6, 8, 12, 16].map((n) => <MenuItem key={n} selected={n === session.concurrency} onClick={() => setParallel(n)}>{n} at a time</MenuItem>)}
      </Menu>
      <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
        <MenuItem aria-haspopup="dialog" onClick={() => { setMenu(null); setRegrade({ indices: [], title: "Regrade every submission" }); }} disabled={busy}>
          <ListItemIcon><ReplayRounded fontSize="small" /></ListItemIcon>Regrade every submission
        </MenuItem>
        <MenuItem onClick={() => navigate(`/classes/${classId}/homeworks/${encodeURIComponent(id)}/rubric`)}><ListItemIcon><RuleRounded fontSize="small" /></ListItemIcon>Edit rubric</MenuItem>
        <MenuItem onClick={() => { setMenu(null); setUsageOpen(true); }}><ListItemIcon><DataUsageRounded fontSize="small" /></ListItemIcon>Model usage</MenuItem>
        <MenuItem aria-haspopup="dialog" onClick={() => { setMenu(null); openAssistant(); }}><ListItemIcon><AutoAwesomeRounded fontSize="small" /></ListItemIcon>Ask the assistant</MenuItem>
      </Menu>
      {session.source && !session.prepared && stats.total > 0 && (
        <Alert severity="info" sx={{ borderRadius: 0 }} action={<Button color="inherit" size="small" onClick={() => prepare(session.source, session.reference)}>Confirm submissions</Button>}>
          Showing files from {sourceName}. Confirm the submissions to match them to the roster before grading.
        </Alert>
      )}
      <Box sx={{ flex: 1, minHeight: 0, display: "grid", gridTemplateColumns: "300px minmax(0, 1fr) 400px" }}>
        <Box sx={{ borderRight: 1, borderColor: "divider", minHeight: 0 }}>
          <StudentQueue session={session} jobs={jobs} selected={selected} onSelect={setSelected} checked={checked}
            onCheck={(q, on) => setChecked((s) => { const n = new Set(s); if (on) n.add(q); else n.delete(q); return n; })}
            onGrade={({ row, record }) => {
              if (record?.complete) {
                setRegrade({ indices: [row.queue], title: `Regrade ${row.name || row.displayId || "submission"}`,
                  description: hw.groupWork ? "This will regrade the shared submission for all group members." : undefined });
              } else grade([row.queue], false);
            }} onCancel={(q) => cancel([q])} />
        </Box>
        <Box sx={{ minHeight: 0, minWidth: 0 }}>
          {view ? (
            <SubmissionViewer session={session} view={view} focus={focus} canEdit={canEdit && pdfs.length > 0 && view.grades.length > 0}
              onEditMark={(m) => editMark(m.question, m.position)} onNewMark={setMarkTarget} onChooseSource={() => setSourceOpen(true)} />
          ) : (
            <Box sx={{ height: "100%", display: "grid", placeItems: "center", color: "text.secondary", textAlign: "center", p: 4 }}>
              <Box>
                <FolderOpenRounded sx={{ fontSize: 56, opacity: 0.5 }} />
                <Typography variant="h6" color="text.primary">No students yet</Typography>
                <Typography sx={{ mt: 1 }}>Choose the submissions folder to start grading.</Typography>
                <Button variant="contained" sx={{ mt: 2 }} onClick={() => setSourceOpen(true)}>Choose submissions…</Button>
              </Box>
            </Box>
          )}
        </Box>
        <Box sx={{ borderLeft: 1, borderColor: "divider", minHeight: 0, display: "flex", flexDirection: "column" }}>
          <Tabs value={pane} onChange={(_, v) => setPane(v)} variant="fullWidth" sx={{ borderBottom: 1, borderColor: "divider" }}>
            <Tab label="Grades" />
            <Tab label={<Badge color="primary" variant="dot" invisible={!view?.grading}>Activity</Badge>} />
          </Tabs>
          <Box sx={{ flex: 1, minHeight: 0, overflow: pane === 0 ? "auto" : "hidden" }}>
            {view && pane === 0 && (
              <>
                <Box sx={{ px: 2.5, pt: 2 }}>
                  <Typography variant="h6" noWrap>{view.row.name}</Typography>
                  <Typography variant="caption" color="text.secondary">{view.row.displayId}</Typography>
                </Box>
                <GradePanel session={session} view={view} canEdit={canEdit} onEditScore={setScoreQ} onJump={jump} onEditMark={editMark}
                  onAddMark={(q) => setMarkTarget({ question: q, position: -1, original: null, file: pdfs[0]?.key ?? "", page: 1 })} />
              </>
            )}
            {view && pane === 1 && <ActivityLog view={view} />}
          </Box>
        </Box>
      </Box>

      <SourceDialog open={sourceOpen} session={session} onClose={() => { afterSource.current = null; setSourceOpen(false); }}
        onSubmit={(path, reference) => {
          const then = afterSource.current;
          afterSource.current = null;
          setSourceOpen(false);
          prepare(path, reference, then ?? undefined);
        }} />
      {session.match && JSON.stringify(session.match.unresolved) !== dismissedMatch && (
        <MatchDialog session={session} onClose={() => { afterMatch.current = null; setDismissedMatch(JSON.stringify(session.match!.unresolved)); }}
          onConfirm={async (matches) => {
            const ok = await feedback.run("Preparing homework…", () => api.confirmSource(classId, id, matches).then(() => true), "Submissions ready");
            if (ok) { const then = afterMatch.current; afterMatch.current = null; then?.(); }
          }} />
      )}
      {view && scoreQ !== null && (
        <ScoreDialog open title={`Q${scoreQ + 1} · ${hw.questions[scoreQ].title}`} subtitle={view.row.name}
          score={scores.get(scoreQ) ?? 0} max={hw.questions[scoreQ].totalPoints} onClose={() => setScoreQ(null)} onSave={saveScore} />
      )}
      <AnnotationDialog target={markTarget} session={session} pdfs={pdfs} scores={scores} onClose={() => setMarkTarget(null)}
        onSave={(q, a, adjust) => saveMark(q, a, adjust)} onDelete={(adjust) => markTarget && saveMark(markTarget.question!, null, adjust)} />
      <UsageDialog open={usageOpen} session={session} onClose={() => setUsageOpen(false)} />
      <ExportScopeDialog open={exportOpen} onClose={() => setExportOpen(false)} onExport={exportGrades} />
      {regrade && <RegradeDialog title={regrade.title} description={regrade.description} onClose={() => setRegrade(null)}
        onRegrade={(instruction) => { setRegrade(null); grade(regrade.indices, false, instruction); }} />}
    </Page>
  );
}

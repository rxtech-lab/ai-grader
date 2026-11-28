import { useCallback, useEffect, useState } from "react";
import {
  Box, Button, Card, CardActionArea, Chip, IconButton, ListItemIcon, Menu, MenuItem, Skeleton, Stack, Tab, Tabs,
  Tooltip, Typography,
} from "@mui/material";
import ArrowBackRounded from "@mui/icons-material/ArrowBackRounded";
import AddRounded from "@mui/icons-material/AddRounded";
import FileOpenRounded from "@mui/icons-material/FileOpenRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import EditRounded from "@mui/icons-material/EditRounded";
import GroupAddRounded from "@mui/icons-material/GroupAddRounded";
import DeleteOutlineRounded from "@mui/icons-material/DeleteOutlineRounded";
import IosShareRounded from "@mui/icons-material/IosShareRounded";
import DriveFileRenameOutlineRounded from "@mui/icons-material/DriveFileRenameOutlineRounded";
import RuleRounded from "@mui/icons-material/RuleRounded";
import AssignmentRounded from "@mui/icons-material/AssignmentRounded";
import GroupsRounded from "@mui/icons-material/GroupsRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import { AnimatePresence } from "motion/react";
import { useNavigate, useParams } from "react-router-dom";
import { api, errorText } from "../api/client";
import type { ClassInfo, Homework, Report, Student } from "../api/types";
import { EmptyState, Page, PageHeader, Reveal } from "../components/AppShell";
import { ClassDialog } from "../components/ClassDialog";
import { useOpenAssistant } from "../components/AssistantWindow";
import { useFeedback } from "../components/Feedback";
import { usePicker } from "../components/FilePicker";
import { StudentTable } from "../components/StudentTable";
import { fmt, PromptDialog, ReportTable, ScoreBar, slug, today, useExportFlow } from "../components/common";

type Workspace = { class: ClassInfo; homeworks: { homework: Homework; graded: number }[] };

export function ClassPage() {
  const { cid } = useParams();
  const classId = Number(cid);
  const navigate = useNavigate();
  const openAssistant = useOpenAssistant();
  const feedback = useFeedback();
  const pick = usePicker();
  const exportFlow = useExportFlow(pick);
  const [data, setData] = useState<Workspace | null>(null);
  const [tab, setTab] = useState(0);
  const [students, setStudents] = useState<Student[] | null>(null);
  const [report, setReport] = useState<Report | null>(null);
  const [editing, setEditing] = useState(false);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const [hwMenu, setHwMenu] = useState<{ anchor: HTMLElement; hw: Homework } | null>(null);
  const [renaming, setRenaming] = useState<Homework | null>(null);

  const load = useCallback(() => {
    api.classWorkspace(classId).then(setData).catch((err) => feedback.toast(errorText(err), "error"));
  }, [classId, feedback]);
  const loadStudents = useCallback(() => {
    api.classStudents(classId).then(setStudents).catch((err) => feedback.toast(errorText(err), "error"));
  }, [classId, feedback]);
  const loadReport = useCallback(() => {
    api.classReport(classId).then(setReport).catch((err) => feedback.toast(errorText(err), "error"));
  }, [classId, feedback]);
  useEffect(load, [load]);
  useEffect(() => {
    if (tab === 1) loadStudents();
    if (tab === 2) loadReport();
  }, [tab, loadStudents, loadReport]);

  const c = data?.class;
  const importRubric = async () => {
    const path = await pick({ title: "Import homework rubric", mode: "file", extensions: [".yaml", ".yml", ".json"] });
    if (!path) return;
    const hw = await feedback.run("Importing homework…", () => api.importHomework(classId, path), "Homework imported");
    if (hw) load();
  };
  const importRoster = async () => {
    setMenu(null);
    const path = await pick({ title: "Import roster CSV", mode: "file", extensions: [".csv"] });
    if (!path) return;
    const saved = await feedback.run("Importing class roster…", () => api.importRoster(classId, path), (x) => `Roster imported · ${x.size} students`);
    if (saved) { load(); loadStudents(); }
  };
  const deleteClass = async () => {
    setMenu(null);
    if (!c) return;
    const ok = await feedback.confirm({ title: `Delete ${c.label}?`, message: "This deletes the class, its roster and all of its homework grades.", confirm: "Delete class", destructive: true });
    if (!ok) return;
    const done = await feedback.run("Deleting class…", () => api.deleteClass(classId).then(() => true), "Class deleted");
    if (done) navigate("/");
  };
  const exportClass = () => c && exportFlow(`${slug(c.label)}_grades_${today()}.xlsx`, (path, overwrite) =>
    api.writeReport({ classIds: [classId], rosterOnly: false, homeworkIds: [], normalize: [] }, path, overwrite));
  const deleteHomework = async (hw: Homework) => {
    setHwMenu(null);
    const ok = await feedback.confirm({ title: `Delete ${hw.name}?`, message: "The homework and its grades are hidden from the gradebook. Use a new ID to grade it again.", confirm: "Delete", destructive: true });
    if (!ok) return;
    const done = await feedback.run("Deleting homework…", () => api.deleteHomework(classId, hw.id).then(() => true), "Homework deleted");
    if (done) load();
  };
  const rename = async (name: string) => {
    if (!renaming) return;
    const hw = renaming;
    setRenaming(null);
    const done = await feedback.run("Renaming homework…", () => api.renameHomework(classId, hw.id, name).then(() => true), "Homework renamed");
    if (done) load();
  };

  return (
    <Page>
      <PageHeader
        back={<IconButton onClick={() => navigate("/")} sx={{ mt: 0.5 }}><ArrowBackRounded /></IconButton>}
        title={c ? c.name || c.label : <Skeleton width={320} />}
        subtitle={c && (
          <Stack sx={{ alignItems: "center" }} direction="row" spacing={1} component="span">
            <span>{c.courseNumber} · {c.term} {c.year}</span>
            <Chip size="small" icon={<GroupsRounded />} label={`${c.size} students`} />
          </Stack>
        )}
        actions={<>
          <Button startIcon={<AutoAwesomeRounded />} aria-haspopup="dialog" onClick={openAssistant}>Ask assistant</Button>
          <Button variant="outlined" startIcon={<IosShareRounded />} onClick={exportClass}>Export grades</Button>
          <IconButton onClick={(e) => setMenu(e.currentTarget)}><MoreVertRounded /></IconButton>
        </>}
      />
      <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}>
        <MenuItem onClick={() => { setMenu(null); setEditing(true); }}><ListItemIcon><EditRounded fontSize="small" /></ListItemIcon>Edit class</MenuItem>
        <MenuItem onClick={importRoster}><ListItemIcon><GroupAddRounded fontSize="small" /></ListItemIcon>Import roster CSV</MenuItem>
        <MenuItem onClick={deleteClass} sx={{ color: "error.main" }}><ListItemIcon><DeleteOutlineRounded fontSize="small" color="error" /></ListItemIcon>Delete class</MenuItem>
      </Menu>
      <Tabs value={tab} onChange={(_, v) => setTab(v)} sx={{ mb: 3, borderBottom: 1, borderColor: "divider" }}>
        <Tab label="Homework" />
        <Tab label="Students" />
        <Tab label="Grades" />
      </Tabs>

      {tab === 0 && (
        <>
          <Stack direction="row" spacing={1} sx={{ mb: 2 }}>
            <Button variant="contained" startIcon={<AddRounded />} onClick={() => navigate(`/classes/${classId}/new-homework`)}>New homework</Button>
            <Button variant="outlined" startIcon={<FileOpenRounded />} onClick={importRubric}>Import rubric</Button>
          </Stack>
          {!data ? <Skeleton variant="rounded" height={120} /> : data.homeworks.length === 0 ? (
            <EmptyState icon={<AssignmentRounded />} title="No homework in this class" body="Create a rubric, or import one from YAML or JSON." />
          ) : (
            <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(320px, 1fr))", gap: 2 }}>
              <AnimatePresence>
                {data.homeworks.map(({ homework: hw, graded }, i) => (
                  <Reveal key={hw.id} index={i}>
                    <Card sx={{ position: "relative", "&:hover": { boxShadow: 6, transform: "translateY(-2px)" } }}>
                      <CardActionArea onClick={() => navigate(`/classes/${classId}/homeworks/${encodeURIComponent(hw.id)}`)} sx={{ p: 2.5, pr: 6 }}>
                        <Stack direction="row" spacing={1} sx={{ alignItems: "center", mb: 1 }}>
                          <Typography variant="overline" color="text.secondary">{hw.id}</Typography>
                          {hw.groupWork && <Chip size="small" label="Group" color="secondary" />}
                        </Stack>
                        <Typography variant="h6" sx={{ mb: 1.5 }}>{hw.name}</Typography>
                        <Stack direction="row" sx={{ justifyContent: "space-between", mb: 0.75 }}>
                          <Typography variant="body2" color="text.secondary">{hw.questions.length} questions · {fmt(hw.totalPoints)} points</Typography>
                          <Typography sx={{ fontWeight: 600 }} variant="body2">{graded}{c?.size ? ` / ${c.size}` : ""} graded</Typography>
                        </Stack>
                        <ScoreBar progress score={graded} total={Math.max(c?.size || graded, 1)} />
                      </CardActionArea>
                      <IconButton sx={{ position: "absolute", top: 8, right: 8 }} onClick={(e) => setHwMenu({ anchor: e.currentTarget, hw })}><MoreVertRounded /></IconButton>
                    </Card>
                  </Reveal>
                ))}
              </AnimatePresence>
            </Box>
          )}
        </>
      )}
      {tab === 1 && (students ? <StudentTable students={students} onChanged={() => { loadStudents(); load(); }} /> : <Skeleton variant="rounded" height={320} />)}
      {tab === 2 && (report ? (
        <>
          <Stack direction="row" sx={{ justifyContent: "flex-end", mb: -6 }}>
            <Tooltip title="Export these rows"><Button startIcon={<IosShareRounded />} onClick={exportClass}>Export</Button></Tooltip>
          </Stack>
          <ReportTable report={report} maxHeight={640} />
        </>
      ) : <Skeleton variant="rounded" height={320} />)}

      <Menu anchorEl={hwMenu?.anchor} open={!!hwMenu} onClose={() => setHwMenu(null)}>
        <MenuItem onClick={() => { navigate(`/classes/${classId}/homeworks/${encodeURIComponent(hwMenu!.hw.id)}/rubric`); }}><ListItemIcon><RuleRounded fontSize="small" /></ListItemIcon>Edit rubric</MenuItem>
        <MenuItem onClick={() => { setRenaming(hwMenu!.hw); setHwMenu(null); }}><ListItemIcon><DriveFileRenameOutlineRounded fontSize="small" /></ListItemIcon>Rename</MenuItem>
        <MenuItem onClick={() => deleteHomework(hwMenu!.hw)} sx={{ color: "error.main" }}><ListItemIcon><DeleteOutlineRounded fontSize="small" color="error" /></ListItemIcon>Delete</MenuItem>
      </Menu>
      <PromptDialog open={!!renaming} title="Rename homework" label="Homework name" initial={renaming?.name} onClose={() => setRenaming(null)} onSubmit={rename} />
      <ClassDialog open={editing} existing={c} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); load(); }} />
    </Page>
  );
}

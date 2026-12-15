import { useEffect, useRef, useState } from "react";
import {
  Alert, Box, Button, Card, Chip, Dialog, DialogActions, DialogContent, DialogTitle, List, ListItemButton, ListItemText,
  Menu, MenuItem, Stack, Typography,
} from "@mui/material";
import IosShareRounded from "@mui/icons-material/IosShareRounded";
import BookmarkAddRounded from "@mui/icons-material/BookmarkAddRounded";
import BookmarksRounded from "@mui/icons-material/BookmarksRounded";
import RestartAltRounded from "@mui/icons-material/RestartAltRounded";
import TableViewRounded from "@mui/icons-material/TableViewRounded";
import { AnimatePresence, motion } from "motion/react";
import { api, errorText } from "../api/client";
import type { ChatMessage, ExportPlan, Report, SavedExport } from "../api/types";
import { Page } from "../components/AppShell";
import { Bubble, Composer, TypingDots } from "../components/ChatParts";
import { useFeedback } from "../components/Feedback";
import { useChatSelection } from "../components/ChatModelPicker";
import { PromptDialog, ReportTable, slug, today } from "../components/common";

const examples = [
  "2027 Fall MSBD5016 grades with HW2 normalized to a maximum of 10",
  "Roster of every Spring 2027 class",
  "All homework grades for MSBD5017",
  "MSBD5016 gradebook with one row per student, plus a sheet per homework",
];

/** Conversational export builder: the agent drafts a plan and the report is built locally. */
export function ExportChatPage() {
  const feedback = useFeedback();
  const picker = useChatSelection("export");
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [draft, setDraft] = useState<{ plan: ExportPlan; report: Report; name: string } | null>(null);
  const [saving, setSaving] = useState(false);
  const [savedList, setSavedList] = useState<SavedExport[] | null>(null);
  const [exportMenu, setExportMenu] = useState<HTMLElement | null>(null);
  const chatEnd = useRef<HTMLDivElement>(null);

  useEffect(() => { chatEnd.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }); }, [messages, busy]);

  const send = async (text = input) => {
    if (!text.trim() || busy || !picker.available) return;
    const next: ChatMessage[] = [...messages, { role: "user", text: text.trim() }];
    setMessages(next);
    setInput("");
    setBusy(true);
    try {
      const reply = await api.exportChat(next, draft?.plan ?? null, picker.selection);
      setMessages([...next, { role: "assistant", text: reply.message }]);
      if (reply.plan && reply.report) setDraft({ plan: reply.plan, report: reply.report, name: "" });
    } catch (err) {
      setMessages([...next, { role: "assistant", text: `⚠️ ${errorText(err)}` }]);
    } finally {
      setBusy(false);
    }
  };

  const openSaved = async () => {
    const list = await feedback.run("Loading saved exports…", api.savedExports);
    if (list) setSavedList(list);
  };
  const loadSaved = async (s: SavedExport) => {
    setSavedList(null);
    const report = await feedback.run("Opening export…", () => api.exportReport(s.plan));
    if (!report) return;
    setDraft({ plan: s.plan, report, name: s.name });
    setMessages([{ role: "assistant", text: `Loaded **${s.name}**. Ask for changes or export it.` }]);
  };
  const save = async (name: string) => {
    setSaving(false);
    if (!draft) return;
    const saved = await feedback.run("Saving export recipe…", () => api.saveExport(name, draft.plan), (s) => `Saved ${s.name}`);
    if (saved) setDraft({ ...draft, name: saved.name });
  };
  const sheets = draft?.report.sheets ?? [];
  const doExport = async (format: "csv" | "xlsx", sheet?: number) => {
    setExportMenu(null);
    if (!draft) return;
    const suffix = sheet !== undefined && sheets.length > 1 ? `_${slug(sheets[sheet]?.name ?? "") || `sheet_${sheet + 1}`}` : "";
    const name = `${slug(draft.name) || "custom_export"}${suffix}_${today()}`;
    const file = await feedback.run("Preparing download…", () => api.prepareDownload(draft.plan, name, format, sheet));
    if (!file) return;
    const link = document.createElement("a");
    link.href = file.url;
    link.download = "";
    document.body.append(link);
    link.click();
    link.remove();
    feedback.toast("Download started");
  };

  return (
    <Page full>
      <Stack direction="row" useFlexGap sx={{ alignItems: "center", flexWrap: "wrap", flexShrink: 0, px: 3, py: 2 }}>
        <Box sx={{ flex: 1 }}>
          <Typography variant="h5">Export chat</Typography>
          <Typography variant="body2" color="text.secondary">Describe the grades or roster you need. The agent never sees student data.</Typography>
        </Box>
        <Button startIcon={<BookmarksRounded />} onClick={openSaved}>Saved</Button>
        <Button startIcon={<RestartAltRounded />} onClick={() => { setMessages([]); setDraft(null); }} disabled={busy}>New</Button>
      </Stack>
      <Box sx={{
        flex: 1, minHeight: 0, display: "grid", overflowY: { xs: "auto", md: "hidden" },
        gridTemplateColumns: { xs: "minmax(0, 1fr)", md: "minmax(0, 1fr) minmax(0, 1.25fr)" },
        gridTemplateRows: { xs: "max-content max-content", md: "minmax(0, 1fr)" },
      }}>
        <Box role="region" aria-label="Export conversation" tabIndex={0} sx={{
          minWidth: 0, minHeight: 0, display: "flex", flexDirection: "column", overflowY: { md: "auto" },
          borderRight: { md: 1 }, borderColor: "divider",
        }}>
          <Box sx={{ flex: "1 0 auto", px: 3, py: 1 }}>
            {picker.ready && !picker.available && <Alert severity="warning">{picker.displayName(picker.selection.agent)} is unavailable for export chat.</Alert>}
            {messages.length === 0 && (
              <Box sx={{ textAlign: "center", py: 6 }}>
                <Typography color="text.secondary" sx={{ mb: 2 }}>Try one of these</Typography>
                <Stack sx={{ alignItems: "center" }} spacing={1}>
                  {examples.map((e) => <Chip key={e} label={e} disabled={busy || !picker.available} onClick={() => send(e)} variant="outlined" sx={{ maxWidth: "100%" }} />)}
                </Stack>
              </Box>
            )}
            {messages.map((m, i) => <Bubble key={i} role={m.role} markdown={m.role === "assistant" ? m.text : undefined}>{m.role === "user" ? m.text : null}</Bubble>)}
            {busy && <Bubble role="assistant"><TypingDots /></Bubble>}
          </Box>
          <Box sx={{ position: "sticky", bottom: 0, zIndex: 1, flexShrink: 0, p: 2, pointerEvents: "none",
            "& > .MuiPaper-root": { boxShadow: 6, pointerEvents: "auto" },
          }}>
            <Composer value={input} onChange={setInput} onSend={() => send()} busy={busy} picker={picker} placeholder="Describe or refine an export" />
          </Box>
          {messages.length > 0 && <Box ref={chatEnd} />}
        </Box>
        <Box role="region" aria-label="Export preview" sx={{ minWidth: 0, minHeight: 0, p: 3, pt: 1 }}>
          <AnimatePresence mode="wait">
            {draft ? (
              <Box component={motion.div} key="draft" initial={{ opacity: 0, x: 16 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0 }}
                sx={{ display: "flex", flexDirection: "column", maxHeight: { xs: "80dvh", md: "100%" } }}>
                <Card sx={{ flexShrink: 0, p: 2.5, mb: 2 }}>
                  <Stack sx={{ alignItems: "center", flexWrap: "wrap" }} direction="row" spacing={2} useFlexGap>
                    <Box sx={{ flex: 1 }}>
                      <Typography variant="overline" color="text.secondary">{draft.report.rosterOnly ? "Roster draft" : "Grade draft"}</Typography>
                      <Typography variant="h6">{draft.name || "Custom export"}</Typography>
                      <Stack direction="row" spacing={1} useFlexGap sx={{ mt: 1, flexWrap: "wrap" }}>
                        {sheets.length > 1
                          ? <Chip size="small" color="primary" label={`${sheets.length} sheets`} />
                          : <Chip size="small" label={`${sheets[0]?.cells.length ?? draft.report.rows.length} rows`} />}
                        <Chip size="small" label={`${draft.plan.classIds.length} ${draft.plan.classIds.length === 1 ? "class" : "classes"}`} />
                        {draft.plan.normalize.length > 0 && <Chip size="small" color="info" label={`${draft.plan.normalize.length} normalized`} />}
                      </Stack>
                    </Box>
                    <Button startIcon={<BookmarkAddRounded />} onClick={() => setSaving(true)}>Save recipe</Button>
                    <Button variant="contained" startIcon={<IosShareRounded />} aria-haspopup="menu"
                      aria-expanded={!!exportMenu} aria-controls={exportMenu ? "export-format" : undefined}
                      onClick={(e) => setExportMenu(e.currentTarget)}>Export</Button>
                  </Stack>
                </Card>
                <ReportTable report={draft.report} maxHeight={null} />
              </Box>
            ) : (
              <motion.div key="empty" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
                <Box sx={{ py: 6, display: "grid", placeItems: "center", color: "text.secondary", textAlign: "center" }}>
                  <Box>
                    <TableViewRounded sx={{ fontSize: 64, opacity: 0.4 }} />
                    <Typography variant="h6" color="text.primary">The draft appears here</Typography>
                    <Typography sx={{ maxWidth: 380, mt: 1 }}>Preview every row before exporting to CSV or Excel, and save the recipe to reuse it.</Typography>
                  </Box>
                </Box>
              </motion.div>
            )}
          </AnimatePresence>
        </Box>
      </Box>
      <Menu id="export-format" anchorEl={exportMenu} open={!!exportMenu} onClose={() => setExportMenu(null)}>
        <MenuItem onClick={() => doExport("xlsx")}>{sheets.length > 1 ? `Download Excel workbook (${sheets.length} sheets)` : "Download Excel (.xlsx)"}</MenuItem>
        {sheets.length > 1
          ? sheets.map((s, i) => <MenuItem key={i} onClick={() => doExport("csv", i)}>Download CSV of {s.name}</MenuItem>)
          : <MenuItem onClick={() => doExport("csv")}>Download CSV (.csv)</MenuItem>}
      </Menu>
      <PromptDialog open={saving} title="Save export recipe" label="Export name" initial={draft?.name} onClose={() => setSaving(false)} onSubmit={save} />
      <Dialog open={!!savedList} onClose={() => setSavedList(null)} maxWidth="xs" fullWidth>
        <DialogTitle>Saved exports</DialogTitle>
        <DialogContent>
          {savedList?.length === 0 && <Typography color="text.secondary">No saved export recipes.</Typography>}
          <List>
            {savedList?.map((s) => (
              <ListItemButton key={s.id} onClick={() => loadSaved(s)}>
                <ListItemText primary={s.name} secondary={`${s.plan.rosterOnly ? "Roster" : "Grades"} · ${s.plan.classIds.length} classes${s.plan.sheets?.length ? ` · ${s.plan.sheets.length + 1} sheets` : ""}`} />
              </ListItemButton>
            ))}
          </List>
        </DialogContent>
        <DialogActions><Button onClick={() => setSavedList(null)}>Close</Button></DialogActions>
      </Dialog>
    </Page>
  );
}

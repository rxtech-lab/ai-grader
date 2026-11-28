import { useEffect, useRef, useState, type HTMLAttributes, type ReactNode } from "react";
import { Alert, Box, Button, Chip, Collapse, IconButton, Stack, Tooltip, Typography } from "@mui/material";
import RestartAltRounded from "@mui/icons-material/RestartAltRounded";
import BuildRounded from "@mui/icons-material/BuildRounded";
import PsychologyRounded from "@mui/icons-material/PsychologyRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import CloseRounded from "@mui/icons-material/CloseRounded";
import { errorText, streamChat } from "../api/client";
import type { ChatAgent, ChatMessage } from "../api/types";
import { Composer, MessageMarkdown, TypingDots } from "./ChatParts";
import { agentNames, useChatSelection } from "./ChatModelPicker";

interface Turn extends ChatMessage {
  agent?: ChatAgent;
  tools?: string[];
  reasoning?: string;
  error?: boolean;
}

const examples = [
  "Which students lost the most points on the latest homework?",
  "Summarize common mistakes in HW1 feedback",
  "Draft a rubric for a 4-question smart contract assignment",
];

export function AssistantChat({ historyKey, context, scopeLabel, placeholder = "Ask about classes, grades, or rubrics", moveHandle, resizeHandle, onClearContext, onClose }: {
  historyKey: string; context: string; scopeLabel?: string; placeholder?: string;
  moveHandle?: HTMLAttributes<HTMLDivElement>; resizeHandle?: ReactNode; onClearContext?: () => void; onClose?: () => void;
}) {
  const picker = useChatSelection("assistant");
  const [turns, setTurns] = useState<Turn[]>(() => {
    const saved: Turn[] = JSON.parse(sessionStorage.getItem(historyKey) || "[]");
    return saved.map((turn) => turn.role === "assistant" && !turn.text ? { ...turn, text: "_Stopped._" } : turn);
  });
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [showReasoning, setShowReasoning] = useState<number | null>(null);
  const abort = useRef<AbortController | null>(null);
  const scroller = useRef<HTMLDivElement>(null);
  useEffect(() => { sessionStorage.setItem(historyKey, JSON.stringify(turns)); }, [historyKey, turns]);
  useEffect(() => { scroller.current?.scrollTo({ top: scroller.current.scrollHeight }); }, [turns]);
  useEffect(() => () => abort.current?.abort(), []);

  const send = async (text = input) => {
    if (!text.trim() || busy || !picker.available) return;
    const history: Turn[] = [...turns, { role: "user", text: text.trim() }];
    setTurns([...history, { role: "assistant", text: "", tools: [], agent: picker.selection.agent }]);
    setInput("");
    setBusy(true);
    const controller = new AbortController();
    abort.current = controller;
    const patch = (fn: (t: Turn) => Turn) => setTurns((all) => [...all.slice(0, -1), fn(all[all.length - 1])]);
    try {
      await streamChat(history.filter((t) => !t.error).map(({ role, text }) => ({ role, text })), context, picker.selection, (e) => {
        if (e.type === "delta") patch((t) => ({ ...t, text: t.text + e.text }));
        else if (e.type === "reasoning") patch((t) => ({ ...t, reasoning: (t.reasoning ?? "") + e.text }));
        else if (e.type === "tool") patch((t) => ({ ...t, tools: [...(t.tools ?? []), e.text] }));
        else if (e.type === "done") patch((t) => ({ ...t, text: e.text || t.text }));
        else if (e.type === "error") patch((t) => ({ ...t, text: (t.text ? t.text + "\n\n" : "") + "⚠️ " + e.error, error: !t.text }));
      }, controller.signal);
    } catch (err) {
      if (!controller.signal.aborted) patch((t) => ({ ...t, text: "⚠️ " + errorText(err), error: true }));
      else patch((t) => ({ ...t, text: t.text || "_Stopped._" }));
    } finally {
      setBusy(false);
      abort.current = null;
    }
  };

  return (
    <Box sx={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column", maxWidth: onClose ? undefined : 920, width: "100%", mx: "auto" }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: "center", px: onClose ? 2 : 3, py: 2, borderBottom: onClose ? 1 : 0, borderColor: "divider" }}>
        {resizeHandle}
        <Box {...moveHandle} sx={{ flex: 1, minWidth: 0, ...(moveHandle && {
          alignSelf: "stretch", display: "flex", flexDirection: "column", justifyContent: "center",
          cursor: "grab", touchAction: "none", userSelect: "none", "&:active": { cursor: "grabbing" },
        }) }}>
          <Typography variant={onClose ? "h6" : "h5"}>Assistant</Typography>
          <Typography variant="body2" color="text.secondary" noWrap title={scopeLabel}>{scopeLabel || "Ask about classes, rubrics, and grades."}</Typography>
        </Box>
        {onClose ? <>
          <Tooltip title="New chat"><span><IconButton aria-label="New chat" disabled={busy || turns.length === 0} onClick={() => setTurns([])}><RestartAltRounded /></IconButton></span></Tooltip>
          <Tooltip title="Close assistant"><IconButton aria-label="Close assistant" onClick={onClose}><CloseRounded /></IconButton></Tooltip>
        </> : (
          <Button startIcon={<RestartAltRounded />} disabled={busy || turns.length === 0} onClick={() => setTurns([])}>New chat</Button>
        )}
      </Stack>
      <Box ref={scroller} sx={{ flex: 1, minHeight: 0, overflow: "auto", px: onClose ? 2 : 3, py: 1 }}>
        {picker.ready && !picker.available && <Alert severity="warning">{agentNames[picker.selection.agent]} is unavailable.</Alert>}
        {turns.length === 0 && (
          <Box sx={{ textAlign: "center", py: onClose ? 4 : 8 }}>
            <AutoAwesomeRounded color="primary" sx={{ fontSize: onClose ? 32 : 48, mb: 1 }} />
            <Typography variant="h6">{scopeLabel ? "What would you like to know?" : "How can I help with grading?"}</Typography>
            {!scopeLabel && <Stack spacing={0.5} sx={{ alignItems: "center", mt: 2 }}>
              {examples.map((e) => <Button key={e} size="small" disabled={!picker.available} onClick={() => send(e)}
                sx={{ maxWidth: "100%", px: 1, lineHeight: 1.5 }}>{e}</Button>)}
            </Stack>}
          </Box>
        )}
        <Box role="log" aria-label="Assistant conversation" aria-busy={busy}>
          {turns.map((t, i) => (
            <Box component="article" key={i} sx={{ py: 1.75, "& + article": { borderTop: 1, borderColor: "divider" } }}>
              <Typography component="h3" variant="caption" color="text.secondary" sx={{ mb: 0.5, fontWeight: 700 }}>
                {t.role === "user" ? "You" : agentNames[t.agent ?? "codex"]}
              </Typography>
              {t.role === "user" ? (
                <Typography sx={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere", fontSize: 15 }}>{t.text}</Typography>
              ) : <>
                {t.text && <MessageMarkdown text={t.text} />}
                {!t.text && busy && i === turns.length - 1 && <TypingDots />}
                {(t.tools?.length || t.reasoning) ? (
                  <Stack direction="row" spacing={1.5} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap", mt: 1, color: "text.secondary" }}>
                    {[...new Set(t.tools)].map((tool) => <Typography key={tool} variant="caption" sx={{ display: "inline-flex", alignItems: "center", gap: 0.5 }}>
                      <BuildRounded sx={{ fontSize: 14 }} />{tool}
                    </Typography>)}
                    {t.reasoning && <Button size="small" color="inherit" aria-expanded={showReasoning === i} startIcon={<PsychologyRounded />}
                      onClick={() => setShowReasoning(showReasoning === i ? null : i)} sx={{ px: 0.5 }}>Reasoning</Button>}
                  </Stack>
                ) : null}
                {t.reasoning && (
                  <Collapse in={showReasoning === i}>
                    <Typography variant="body2" color="text.secondary" sx={{ mt: 1, whiteSpace: "pre-wrap", fontStyle: "italic" }}>{t.reasoning}</Typography>
                  </Collapse>
                )}
              </>}
            </Box>
          ))}
        </Box>
      </Box>
      <Box sx={{ p: 2, pt: 1 }}>
        {context && onClearContext && <Chip size="small" label={`Context: ${context}`} onDelete={onClearContext} sx={{ mb: 1, maxWidth: "100%" }} />}
        <Composer value={input} onChange={setInput} onSend={() => send()} onStop={() => abort.current?.abort()} busy={busy} picker={picker}
          placeholder={placeholder} />
      </Box>
    </Box>
  );
}

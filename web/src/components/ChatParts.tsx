import { useEffect, useRef, type ReactNode } from "react";
import { Avatar, Box, IconButton, Paper, TextField, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import ArrowUpwardRounded from "@mui/icons-material/ArrowUpwardRounded";
import StopRounded from "@mui/icons-material/StopRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import { motion } from "motion/react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { ChatModelPicker, type useChatSelection } from "./ChatModelPicker";

export function MessageMarkdown({ text }: { text: string }) {
  return (
    <Box className="markdown" sx={{ fontSize: 15, lineHeight: 1.6, overflowWrap: "anywhere", "& a": { color: "inherit" } }}>
      <Markdown remarkPlugins={[remarkGfm]}>{text}</Markdown>
    </Box>
  );
}

export function Bubble({ role, children, markdown, name }: { role: "user" | "assistant"; children: ReactNode; markdown?: string; name?: string }) {
  const user = role === "user";
  return (
    <motion.div initial={{ opacity: 0, y: 8, scale: 0.98 }} animate={{ opacity: 1, y: 0, scale: 1 }} transition={{ duration: 0.22, ease: [0.2, 0, 0, 1] }}>
      <Box sx={{ display: "flex", gap: 1.5, justifyContent: user ? "flex-end" : "flex-start", mb: 2 }}>
        {!user && <Avatar sx={{ width: 32, height: 32, bgcolor: "primary.main", color: "primary.contrastText" }}><AutoAwesomeRounded fontSize="small" /></Avatar>}
        <Paper elevation={0} sx={{ px: 2, py: 1.25, maxWidth: "78%", borderRadius: 4, borderTopRightRadius: user ? 6 : undefined, borderTopLeftRadius: user ? undefined : 6,
          bgcolor: (t) => (user ? t.palette.primary.main : alpha(t.palette.text.primary, 0.05)), color: user ? "primary.contrastText" : "text.primary" }}>
          {name && <Typography component="div" variant="caption" color="text.secondary" sx={{ mb: 0.5 }}>{name}</Typography>}
          {markdown !== undefined ? <MessageMarkdown text={markdown} /> : <Typography sx={{ whiteSpace: "pre-wrap", fontSize: 15 }}>{children}</Typography>}
          {markdown !== undefined && children}
        </Paper>
      </Box>
    </motion.div>
  );
}

export function Composer({ value, onChange, onSend, onStop, busy, picker, placeholder, attachButton, attachments }: {
  attachButton?: ReactNode; attachments?: ReactNode;
  value: string; onChange: (v: string) => void; onSend: () => void; onStop?: () => void; busy: boolean;
  picker: ReturnType<typeof useChatSelection>; placeholder: string;
}) {
  const ref = useRef<HTMLTextAreaElement>(null);
  const composer = useRef<HTMLDivElement>(null);
  const canSend = !busy && picker.available && (!!value.trim() || !!attachments);
  useEffect(() => { ref.current?.focus({ preventScroll: true }); }, []);
  useEffect(() => {
    if (!busy && (document.activeElement === document.body || composer.current?.contains(document.activeElement))) {
      ref.current?.focus({ preventScroll: true });
    }
  }, [busy]);
  return (
    <Paper ref={composer} variant="outlined" role="group" aria-label="Message composer" sx={{ p: 1, borderRadius: "20px",
      "&:focus-within": { borderColor: (t) => alpha(t.palette.primary.main, 0.65) } }}>
      {attachments}
      <TextField inputRef={ref} fullWidth multiline maxRows={8} variant="standard" placeholder={placeholder} value={value} onChange={(e) => onChange(e.target.value)}
        slotProps={{ htmlInput: { "aria-label": placeholder }, input: { disableUnderline: true, sx: { px: 1, pt: 0.75, pb: 1, fontSize: 15 } } }}
        onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); if (canSend) onSend(); } }} />
      <Box sx={{ display: "flex", gap: 0.75, alignItems: "center", justifyContent: "flex-end" }}>
        {attachButton}
        <ChatModelPicker picker={picker} disabled={busy} />
        {busy && onStop ? (
          <IconButton size="small" aria-label="Stop response" color="error" onClick={onStop}><StopRounded /></IconButton>
        ) : (
          <IconButton size="small" aria-label="Send message" disabled={!canSend} onClick={onSend}
            sx={{ bgcolor: "primary.main", color: "primary.contrastText", "&:hover": { bgcolor: "primary.dark" }, "&.Mui-disabled": { bgcolor: "action.disabledBackground" } }}>
            <ArrowUpwardRounded />
          </IconButton>
        )}
      </Box>
    </Paper>
  );
}

export function TypingDots() {
  return (
    <Box component="span" sx={{ display: "flex", gap: 0.5, py: 0.5 }}>
      {[0, 1, 2].map((i) => (
        <motion.span key={i} animate={{ opacity: [0.3, 1, 0.3], y: [0, -3, 0] }} transition={{ duration: 1, repeat: Infinity, delay: i * 0.15 }}
          style={{ width: 7, height: 7, borderRadius: 99, background: "currentColor", display: "inline-block" }} />
      ))}
    </Box>
  );
}

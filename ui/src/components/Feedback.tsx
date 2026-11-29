import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Alert, Backdrop, Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogContentText,
  DialogTitle, Paper, Snackbar, Typography,
} from "@mui/material";
import { AnimatePresence, motion } from "motion/react";
import { api as client, errorText } from "../api/client";

interface ConfirmOptions {
  title: string;
  message?: ReactNode;
  confirm?: string;
  cancel?: string;
  destructive?: boolean;
}

interface Toast {
  id: number;
  text: string;
  severity: "success" | "error" | "info";
}

interface FeedbackApi {
  /** Shows a status overlay while work runs, then a toast with the outcome. */
  run: <T>(label: string, work: () => Promise<T>, success?: string | ((value: T) => string)) => Promise<T | undefined>;
  toast: (text: string, severity?: Toast["severity"]) => void;
  confirmDelete: (path: string, name: string, message?: string) => Promise<string | undefined>;
  confirm: (options: ConfirmOptions) => Promise<boolean>;
}

const Context = createContext<FeedbackApi | null>(null);

export function useFeedback() {
  const value = useContext(Context);
  if (!value) throw new Error("FeedbackProvider missing");
  return value;
}

export function FeedbackProvider({ children }: { children: ReactNode }) {
  const [busy, setBusy] = useState<string[]>([]);
  const [toast, setToast] = useState<Toast | null>(null);
  const [dialog, setDialog] = useState<(ConfirmOptions & { resolve: (ok: boolean) => void }) | null>(null);
  const counter = useRef(0);

  const showToast = useCallback((text: string, severity: Toast["severity"] = "success") => {
    setToast({ id: ++counter.current, text, severity });
  }, []);

  const run = useCallback(async <T,>(label: string, work: () => Promise<T>, success?: string | ((value: T) => string)) => {
    setBusy((b) => [...b, label]);
    try {
      const value = await work();
      const message = typeof success === "function" ? success(value) : success;
      if (message) showToast(message);
      return value;
    } catch (err) {
      showToast(errorText(err), "error");
      return undefined;
    } finally {
      setBusy((b) => {
        const i = b.indexOf(label);
        return i < 0 ? b : [...b.slice(0, i), ...b.slice(i + 1)];
      });
    }
  }, [showToast]);

  const confirm = useCallback((options: ConfirmOptions) => new Promise<boolean>((resolve) => setDialog({ ...options, resolve })), []);
  const confirmDelete = useCallback(async (path: string, name: string, message?: string) => {
    if (!(await confirm({ title: `Delete ${name}?`, message, confirm: "Continue", destructive: true }))) return;
    const challenge = await run("Preparing deletion…", () => client.beginDelete(path));
    if (!challenge) return;
    const confirmed = await confirm({
      title: "Move to Recycle Bin?",
      message: `${name} can be restored from the Recycle Bin.`,
      confirm: "Move to Recycle Bin",
      destructive: true,
    });
    if (confirmed) return challenge.confirmation;
  }, [confirm, run]);
  const api = useMemo(() => ({ run, toast: showToast, confirm, confirmDelete }), [run, showToast, confirm, confirmDelete]);
  const close = (ok: boolean) => {
    dialog?.resolve(ok);
    setDialog(null);
  };

  return (
    <Context.Provider value={api}>
      {children}
      <Backdrop open={busy.length > 0} sx={{ zIndex: (t) => t.zIndex.modal + 10, backdropFilter: "blur(3px)", bgcolor: "rgba(0,0,0,.25)" }}>
        <AnimatePresence>
          {busy.length > 0 && (
            <motion.div initial={{ scale: 0.9, opacity: 0 }} animate={{ scale: 1, opacity: 1 }} exit={{ scale: 0.9, opacity: 0 }}>
              <Paper elevation={8} sx={{ px: 4, py: 3, display: "flex", alignItems: "center", gap: 2.5, borderRadius: 6 }}>
                <CircularProgress size={28} />
                <Typography sx={{ fontWeight: 600 }} variant="subtitle1">{busy[busy.length - 1]}</Typography>
              </Paper>
            </motion.div>
          )}
        </AnimatePresence>
      </Backdrop>
      <Snackbar key={toast?.id} open={!!toast} autoHideDuration={toast?.severity === "error" ? 8000 : 3500}
        onClose={(_, reason) => reason !== "clickaway" && setToast(null)} anchorOrigin={{ vertical: "bottom", horizontal: "center" }}>
        <Alert variant="filled" severity={toast?.severity ?? "info"} onClose={() => setToast(null)} sx={{ borderRadius: 3, alignItems: "center", whiteSpace: "pre-wrap" }}>
          {toast?.text}
        </Alert>
      </Snackbar>
      <Dialog key={dialog?.title} open={!!dialog} onClose={() => close(false)} maxWidth="xs" fullWidth>
        <DialogTitle>{dialog?.title}</DialogTitle>
        {dialog?.message && (
          <DialogContent>
            {typeof dialog.message === "string" ? <DialogContentText sx={{ whiteSpace: "pre-wrap" }}>{dialog.message}</DialogContentText> : <Box>{dialog.message}</Box>}
          </DialogContent>
        )}
        <DialogActions sx={{ px: 3, pb: 2.5 }}>
          <Button onClick={() => close(false)} autoFocus={dialog?.destructive}>{dialog?.cancel ?? "Cancel"}</Button>
          <Button variant="contained" color={dialog?.destructive ? "error" : "primary"} onClick={() => close(true)} autoFocus={!dialog?.destructive}>
            {dialog?.confirm ?? "Confirm"}
          </Button>
        </DialogActions>
      </Dialog>
    </Context.Provider>
  );
}

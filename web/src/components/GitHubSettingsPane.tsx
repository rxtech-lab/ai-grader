import { useEffect, useState } from "react";
import {
  Alert, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography,
} from "@mui/material";
import { api, errorText, type GitHubDeviceCode, type GitHubStatus } from "../api/client";
import { useFeedback } from "./Feedback";

export function GitHubSettingsPane() {
  const feedback = useFeedback();
  const [status, setStatus] = useState<GitHubStatus>();
  const [device, setDevice] = useState<GitHubDeviceCode>();
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const abort = new AbortController();
    api.githubStatus(abort.signal).then(setStatus).catch((err: unknown) => {
      if (!abort.signal.aborted) setError(errorText(err));
    });
    return () => abort.abort();
  }, [reload]);

  useEffect(() => {
    if (!device) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const schedule = (wait: number) => {
      timer = setTimeout(async () => {
        try {
          const result = await api.checkGitHubSignIn(device.id, abort.signal);
          if (abort.signal.aborted) return;
          if (result.login) {
            setDevice(undefined);
            setReload((value) => value + 1);
            feedback.toast("GitHub connected");
          } else {
            schedule(result.retryIn ?? 5);
          }
        } catch (err) {
          if (!abort.signal.aborted) {
            setDevice(undefined);
            feedback.toast(errorText(err), "error");
          }
        }
      }, Math.max(1, wait) * 1000);
    };
    schedule(device.retryIn);
    return () => {
      clearTimeout(timer);
      abort.abort();
      void api.cancelGitHubSignIn(device.id).catch(() => {});
    };
  }, [device, feedback]);

  const connect = async () => {
    const code = await feedback.run("Starting GitHub sign-in…", api.startGitHubSignIn);
    if (code) setDevice(code);
  };

  const disconnect = async () => {
    if (!await feedback.confirm({
      title: "Disconnect GitHub?",
      message: "This removes the saved GitHub connection from AI Grader.",
      confirm: "Disconnect",
      destructive: true,
    })) return;
    const next = await feedback.run("Disconnecting GitHub…", api.disconnectGitHub, "GitHub disconnected");
    if (next) setStatus(next);
  };

  return (
    <Stack spacing={2} sx={{ alignItems: "flex-start" }}>
      <Typography variant="h6">GitHub</Typography>
      <Typography variant="body2" color="text.secondary">
        Use your GitHub account’s API quota when grading public repositories. The grading service downloads source for the offline container.
      </Typography>
      {error && <Alert severity="error" action={<Button onClick={() => {
        setError("");
        setReload((value) => value + 1);
      }}>Retry</Button>}>{error}</Alert>}
      {!status && !error && <CircularProgress size={22} aria-label="Loading GitHub settings" />}
      {status && (
        <>
          <Typography>{status.login ? `Connected as @${status.login}`
            : status.source === "environment" ? "Using launch environment" : "Not connected"}</Typography>
          {status.login ? <Button onClick={disconnect}>Disconnect GitHub…</Button> : (
            <Button variant="contained" disabled={!status.configured || !status.unlocked} onClick={connect}>
              Connect GitHub…
            </Button>
          )}
          {!status.login && !status.configured && (
            <Alert severity="info">Set GRADER_GITHUB_CLIENT_ID to enable browser sign-in.</Alert>
          )}
          {status.configured && !status.unlocked && (
            <Alert severity="info">Unlock saved connections to connect GitHub.</Alert>
          )}
        </>
      )}
      <Dialog open={!!device} onClose={() => setDevice(undefined)} aria-labelledby="github-sign-in-title">
        <DialogTitle id="github-sign-in-title">Connect GitHub</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ alignItems: "flex-start" }}>
            <Typography>Open GitHub and enter this code to authorize AI Grader.</Typography>
            <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
              <Typography component="code" variant="h5" sx={{ fontFamily: "monospace" }}>{device?.userCode}</Typography>
              <Button onClick={() => {
                if (!device) return;
                void navigator.clipboard.writeText(device.userCode).then(() => feedback.toast("Code copied"), (err) => feedback.toast(errorText(err), "error"));
              }}>Copy code</Button>
            </Stack>
            <Stack direction="row" spacing={1} sx={{ alignItems: "center" }} role="status">
              <CircularProgress size={16} />
              <Typography variant="body2" color="text.secondary">Waiting for GitHub…</Typography>
            </Stack>
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setDevice(undefined)}>Cancel</Button>
          <Button variant="contained" href={device?.url ?? "https://github.com/login/device"} target="_blank" rel="noopener noreferrer">Open GitHub</Button>
        </DialogActions>
      </Dialog>
    </Stack>
  );
}

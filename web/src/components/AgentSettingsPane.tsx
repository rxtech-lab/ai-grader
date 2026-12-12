import { useCallback, useEffect, useState } from "react";
import {
  Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle,
  Divider, IconButton, InputAdornment, List, ListItem, ListItemText, Menu, MenuItem, Radio,
  RadioGroup, FormControlLabel, Slider, Stack, TextField, Tooltip, Typography,
} from "@mui/material";
import RefreshRounded from "@mui/icons-material/RefreshRounded";
import DownloadRounded from "@mui/icons-material/DownloadRounded";
import SystemUpdateAltRounded from "@mui/icons-material/SystemUpdateAltRounded";
import LoginRounded from "@mui/icons-material/LoginRounded";
import LogoutRounded from "@mui/icons-material/LogoutRounded";
import MoreVertRounded from "@mui/icons-material/MoreVertRounded";
import AutoAwesomeRounded from "@mui/icons-material/AutoAwesomeRounded";
import SearchRounded from "@mui/icons-material/SearchRounded";
import { agents } from "../api/agents";
import { api, errorText } from "../api/client";
import type { ACPAuthMethod, ACPClientInfo, AgentRuntimeStatus, Model } from "../api/types";
import { useFeedback } from "./Feedback";
import { useSettingsContext } from "./SettingsContext";

export function AgentSettingsPane() {
  const { settings, setSettings, refresh: refreshSettings } = useSettingsContext();
  const feedback = useFeedback();

  const [gradingAgent, setGradingAgent] = useState("codex");
  const [model, setModel] = useState("");
  const [concurrency, setConcurrency] = useState(3);
  const [models, setModels] = useState<Model[] | null>(null);
  const [modelError, setModelError] = useState("");

  const [runtimes, setRuntimes] = useState<AgentRuntimeStatus[] | null>(null);
  const [runtimeError, setRuntimeError] = useState("");
  const [acpClients, setAcpClients] = useState<ACPClientInfo[]>([]);
  const [acpRegistryError, setAcpRegistryError] = useState("");

  const [registryOpen, setRegistryOpen] = useState(false);
  const [signInTarget, setSignInTarget] = useState<ACPClientInfo | null>(null);
  const [menu, setMenu] = useState<{ anchor: HTMLElement; client: ACPClientInfo } | null>(null);

  useEffect(() => {
    if (!settings) return;
    setGradingAgent(settings.gradingAgent || "codex");
    setModel(settings.model);
    setConcurrency(settings.concurrency);
  }, [settings]);

  const loadModels = useCallback((agentKey: string) => {
    setModels(null);
    setModelError("");
    api.models(agentKey || "codex").then(setModels).catch((err) => {
      setModels([]);
      setModelError(errorText(err));
    });
  }, []);

  useEffect(() => {
    loadModels(gradingAgent);
  }, [gradingAgent, loadModels]);

  const loadAll = useCallback(async (force = false) => {
    setRuntimeError("");
    try {
      const [rtList, acpSnap] = await Promise.all([
        agents.runtimes(force),
        agents.acpClients(force),
      ]);
      setRuntimes(rtList);
      setAcpClients(acpSnap.clients ?? []);
      setAcpRegistryError(acpSnap.registryError ?? "");
    } catch (err) {
      setRuntimeError(errorText(err));
    }
  }, []);

  useEffect(() => {
    void loadAll(false);
  }, [loadAll]);

  if (!settings) return null;

  const saveGrading = async () => {
    const next = await feedback.run(
      "Saving grading settings…",
      () => api.saveSettings(model, concurrency, gradingAgent),
      "Settings saved",
    );
    if (next) setSettings(next);
  };

  const checkUpdates = async () => {
    await feedback.run("Checking runtime versions…", () => loadAll(true), "Runtime versions checked");
  };

  const updateRuntime = async (rt: AgentRuntimeStatus) => {
    const res = await feedback.run(
      `Updating ${rt.name}…`,
      () => agents.updateRuntime(rt.id),
      (r) => r.message || `Updated ${rt.name}`,
    );
    if (res) {
      await loadAll(false);
      refreshSettings();
    }
  };

  const installRuntime = async (rt: AgentRuntimeStatus) => {
    const res = await feedback.run(
      `Installing ${rt.name}…`,
      () => agents.installRuntime(rt.id),
      (r) => r.message || `Installed ${rt.name}`,
    );
    if (res) {
      await loadAll(false);
      refreshSettings();
    }
  };

  const installACP = async (client: ACPClientInfo) => {
    const next = await feedback.run(
      `Downloading ${client.name}…`,
      () => agents.installACP(client.id),
      `Downloaded ${client.name}`,
    );
    if (next) {
      await loadAll(false);
      refreshSettings();
    }
  };

  const updateACP = async (client: ACPClientInfo) => {
    setMenu(null);
    const res = await feedback.run(
      `Updating ${client.name}…`,
      () => agents.updateACP(client.id),
      (r) => r.message || `Updated ${client.name}`,
    );
    if (res) {
      await loadAll(false);
      refreshSettings();
    }
  };

  const signOutACP = async (client: ACPClientInfo) => {
    setMenu(null);
    const ok = await feedback.confirm({
      title: `Sign out of ${client.name}?`,
      message: `This clears local credentials for ${client.name}. You can sign in again anytime.`,
      confirm: "Sign out",
      destructive: true,
    });
    if (!ok) return;
    const res = await feedback.run(
      `Signing out of ${client.name}…`,
      () => agents.signOutACP(client.id),
      `Signed out of ${client.name}`,
    );
    if (res) {
      await loadAll(false);
      refreshSettings();
    }
  };

  const uninstallACP = async (client: ACPClientInfo) => {
    setMenu(null);
    const ok = await feedback.confirm({
      title: `Uninstall ${client.name}?`,
      message: `Removes the downloaded ${client.name} ACP client and its stored credentials.`,
      confirm: "Uninstall",
      destructive: true,
    });
    if (!ok) return;
    const res = await feedback.run(
      `Uninstalling ${client.name}…`,
      () => agents.uninstallACP(client.id),
      `Uninstalled ${client.name}`,
    );
    if (res) {
      if (gradingAgent === client.agentKey) {
        setGradingAgent("codex");
        setModel("");
      }
      await loadAll(false);
      refreshSettings();
    }
  };

  const featuredAndInstalledACP = acpClients.filter((c) => c.firstClass || c.installed);
  const installedACPForGrading = settings.acpClients ?? [];
  const gradingAgentOptions = [
    { key: "codex", label: "Codex" },
    ...installedACPForGrading.map((c) => ({
      key: c.agentKey,
      label: c.firstClass ? `${c.name} (First-class ACP)` : `${c.name} (ACP)`,
    })),
  ];

  return (
    <Stack spacing={3}>
      <Box>
        <Typography variant="overline" color="text.secondary">Grading agent</Typography>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <TextField
            select
            fullWidth
            label="Grading agent"
            value={gradingAgent}
            onChange={(e) => {
              setGradingAgent(e.target.value);
              setModel("");
            }}
            helperText="Choose Codex or any installed ACP client (such as Google Antigravity) to grade submissions."
          >
            {gradingAgentOptions.map((opt) => (
              <MenuItem key={opt.key} value={opt.key}>{opt.label}</MenuItem>
            ))}
            {!gradingAgentOptions.some((o) => o.key === gradingAgent) && (
              <MenuItem value={gradingAgent}>{gradingAgent}</MenuItem>
            )}
          </TextField>

          <TextField
            select
            fullWidth
            label="Model"
            value={model}
            onChange={(e) => setModel(e.target.value)}
            helperText={modelError || "Used for grading and as the default model for the selected grading agent in chat."}
            error={!!modelError}
            slotProps={{
              input: {
                endAdornment: models === null
                  ? <InputAdornment position="end"><CircularProgress size={18} /></InputAdornment>
                  : undefined,
              },
            }}
          >
            <MenuItem value="">Agent default</MenuItem>
            {models?.map((m) => (
              <MenuItem key={m.id} value={m.id}>
                {m.name || m.id}
                {m.name && m.name !== m.id && (
                  <Typography component="span" variant="caption" color="text.secondary" sx={{ ml: 1 }}>{m.id}</Typography>
                )}
              </MenuItem>
            ))}
            {model && !models?.some((m) => m.id === model) && <MenuItem value={model}>{model}</MenuItem>}
          </TextField>

          <Box>
            <Typography gutterBottom>Parallel submissions: <b>{concurrency}</b></Typography>
            <Slider value={concurrency} min={1} max={16} step={1} marks onChange={(_, v) => setConcurrency(v as number)} valueLabelDisplay="auto" />
            <Typography variant="caption" color="text.secondary">
              How many hand-ins are graded at the same time. Each runs its own agent session.
            </Typography>
          </Box>

          <Stack direction="row" sx={{ justifyContent: "flex-end" }}>
            <Button variant="contained" onClick={saveGrading}>Save</Button>
          </Stack>
        </Stack>
      </Box>

      <Divider />

      <Box>
        <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <Typography variant="overline" color="text.secondary">Runtimes &amp; Updates</Typography>
          <Button size="small" startIcon={<RefreshRounded />} onClick={checkUpdates}>Check updates</Button>
        </Stack>
        {runtimeError && <Alert severity="error" sx={{ mt: 1 }}>{runtimeError}</Alert>}
        {runtimes === null ? (
          <CircularProgress size={22} sx={{ mt: 1.5 }} aria-label="Loading agent runtimes" />
        ) : (
          <List dense disablePadding sx={{ mt: 0.5 }}>
            {runtimes.map((rt) => (
              <ListItem
                key={rt.id}
                disableGutters
                secondaryAction={
                  rt.installed ? (
                    <Button
                      size="small"
                      variant={rt.updateAvailable ? "contained" : "outlined"}
                      startIcon={<SystemUpdateAltRounded />}
                      disabled={!rt.canUpdate}
                      onClick={() => void updateRuntime(rt)}
                    >
                      Update
                    </Button>
                  ) : rt.canInstall ? (
                    <Button size="small" variant="contained" startIcon={<DownloadRounded />} onClick={() => void installRuntime(rt)}>
                      Install
                    </Button>
                  ) : null
                }
              >
                <ListItemText
                  sx={{ mr: 14 }}
                  primary={
                    <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                      <Typography variant="body2" sx={{ fontWeight: 600 }}>{rt.name}</Typography>
                      {rt.firstClass && <Chip size="small" color="primary" variant="outlined" label="First-class" />}
                      <Chip
                        size="small"
                        variant="outlined"
                        color={rt.installed ? "success" : "default"}
                        label={rt.installed ? (rt.version ? `v${rt.version}` : "Installed") : "Not installed"}
                      />
                      {rt.updateAvailable && rt.latestVersion && (
                        <Chip size="small" color="warning" label={`Update v${rt.latestVersion}`} />
                      )}
                    </Stack>
                  }
                  secondary={
                    [
                      rt.installMethod ? `via ${rt.installMethod}` : "",
                      rt.authDetail || "",
                      !rt.installed ? rt.detail || "" : "",
                    ].filter(Boolean).join(" · ")
                  }
                />
              </ListItem>
            ))}
          </List>
        )}
      </Box>

      <Divider />

      <Box>
        <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between", gap: 1 }}>
          <Typography variant="overline" color="text.secondary">ACP Clients</Typography>
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
            <Tooltip title="Refresh ACP clients">
              <IconButton size="small" aria-label="Refresh ACP clients" onClick={() => void loadAll(true)}>
                <RefreshRounded fontSize="small" />
              </IconButton>
            </Tooltip>
            <Button size="small" variant="outlined" startIcon={<DownloadRounded />} onClick={() => setRegistryOpen(true)}>
              Download ACP clients…
            </Button>
          </Stack>
        </Stack>
        {acpRegistryError && <Alert severity="warning" sx={{ mt: 1 }}>ACP registry offline: {acpRegistryError}</Alert>}
        <List dense disablePadding sx={{ mt: 0.5 }}>
          {featuredAndInstalledACP.map((client) => (
            <ListItem
              key={client.id}
              disableGutters
              secondaryAction={
                client.installed ? (
                  <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
                    {client.authenticated ? (
                      <Button size="small" color="inherit" startIcon={<LogoutRounded />} onClick={() => void signOutACP(client)}>
                        Sign out
                      </Button>
                    ) : (
                      <Button size="small" variant="contained" startIcon={<LoginRounded />} onClick={() => setSignInTarget(client)}>
                        Sign in
                      </Button>
                    )}
                    <IconButton
                      edge="end"
                      size="small"
                      aria-label={`More actions for ${client.name}`}
                      onClick={(e) => setMenu({ anchor: e.currentTarget, client })}
                    >
                      <MoreVertRounded fontSize="small" />
                    </IconButton>
                  </Stack>
                ) : (
                  <Button
                    size="small"
                    variant="contained"
                    startIcon={<DownloadRounded />}
                    disabled={!client.installable}
                    onClick={() => void installACP(client)}
                  >
                    Download
                  </Button>
                )
              }
            >
              <ListItemText
                sx={{ mr: 18 }}
                primary={
                  <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                    {client.firstClass && <AutoAwesomeRounded fontSize="small" color="primary" />}
                    <Typography variant="body2" sx={{ fontWeight: 600 }}>{client.name}</Typography>
                    {client.firstClass && <Chip size="small" color="primary" variant="outlined" label="First-class" />}
                    {client.installed && (
                      <Chip
                        size="small"
                        variant="outlined"
                        color={client.authenticated ? "success" : "warning"}
                        label={client.authenticated ? "Signed in" : "Not signed in"}
                      />
                    )}
                    {client.installedVersion && <Chip size="small" variant="outlined" label={`v${client.installedVersion}`} />}
                    {client.updateAvailable && client.latestVersion && (
                      <Chip size="small" color="warning" label={`Update v${client.latestVersion}`} />
                    )}
                  </Stack>
                }
                secondary={client.authDetail || client.description}
              />
            </ListItem>
          ))}
        </List>
      </Box>

      <Menu anchorEl={menu?.anchor} open={!!menu} onClose={() => setMenu(null)}>
        <MenuItem onClick={() => { if (menu) setSignInTarget(menu.client); setMenu(null); }}>
          Sign in / change account…
        </MenuItem>
        {menu?.client.canUpdate && (
          <MenuItem onClick={() => menu && void updateACP(menu.client)}>
            Update {menu.client.name}
          </MenuItem>
        )}
        {menu?.client.authenticated && (
          <MenuItem onClick={() => menu && void signOutACP(menu.client)}>
            Sign out…
          </MenuItem>
        )}
        {menu?.client.canUninstall && (
          <MenuItem sx={{ color: "error.main" }} onClick={() => menu && void uninstallACP(menu.client)}>
            Uninstall…
          </MenuItem>
        )}
      </Menu>

      <ACPRegistryDialog
        open={registryOpen}
        clients={acpClients}
        registryError={acpRegistryError}
        onClose={() => setRegistryOpen(false)}
        onRefresh={() => void loadAll(true)}
        onInstall={installACP}
        onUpdate={updateACP}
        onSignIn={(client) => {
          setRegistryOpen(false);
          setSignInTarget(client);
        }}
      />

      <ACPSignInDialog
        client={signInTarget}
        onClose={() => setSignInTarget(null)}
        onSignedIn={async () => {
          setSignInTarget(null);
          await loadAll(false);
          refreshSettings();
        }}
      />
    </Stack>
  );
}

function ACPRegistryDialog({
  open,
  clients,
  registryError,
  onClose,
  onRefresh,
  onInstall,
  onUpdate,
  onSignIn,
}: {
  open: boolean;
  clients: ACPClientInfo[];
  registryError: string;
  onClose: () => void;
  onRefresh: () => void;
  onInstall: (client: ACPClientInfo) => Promise<void>;
  onUpdate: (client: ACPClientInfo) => Promise<void>;
  onSignIn: (client: ACPClientInfo) => void;
}) {
  const [query, setQuery] = useState("");
  useEffect(() => {
    if (open) setQuery("");
  }, [open]);

  const q = query.trim().toLowerCase();
  const filtered = clients.filter((c) =>
    !q ||
    c.name.toLowerCase().includes(q) ||
    c.id.toLowerCase().includes(q) ||
    c.description.toLowerCase().includes(q),
  );

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
      <DialogTitle>
        <Stack direction="row" sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <span>Download ACP Clients</span>
          <Tooltip title="Refresh ACP Registry">
            <IconButton size="small" onClick={onRefresh} aria-label="Refresh ACP Registry">
              <RefreshRounded fontSize="small" />
            </IconButton>
          </Tooltip>
        </Stack>
      </DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <TextField
            size="small"
            fullWidth
            placeholder="Search ACP clients (e.g. Antigravity, Gemini, OpenCode)…"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            slotProps={{
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchRounded fontSize="small" />
                  </InputAdornment>
                ),
              },
            }}
          />
          {registryError && <Alert severity="warning">Could not reach ACP registry: {registryError}</Alert>}
          {filtered.length === 0 ? (
            <Typography variant="body2" color="text.secondary">No matching ACP clients.</Typography>
          ) : (
            <List dense disablePadding>
              {filtered.map((client) => (
                <ListItem
                  key={client.id}
                  disableGutters
                  sx={{ py: 1, borderBottom: 1, borderColor: "divider" }}
                  secondaryAction={
                    client.installed ? (
                      <Stack direction="row" spacing={1}>
                        {client.updateAvailable && (
                          <Button size="small" variant="contained" onClick={() => void onUpdate(client)}>Update</Button>
                        )}
                        <Button size="small" variant="outlined" onClick={() => onSignIn(client)}>
                          {client.authenticated ? "Account" : "Sign in"}
                        </Button>
                      </Stack>
                    ) : (
                      <Button
                        size="small"
                        variant="contained"
                        disabled={!client.installable}
                        startIcon={<DownloadRounded />}
                        onClick={() => void onInstall(client)}
                      >
                        Download
                      </Button>
                    )
                  }
                >
                  <ListItemText
                    sx={{ mr: 16 }}
                    primary={
                      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                        <Typography variant="body2" sx={{ fontWeight: 600 }}>{client.name}</Typography>
                        {client.firstClass && <Chip size="small" color="primary" label="First-class" />}
                        {client.installed && <Chip size="small" color="success" variant="outlined" label="Installed" />}
                        {client.latestVersion && <Chip size="small" variant="outlined" label={`v${client.latestVersion}`} />}
                      </Stack>
                    }
                    secondary={client.description || client.detail}
                  />
                </ListItem>
              ))}
            </List>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}

function ACPSignInDialog({
  client,
  onClose,
  onSignedIn,
}: {
  client: ACPClientInfo | null;
  onClose: () => void;
  onSignedIn: () => Promise<void>;
}) {
  const feedback = useFeedback();
  const [probing, setProbing] = useState(false);
  const [methods, setMethods] = useState<ACPAuthMethod[]>([]);
  const [methodId, setMethodId] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!client) return;
    setError("");
    setApiKey("");
    const initial = client.authMethods ?? [];
    setMethods(initial);
    setMethodId(initial[0]?.id ?? "");
    setProbing(true);
    agents.probeACPAuth(client.id).then((fresh) => {
      const next = fresh.authMethods ?? [];
      if (next.length > 0) {
        setMethods(next);
        setMethodId((prev) => prev || next[0].id);
      }
    }).catch(() => {
      // Keep initial advertised methods if probe fails.
    }).finally(() => setProbing(false));
  }, [client]);

  if (!client) return null;

  const selectedMethod = methods.find((m) => m.id === methodId);
  const needsKey = selectedMethod?.kind === "api_key";

  const submit = async () => {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await agents.signInACP(client.id, {
        methodId,
        apiKey: needsKey ? apiKey.trim() : undefined,
        envVar: selectedMethod?.envVar,
      });
      feedback.toast(`Signed in to ${client.name}`, "success");
      await onSignedIn();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={!!client} onClose={busy ? undefined : onClose} fullWidth maxWidth="xs">
      <DialogTitle>Sign in to {client.name}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          {error && <Alert severity="error">{error}</Alert>}
          {probing && methods.length === 0 && (
            <Stack direction="row" spacing={1.5} sx={{ alignItems: "center" }}>
              <CircularProgress size={18} />
              <Typography variant="body2" color="text.secondary">Checking authentication methods…</Typography>
            </Stack>
          )}
          {methods.length > 0 ? (
            <RadioGroup value={methodId} onChange={(e) => setMethodId(e.target.value)}>
              {methods.map((m) => (
                <FormControlLabel
                  key={m.id}
                  value={m.id}
                  control={<Radio size="small" />}
                  label={
                    <Box sx={{ py: 0.5 }}>
                      <Typography variant="body2" sx={{ fontWeight: 600 }}>{m.name || m.id}</Typography>
                      {m.description && (
                        <Typography variant="caption" color="text.secondary" component="p">{m.description}</Typography>
                      )}
                    </Box>
                  }
                />
              ))}
            </RadioGroup>
          ) : !probing && (
            <Typography variant="body2" color="text.secondary">
              This ACP client did not advertise interactive authentication methods. You can still enter an API key if required.
            </Typography>
          )}
          {(needsKey || (!probing && methods.length === 0)) && (
            <TextField
              type="password"
              fullWidth
              label={selectedMethod?.envVar ? `API key (${selectedMethod.envVar})` : "API key"}
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              disabled={busy}
              autoFocus
            />
          )}
          {selectedMethod?.kind === "oauth" && (
            <Typography variant="caption" color="text.secondary">
              Clicking Sign in opens your system browser to authenticate with your account.
            </Typography>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={busy}>Cancel</Button>
        <Button
          variant="contained"
          onClick={submit}
          disabled={busy || (needsKey && !apiKey.trim())}
          startIcon={busy ? <CircularProgress size={16} color="inherit" /> : <LoginRounded />}
        >
          {busy ? "Signing in…" : "Sign in"}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

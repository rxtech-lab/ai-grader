import { useEffect, useId, useMemo, useState } from "react";
import { Box, Button, ListSubheader, Menu, MenuItem } from "@mui/material";
import CheckRounded from "@mui/icons-material/CheckRounded";
import ExpandMoreRounded from "@mui/icons-material/ExpandMoreRounded";
import { api, errorText } from "../api/client";
import type { ACPClientSummary, ChatAgent, ChatSelection, Model } from "../api/types";
import { useSettings } from "./SettingsContext";

export const agentNames: Record<string, string> = {
  claude: "Claude Code",
  codex: "Codex",
  "acp:antigravity": "Google Antigravity",
};

export function agentDisplayName(agent: string, acpClients?: ACPClientSummary[]) {
  if (agentNames[agent]) return agentNames[agent];
  const found = acpClients?.find((c) => c.agentKey === agent || c.id === agent);
  if (found) return found.name;
  if (agent.startsWith("acp:")) return agent.slice(4);
  return agent || "Codex";
}

interface AgentDescriptor {
  key: ChatAgent;
  name: string;
  enabled: boolean;
}

export function useChatSelection(purpose: "assistant" | "export") {
  const settings = useSettings();
  const key = `grader.${purpose}`;
  const [selection, setSelection] = useState<ChatSelection>(() => {
    const saved = sessionStorage.getItem(key + ".agent") || "codex";
    return { agent: saved, model: sessionStorage.getItem(`${key}.${saved}.model`) ?? "" };
  });

  const select = (next: ChatSelection) => {
    setSelection(next);
    sessionStorage.setItem(key + ".agent", next.agent);
    sessionStorage.setItem(`${key}.${next.agent}.model`, next.model);
  };

  const agents = useMemo<AgentDescriptor[]>(() => {
    const list: AgentDescriptor[] = [
      { key: "claude", name: "Claude Code", enabled: !!(purpose === "assistant" ? settings?.claudeChat : settings?.claudeExportChat) },
      { key: "codex", name: "Codex", enabled: !!(purpose === "assistant" ? settings?.chat : settings?.exportChat) },
    ];
    for (const acp of settings?.acpClients ?? []) {
      list.push({ key: acp.agentKey, name: acp.name, enabled: true });
    }
    return list;
  }, [purpose, settings]);

  const enabled = useMemo(() => {
    const map: Record<string, boolean> = {};
    for (const a of agents) map[a.key] = a.enabled;
    return map;
  }, [agents]);

  const displayName = (agent: string) => agentDisplayName(agent, settings?.acpClients);

  return {
    selection,
    select,
    agents,
    enabled,
    displayName,
    available: !!enabled[selection.agent],
    ready: !!settings,
    gradingAgent: settings?.gradingAgent || "codex",
    gradingModel: settings?.model,
  };
}

interface CatalogEntry {
  models: Model[] | null;
  error: string;
}

export function ChatModelPicker({ picker, disabled }: { picker: ReturnType<typeof useChatSelection>; disabled: boolean }) {
  const { selection, select, agents, ready, gradingAgent, gradingModel, displayName } = picker;
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [catalogs, setCatalogs] = useState<Record<string, CatalogEntry>>({});
  const menuId = useId();

  useEffect(() => {
    if (!anchor) return;
    const controller = new AbortController();
    for (const agent of agents) {
      if (!agent.enabled) continue;
      if (catalogs[agent.key]?.models) continue;
      api.models(agent.key, controller.signal)
        .then((models) => {
          if (!controller.signal.aborted) {
            setCatalogs((prev) => ({ ...prev, [agent.key]: { models, error: "" } }));
          }
        })
        .catch((err) => {
          if (!controller.signal.aborted) {
            setCatalogs((prev) => ({ ...prev, [agent.key]: { models: null, error: errorText(err) } }));
          }
        });
    }
    return () => controller.abort();
  }, [anchor, agents, catalogs]);

  const modelName = (agent: ChatAgent, id: string) => catalogs[agent]?.models?.find((m) => m.id === id)?.name || id;
  const defaultFor = (agent: ChatAgent) =>
    agent === gradingAgent && gradingModel && gradingModel !== "codex" ? modelName(agent, gradingModel) : "";
  const selectedDefault = defaultFor(selection.agent);
  const selectedName = selection.model ? modelName(selection.agent, selection.model) : selectedDefault || "Default";
  const label = `${displayName(selection.agent)} · ${selectedName}`;

  return (
    <>
      <Button
        size="small"
        disabled={disabled || !ready}
        endIcon={<ExpandMoreRounded />}
        aria-label={`Choose agent and model, ${label}`}
        aria-haspopup="menu"
        aria-expanded={!!anchor}
        aria-controls={anchor ? menuId : undefined}
        onClick={(e) => setAnchor(e.currentTarget)}
        sx={{ minWidth: 0, px: 1, "& .MuiButton-endIcon": { ml: 0.25 } }}
      >
        <Box component="span" sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{label}</Box>
      </Button>
      <Menu
        id={menuId}
        anchorEl={anchor}
        open={!!anchor}
        onClose={() => setAnchor(null)}
        anchorOrigin={{ vertical: "top", horizontal: "right" }}
        transformOrigin={{ vertical: "bottom", horizontal: "right" }}
        slotProps={{
          list: { "aria-label": "Agent and model" },
          paper: { sx: { minWidth: 225, maxWidth: "calc(100vw - 32px)", maxHeight: "min(420px, 65dvh)" } },
        }}
      >
        {agents.flatMap((agent) => {
          const entry = catalogs[agent.key];
          const models = entry?.models ?? null;
          const error = entry?.error ?? "";
          const def = defaultFor(agent.key);
          const options = [{ id: "", name: def ? `Default (${def})` : "Default" }, ...(models ?? [])];
          if (selection.agent === agent.key && selection.model && !options.some((m) => m.id === selection.model)) {
            options.push({ id: selection.model, name: selection.model });
          }
          return [
            <ListSubheader key={agent.key} disableSticky sx={{ lineHeight: "32px", fontSize: 12, fontWeight: 700 }}>
              {agent.name}
            </ListSubheader>,
            ...(agent.enabled ? options.map(({ id, name }) => {
              const checked = selection.agent === agent.key && selection.model === id;
              return (
                <MenuItem
                  key={`${agent.key}-${id}`}
                  role="menuitemradio"
                  aria-label={`${agent.name} · ${name || id}`}
                  aria-checked={checked}
                  selected={checked}
                  onClick={() => {
                    select({ agent: agent.key, model: id });
                    setAnchor(null);
                  }}
                  sx={{ gap: 2, justifyContent: "space-between" }}
                >
                  {name || id}
                  {checked && <CheckRounded color="primary" fontSize="small" />}
                </MenuItem>
              );
            }) : []),
            !agent.enabled || !models ? (
              <MenuItem key={`${agent.key}-status`} disabled title={error || undefined}>
                {!agent.enabled ? "Unavailable" : error ? "Model list unavailable" : "Loading models…"}
              </MenuItem>
            ) : null,
          ];
        })}
      </Menu>
    </>
  );
}

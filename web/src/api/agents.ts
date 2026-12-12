import { localPost } from "./passkeys";
import type { ACPClientInfo, ACPClientsSnapshot, AgentRuntimeStatus, RuntimeUpdateResult } from "./types";

export const agents = {
  runtimes: (refresh = false) =>
    localPost<AgentRuntimeStatus[]>(`/api/agents/runtimes${refresh ? "?refresh=1" : ""}`, {}, "GET"),
  updateRuntime: (id: string) =>
    localPost<RuntimeUpdateResult>(`/api/agents/runtimes/${encodeURIComponent(id)}/update`, {}),
  installRuntime: (id: string) =>
    localPost<RuntimeUpdateResult>(`/api/agents/runtimes/${encodeURIComponent(id)}/install`, {}),

  acpClients: (refresh = false) =>
    localPost<ACPClientsSnapshot>(`/api/acp/clients${refresh ? "?refresh=1" : ""}`, {}, "GET"),
  installACP: (id: string) =>
    localPost<ACPClientInfo>(`/api/acp/clients/${encodeURIComponent(id)}/install`, {}),
  updateACP: (id: string) =>
    localPost<{ client: ACPClientInfo; message: string }>(`/api/acp/clients/${encodeURIComponent(id)}/update`, {}),
  uninstallACP: (id: string) =>
    localPost<{ ok: boolean }>(`/api/acp/clients/${encodeURIComponent(id)}`, {}, "DELETE"),
  probeACPAuth: (id: string) =>
    localPost<ACPClientInfo>(`/api/acp/clients/${encodeURIComponent(id)}/auth`, {}, "GET"),
  signInACP: (id: string, body: { methodId: string; apiKey?: string; envVar?: string }) =>
    localPost<ACPClientInfo>(`/api/acp/clients/${encodeURIComponent(id)}/signin`, body),
  signOutACP: (id: string) =>
    localPost<ACPClientInfo>(`/api/acp/clients/${encodeURIComponent(id)}/signout`, {}),
};

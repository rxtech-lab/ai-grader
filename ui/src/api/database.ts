import { localPost } from "./passkeys";

export type Driver = "sqlite" | "turso" | "postgres";
export const names = { sqlite: "Local SQLite", turso: "Turso", postgres: "PostgreSQL" };
export type Profile = { kind: Driver; location: string; token?: string };
export interface DatabaseState {
  state: "Setup required" | "Locked" | "Connecting" | "Ready" | "Connection failed";
  generation: string; active?: string; profiles: string[] | null; unlocked: boolean;
  error?: string; detected?: string; legacy?: string; migrations?: number[];
}
export type Probe = { kind: "recognized" | "empty" | "unrelated" | "permissions"; version: number;
  missing?: boolean; classes?: number; students?: number; homeworks?: number; grades?: number };
export const database = {
  state: () => localPost<DatabaseState>("/api/database", {}, "GET"),
  probe: (profile: Profile) => localPost<Probe>("/api/database/probe", { profile }),
  edit: (key: string) => localPost<Profile>("/api/database/edit", { key }),
  legacy: () => localPost<Profile>("/api/database/import"),
  activate: (generation: string, input: { profile?: Profile; key?: string; create?: boolean }) =>
    localPost<DatabaseState>("/api/database/activate", { generation, ...input }),
  reset: (generation: string) => localPost<DatabaseState>("/api/database/reset", { generation }),
};
export function profileLabel(key?: string) { return key === "local-cli" ? "Local SQLite (CLI)" : names[key?.split("/")[1] as Driver] || "Database"; }

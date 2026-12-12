import type { HomeworkSession, SubmissionGroup } from "../api/types";
import type { RowView } from "./useHomeworkSession";

export type Filter = "all" | "todo" | "graded" | "issues";
export interface QueueEntry {
  group?: SubmissionGroup;
  rows: RowView[];
  unassigned?: boolean;
  expandMatch?: boolean;
}

export function reviewQueue(session: HomeworkSession, views: RowView[], query: string, filter: Filter): QueueEntry[] {
  const q = query.trim().toLowerCase();
  const matches = ({ row }: RowView) => `${row.name} ${row.displayId}`.toLowerCase().includes(q);
  const include = (rows: RowView[]) => {
    switch (filter) {
      case "todo": return rows.some(v => v.row.queue >= 0 && !v.record?.complete);
      case "graded": return rows.every(v => v.record?.complete);
      case "issues": return rows.some(v => v.job?.status === "error" || (!!v.record && !v.record.complete && v.grades.length > 0));
      default: return true;
    }
  };
  const individual = (v: RowView) => matches(v) && include([v]);
  if (!session.homework.groupWork || !session.groups) return views.filter(individual).map(v => ({ rows: [v] }));

  const remaining = new Map(views.map(v => [v.row.id, v]));
  const entries: QueueEntry[] = [];
  for (const group of session.groups) {
    const rows: RowView[] = [];
    for (const id of group.rowIds) {
      const v = remaining.get(id);
      if (v) rows.push(v);
      remaining.delete(id);
    }
    if (!rows.length || !include(rows)) continue;
    const expandMatch = !!q && rows.some(matches);
    if (expandMatch || `${group.name} ${group.file}`.toLowerCase().includes(q)) entries.push({ group, rows, expandMatch });
  }
  const unassigned = [...remaining.values()].filter(individual);
  if (unassigned.length) entries.push({ unassigned: true, rows: unassigned, expandMatch: !!q });
  return entries;
}

// An unresolved placeholder is replaced by real student IDs after the agent finishes.
export function selectedRow(session: HomeworkSession, current: string | null, previousGroup?: string) {
  if (current && session.rows.some(r => r.id === current)) return current;
  const groups = session.groups;
  return groups ? groups.find(g => g.id === previousGroup)?.rowIds[0] ?? groups[0]?.rowIds[0] : session.rows[0]?.id;
}

export function gradedCount(session: HomeworkSession) {
  if (!session.homework.groupWork || !session.groups) return session.records.filter(r => r.complete).length;
  const complete = new Set(session.rows.filter(r => session.records[r.record]?.complete).map(r => r.id));
  return session.groups.filter(g => g.rowIds.length && g.rowIds.every(id => complete.has(id))).length;
}

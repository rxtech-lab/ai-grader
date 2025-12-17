import { drizzle as drizzleSqlite } from "drizzle-orm/bun-sqlite";
import { drizzle } from "drizzle-orm/libsql";
import { createClient } from "@libsql/client";
import { migrate } from "drizzle-orm/bun-sqlite/migrator";
import * as schema from "./schema";
import { Database } from "bun:sqlite";

/** Default database path (matches drizzle.config.ts) */
export const DB_PATH = "./grader.db";

/**
 * Get a database connection (assumes migrations have been run via `bunx drizzle-kit migrate`)
 */
export function getDb(dbPath: string = DB_PATH) {
  const turso = createClient({
    url: process.env.TURSO_DATABASE_URL!,
    authToken: process.env.TURSO_AUTH_TOKEN,
  });
  return drizzle(turso, { schema });
}

/** Database type */
export type DB = ReturnType<typeof getDb>;

/**
 * Create an in-memory database (useful for testing)
 * Automatically runs migrations since in-memory DBs start empty
 */
export function createInMemoryDb() {
  const sqlite = new Database(":memory:");
  sqlite.exec("PRAGMA foreign_keys = ON;");
  const db = drizzleSqlite(sqlite, { schema });
  migrate(db, { migrationsFolder: "./drizzle" });
  return db;
}

// Re-export schema
export * from "./schema";

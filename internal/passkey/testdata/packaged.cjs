// The virtual authenticator stays attached to a blank browser page while the
// app and service are killed. The OS default browser receives the real native
// handoff. A disposable Chromium client supplies the assertion for this test.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || "playwright");
const fs = require("node:fs/promises");
const path = require("node:path");
const { spawn, execFileSync } = require("node:child_process");
const assert = require("node:assert/strict");

const [, , dir, binary] = process.argv;
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
let app;
let browser;

async function waitForFile(name) {
  for (let i = 0; i < 150; i++) {
    try { return await fs.readFile(path.join(dir, name), "utf8"); }
    catch (error) { if (error.code !== "ENOENT") throw error; }
    await sleep(200);
  }
  throw new Error("Timed out waiting for " + name);
}

function stopApp() {
  if (!app) return;
  const children = execFileSync("pgrep", ["-P", String(app.pid)], { encoding: "utf8" }).trim();
  app.kill("SIGKILL");
  for (const pid of children.split(/\s+/).filter(Boolean)) {
    try { process.kill(Number(pid), "SIGKILL"); } catch (e) { if (e.code !== "ESRCH") throw e; }
  }
  app = null;
}

async function startApp() {
  await fs.rm(path.join(dir, "origin"), { force: true });
  app = spawn(binary, ["--addr", "127.0.0.1:0"], {
    env: { ...process.env, GRADER_PROBE_DIR: dir }, stdio: "ignore",
  });
  return waitForFile("origin");
}

async function verify() {
  browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL || "chrome", headless: true });
  const page = await browser.newPage();
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", { options: {
    protocol: "ctap2", ctap2Version: "ctap2_1", transport: "internal", hasResidentKey: true,
    hasUserVerification: true, hasPrf: true, isUserVerified: true, automaticPresenceSimulation: true,
  } });
  const initial = await startApp();
  await page.goto(initial.replace("localhost", "127.0.0.1"));
  assert.equal(new URL(page.url()).hostname, "localhost");
  await page.waitForFunction(() => !!window.probe);
  await page.evaluate(async () => {
    await window.probe.verifyPasskey();
    await window.probe.localPost("/marker");
  });
  const envelope = await waitForFile("connections.vault");
  assert(!envelope.includes("private-gradebook-marker") && !envelope.includes("db/sqlite"));
  await page.goto("about:blank");
  stopApp();
  const next = await startApp();
  const ticket = await waitForFile("delivered");
  await page.goto(next);
  await page.waitForFunction(() => !!window.probe);
  await page.evaluate(async ticket => {
    await window.probe.verifyPasskey(ticket);
    for (const operation of [() => window.probe.completePasskey(), () => window.probe.localPost("/api/passkey/claim", { ticket })]) {
      let denied = false;
      try { await operation(); } catch (e) { denied = /expired|belongs to another|already used/.test(e.message); }
      if (!denied) throw Error("Passkey replay or cross-session completion was accepted");
    }
  }, ticket);
  assert.equal(await waitForFile("verified"), "verified");
  console.log("Packaged restart, system-browser handoff, credential verification, replay rejection and decrypted marker passed.");
}

verify().catch(error => { console.error(error.message); process.exitCode = 1; })
  .finally(async () => { try { stopApp(); } finally { await browser?.close(); } });

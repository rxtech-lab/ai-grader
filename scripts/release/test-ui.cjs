const { execFileSync, spawn } = require("node:child_process");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require(require.resolve("playwright", { paths: [process.env.BROWSER_TOOLS] }));

async function checkMarkup(notes) {
  await notes.getByRole("heading", { name: "Grading improvements", level: 2 }).waitFor();
  assert.equal(await notes.getByRole("listitem").count(), 2);
  assert.equal(await notes.locator("strong").textContent(), "gradebooks");
  assert.equal(await notes.locator("pre code").textContent(), "grader --build-info\n");
  assert.equal(await notes.getByRole("link", { name: "Release guide" }).getAttribute("href"), "https://github.com/rxtech-lab/ai-grader/blob/v1.2.3/docs/guides/releases.md");
  assert.equal(await notes.getByRole("table").count(), 1);
  assert.equal(await notes.locator("aside").count(), 0);
}

function checkNotes(page, title) {
  return checkMarkup(page.getByRole("dialog", { name: title }).getByRole("article", { name: "Bundled release notes" }));
}

async function check() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "grader-ci-"));
  const server = spawn(path.resolve(process.argv[2]), ["--no-open", "--addr", "127.0.0.1:0", "--data-dir", dir],
    { cwd: dir, stdio: ["ignore", "pipe", "inherit"] });
  const closed = new Promise((resolve) => server.once("exit", resolve));
  let browser;
  try {
    const address = await new Promise((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error("Service did not announce its listening address")), 20000);
      server.stdout.on("data", (data) => {
        const url = data.toString().match(/http:\/\/(?:localhost|127\.0\.0\.1):(\d+)/);
        if (url) { clearTimeout(timer); resolve("http://127.0.0.1:" + url[1]); }
      });
      server.on("error", reject);
      server.on("exit", (code) => { clearTimeout(timer); reject(new Error("Service exited " + code)); });
    });
    browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL });
    const page = await browser.newPage({ viewport: { width: 412, height: 820 }, colorScheme: "dark" });
    await page.goto(address);
    await page.getByRole("dialog", { name: "Set up a database" }).waitFor();
    if (new URL(page.url()).hostname !== "localhost") throw new Error("IP entry did not canonicalize to localhost");
    const dest = path.join(dir, "new-class.db");
    await page.getByLabel("SQLite file path").fill(dest);
    await page.getByRole("button", { name: "Test connection" }).click();
    await page.getByText(/valid destination/i).waitFor();
    if (fs.existsSync(dest)) throw new Error("Testing a draft created its SQLite file");
    await page.getByRole("combobox", { name: "Database type" }).click();
    await page.getByRole("option", { name: "PostgreSQL" }).click();
    const input = page.getByLabel("PostgreSQL connection string");
    if (await input.getAttribute("type") !== "password") throw new Error("Connection string is not masked");
    const record = { version: "v1.2.3", build: 93, commit: "a".repeat(40), channel: "release", notesVersion: "v1.2.3",
      notes: "## Grading improvements\n\n- Open **gradebooks**\n- [Release guide](docs/guides/releases.md)\n\n```sh\ngrader --build-info\n```\n\n| OS | Result |\n| --- | --- |\n| macOS | Pass |\n\n<aside>Raw markup</aside>" };
    await page.route("**/api/build", route => route.fulfill({ json: record }));
    await page.getByRole("button", { name: "Close", exact: true }).click();
    await page.getByRole("button", { name: "Admin", exact: true }).click();
    await page.getByRole("button", { name: "About", exact: true }).click();
    await checkNotes(page, "About AI Grader");
    const checkUpdates = page.getByRole("button", { name: "Check for Updates…" });
    assert.equal(await checkUpdates.count(), 0);
    await page.addInitScript(() => {
      let acknowledged = false;
      window.graderDesktop = {
        session: async () => undefined,
        about: async () => ({ needsAcknowledgment: !acknowledged, updateAvailable: false, checkSupported: true, canCheck: true }),
        acknowledge: async () => { acknowledged = true; },
        checkForUpdates: async () => { document.documentElement.dataset.updateChecked = "yes"; },
      };
    });
    await page.reload();
    await checkNotes(page, "Release notes");
    await page.getByRole("button", { name: "Continue" }).click();
    await page.getByRole("button", { name: "Close", exact: true }).click();
    await page.getByRole("button", { name: "Admin", exact: true }).click();
    await page.getByRole("button", { name: "About", exact: true }).click();
    await checkUpdates.click();
    await page.waitForFunction(() => document.documentElement.dataset.updateChecked === "yes");
    const fixture = path.join(dir, "record.json"), credits = path.join(dir, "Credits.html");
    fs.writeFileSync(fixture, JSON.stringify(record));
    execFileSync(process.execPath, [path.resolve(__dirname, "../../web/scripts/render-native-release-notes.mjs"), fixture, credits]);
    await page.setContent(fs.readFileSync(credits, "utf8"));
    await checkMarkup(page.locator("body"));
  } finally {
    try { await browser?.close(); } finally {
      server.kill("SIGTERM");
      await closed;
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }
}
check().catch((err) => { console.error(err); process.exitCode = 1; });

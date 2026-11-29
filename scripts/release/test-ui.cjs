const { spawn } = require("node:child_process");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require(require.resolve("playwright", { paths: [process.env.BROWSER_TOOLS] }));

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
    browser = await chromium.launch();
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
  } finally {
    try { await browser?.close(); } finally {
      server.kill("SIGTERM");
      await closed;
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }
}
check().catch((err) => { console.error(err); process.exitCode = 1; });

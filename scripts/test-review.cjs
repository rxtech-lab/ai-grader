// Use the packaged browser and a disposable gradebook to establish native review expectations.
const fs = require("node:fs/promises");
const path = require("node:path");
const os = require("node:os");
const { spawn } = require("node:child_process");
const { once } = require("node:events");
const assert = require("node:assert/strict");
const { chromium } = require(require.resolve("playwright", { paths: [process.env.BROWSER_TOOLS] }));

async function run() {
  const dir = await fs.mkdtemp(path.join(os.tmpdir(), "Grader 學生 "));
  const handins = path.join(dir, "Submitted work");
  await fs.mkdir(handins);
  const roster = "Student ID,First Name,Last Name\n001,Ada,Alpha\n002,Bo,Beta\n003,Cam,Chen\n";
  await fs.writeFile(path.join(dir, "roster.csv"), roster);
  const latestFile = "Bo_LATE_002_122_solution.txt";
  const latestNotes = "Bo_LATE_002_121_notes.txt";
  const earlierFile = "Bo_002_100_solution.txt";
  const text = "🙂\r\nanswer answer\rthird";
  await fs.mkdir(path.join(handins, "attempt-2"));
  await fs.mkdir(path.join(handins, "attempt-10"));
  await fs.writeFile(path.join(handins, "Ada_001.txt"), text);
  await fs.writeFile(path.join(handins, "Cam_LATE_003_130.txt"), text);
  await fs.writeFile(path.join(handins, "attempt-2", earlierFile), "Earlier answer");
  await fs.writeFile(path.join(handins, "attempt-10", latestNotes), text);
  await fs.writeFile(path.join(handins, "attempt-10", latestFile), text);
  const latestModified = new Date("2026-10-20T12:00:00Z");
  for (const name of [latestNotes, latestFile])
    await fs.utimes(path.join(handins, "attempt-10", name), latestModified, latestModified);
  const service = spawn(path.resolve(process.argv[2]), ["--db", path.join(dir, "grades.db"), "--addr", "127.0.0.1:0", "--no-open", "--data-dir", dir],
    { cwd: dir, stdio: ["ignore", "pipe", "inherit"] });
  const closed = once(service, "exit");
  let browser;
  try {
    const [line] = await Promise.race([once(service.stdout, "data"), closed.then(() => { throw Error("Startup failed"); })]);
    const origin = line.toString().match(/http:\/\/localhost:\d+/)[0];
    browser = await chromium.launch({ channel: process.env.CHROME_CHANNEL });
    const page = await browser.newPage();
    await page.goto(origin);
    const bo = await page.evaluate(async ({dir, handins, latestFile}) => {
      const post = async (url, body, headers = {}) => {
        const res = await fetch(url, { method: "POST", headers: { "Content-Type":"application/json", ...headers }, body: JSON.stringify(body) });
        if (!res.ok) throw Error(url + " " + await res.text());
        return res.json();
      };
      const {session} = await post("/api/passkey/session", {});
      const h = { "X-Grader-Session": session };
      const db = await (await fetch("/api/database", {headers:h})).json();
      h["X-Grader-Generation"] = db.generation;
      const base = "/api/classes/1/homeworks/proof";
      await post("/api/classes", {name:"Review fixture", courseNumber:"QA1", term:"Fall", year:2026, rosterPath:dir+"/roster.csv"}, h);
      await post("/api/classes/1/homeworks", {homework:{id:"proof",title:"Proof",totalPoints:10,questions:[{title:"Reasoning",totalPoints:10}]}}, h);
      await post(base+"/source", {path:handins}, h);
      await post(base+"/score", {studentId:"002",index:0,score:10}, h);
      const snap = await (await fetch(base, {headers:h})).json();
      const row = snap.rows.find(r => r.id === "002");
      const file = snap.files.find(f => f.name === latestFile && f.submission === row.submission);
      await post(base+"/annotation",{studentId:"002",index:0,position:-1,adjustScore:true,annotation:{
        file:file.key,page:1,textStart:3,quote:"answer",note:"Explain this step.",deducted:2}}, h);
      await post(base+"/export",{path:dir+"/grades.csv",gradedOnly:true}, h);
      return snap.submissions.find(s => s.index === row.submission);
    }, {dir, handins, latestFile});
    assert.deepEqual(bo.attempts.map(a => [a.number, a.late]), [[10, true], [2, false]]);
    assert.equal(bo.attempts[0].modifiedAt, latestModified.getTime());
    assert.deepEqual(bo.files.map(file => path.basename(file)), [latestNotes, latestFile]);
    await page.goto(origin + "/classes/1/homeworks/proof?student=002");
    const files = page.getByRole("tablist", {name:"Submission files"});
    const mark = page.getByRole("article", {name:latestFile}).locator("mark[data-mark-start='3']");
    await mark.waitFor({timeout:5000});
    assert.equal(await mark.textContent(), "answer");
    const picker = page.getByRole("button", {name:"Choose submission attempt"});
    assert.equal(await picker.textContent(), "Latest submission");
    await picker.click();
    const dialog = page.getByRole("dialog", {name:"Choose submission attempt"});
    await dialog.getByText("Attempt 10", {exact:true}).waitFor();
    assert.equal(await dialog.getByText("Late", {exact:true}).count(), 1);
    assert.equal(await dialog.getByText(/^Files modified /).count(), 2);
    await dialog.getByText("Attempt 2", {exact:true}).click();
    await page.getByRole("article", {name:earlierFile}).getByText("Earlier answer").waitFor();
    assert.equal(await page.getByRole("button", {name:"Mark", exact:true}).count(), 0);
    assert.equal(await files.getByRole("tab").count(), 1);
    await page.getByText("Explain this step.").click();
    await mark.waitFor();
    await files.getByRole("tab", {name:latestNotes,exact:true}).click();
    await page.getByRole("article", {name:latestNotes}).waitFor();
    await page.getByText("Explain this step.").click();
    await mark.waitFor();
    await page.getByRole("button", {name:"To grade",exact:true}).click();
    await page.getByText("Ada Alpha",{exact:true}).first().click();
    await page.getByRole("article", {name:"Ada_001.txt"}).waitFor();
    await page.getByRole("button", {name:/Cam Chen.*Late/}).click();
    await page.getByRole("article", {name:"Cam_LATE_003_130.txt"}).waitFor();
    assert.equal(await picker.count(), 0);
    await page.getByRole("button", {name:"Graded",exact:true}).click();
    await page.getByText("Bo Beta",{exact:true}).first().click();
    await mark.waitFor();
    const csv = await fs.readFile(path.join(dir,"grades.csv"), "utf8");
    assert.match(csv, /^002,Bo Beta,8,10,8,10,8\r?$/m);
    console.log("Latest and earlier attempts, late badges, initial annotation, student filters, and grade export verified.");
  } finally {
    await browser?.close();
    service.kill();
    await closed;
    await fs.rm(dir, {recursive:true,force:true});
  }
}
run().catch(e => { console.error(e); process.exitCode = 1; });

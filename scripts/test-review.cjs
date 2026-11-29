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
  for (const name of ["Ada_001", "Bo_002", "Cam_003"])
    await fs.writeFile(path.join(handins, name + ".txt"), "🙂\r\nanswer answer\rthird");
  await fs.writeFile(path.join(handins, "Bo_002_solution.txt"), "🙂\r\nanswer answer\rthird");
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
    await page.evaluate(async ({dir, handins}) => {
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
      const file = snap.files.find(f => f.name === "Bo_002_solution.txt" && f.submission === snap.rows.find(r => r.id === "002").submission);
      await post(base+"/annotation",{studentId:"002",index:0,position:-1,adjustScore:true,annotation:{
        file:file.key,page:1,textStart:3,quote:"answer",note:"Explain this step.",deducted:2}}, h);
      await post(base+"/export",{path:dir+"/grades.csv",gradedOnly:true}, h);
    }, {dir, handins});
    await page.goto(origin + "/classes/1/homeworks/proof?student=002");
    const files = page.getByRole("tablist", {name:"Submission files"});
    const mark = page.getByRole("article", {name:"Bo_002_solution.txt"}).locator("mark[data-mark-start='3']");
    await mark.waitFor({timeout:5000});
    assert.equal(await mark.textContent(), "answer");
    await files.getByRole("tab", {name:"Bo_002.txt",exact:true}).click();
    await page.getByRole("article", {name:"Bo_002.txt"}).waitFor();
    await page.getByText("Explain this step.").click();
    await mark.waitFor();
    await page.getByRole("button", {name:"To grade",exact:true}).click();
    await page.getByText("Ada Alpha",{exact:true}).first().waitFor();
    await page.getByText("Cam Chen",{exact:true}).first().waitFor();
    await page.getByRole("button", {name:"Graded",exact:true}).click();
    await page.getByText("Bo Beta",{exact:true}).first().waitFor();
    const csv = await fs.readFile(path.join(dir,"grades.csv"), "utf8");
    assert.match(csv, /^002,Bo Beta,8,10,8,10,8\r?$/m);
    console.log("Class 1, proof, rows 001/002/003. To grade: 001/003. Graded: 002. CSV: 002,Bo Beta,8,10,8,10,8");
  } finally {
    await browser?.close();
    service.kill();
    await closed;
    await fs.rm(dir, {recursive:true,force:true});
  }
}
run().catch(e => { console.error(e); process.exitCode = 1; });

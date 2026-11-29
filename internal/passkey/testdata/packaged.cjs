// Exercise the packaged SwiftUI controls, a system-browser handoff, and a
// service interruption on either side of the annotation storage transaction.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const {spawn,execFileSync} = require("node:child_process");
const {once} = require("node:events");
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || "playwright");
const [dir,binary,service] = process.argv.slice(2);
const windows=process.platform==="win32";
const support=path.join(dir,"support");
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let app,appPID,cli,browser,page,origin;
async function until(check,label,ms=20000){
  let last;
  for(let start=Date.now();Date.now()-start<ms;){
    try{const v=await check();if(v)return v;}catch(e){last=e;}
    await sleep(150);
  }
  if (app && app.exitCode === null) console.error(accessibility("dump").slice(0, 4800));
  throw Error("Timed out: "+label+(last?" ("+last.message+")":""));
}
async function file(name){return until(()=>fs.readFile(path.join(dir,name),"utf8"),name);}
function accessibility(action, name="", ...values) {
  if(windows) return execFileSync("powershell.exe",["-NoProfile","-NonInteractive","-ExecutionPolicy","Bypass","-File",path.join(__dirname,"accessibility.ps1"),String(appPID),action,name,...values],{encoding:"utf8",timeout:9000}).trim();
  if(action==="key"){
    const key = name==="next" ? "125 using {command down, option down}" : name==="previous" ? "126 using {command down, option down}" : "36";
    const script = `tell application "System Events" to tell (first application process whose unix id is ${app.pid})
      set frontmost to true
      if frontmost is false then return false
      key code ${key}
      return true
    end tell`;
    return execFileSync("osascript",["-e",script],{encoding:"utf8",timeout:5000}).trim();
  }
  return execFileSync(path.join(dir, "accessibility"), [String(app.pid), action, name,...values], {encoding:"utf8", timeout:5000}).trim();
}
function ax(name, press=false) {
  return accessibility(press ? "press" : "exists", name) === "true";
}
async function control(action, name, ...values) {
  return until(() => accessibility(action, name, ...values) === "true", action+" "+name);
}
async function nativeUnlock(){
  await fs.rm(path.join(dir,"handoff"),{force:true});await fs.rm(path.join(dir,"delivered"),{force:true});
  await until(()=>ax("unlock-gradebook",true),"native unlock control");
  const target=await file("handoff");await file("delivered");
  const handoff=new URL(target);assert.equal(handoff.origin,origin);assert.equal(handoff.pathname,"/passkey");
  await page.goto(origin+"/passkey?proof=1"+handoff.hash);
  await page.getByRole("button",{name:"Use passkey"}).click();
  await page.getByText(/verified.*return to the desktop/i).waitFor();
  await until(()=>ax("class-1"),"seeded class 1 in native window");
}
async function request(method,url,payload){
  return page.evaluate(async({method,url,payload})=>{
    const {localPost}=await import("/proof-client.js");
    const state=await localPost("/api/database",{},"GET");
    const {localSession}=await import("/proof-client.js");
    const res=await fetch(url,{method,headers:{"Content-Type":"application/json","X-Grader-Session":await localSession(),"X-Grader-Generation":state.generation},body:payload===undefined?undefined:JSON.stringify(payload)});
    if(!res.ok)throw Error(await res.text());return res.json();
  },{method,url,payload});
}
async function test(){
  browser=await chromium.launch({channel:process.env.CHROME_CHANNEL||"chrome"});
  page=await browser.newPage();
  await page.route("**/proof-client.js",r=>r.fulfill({path:path.join(dir,"client.js"),contentType:"text/javascript"}));
  const cdp=await page.context().newCDPSession(page);await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator",{options:{protocol:"ctap2",ctap2Version:"ctap2_1",transport:"internal",hasResidentKey:true,hasUserVerification:true,hasPrf:true,isUserVerified:true,automaticPresenceSimulation:true}});
  cli=spawn(service,["--no-open","--addr","127.0.0.1:0","--data-dir",support],{cwd:dir,stdio:["ignore","pipe","inherit"]});
  const line=(await once(cli.stdout,"data"))[0].toString();origin=line.match(/http:\/\/localhost:\d+/)[0];
  await page.goto(origin);await page.evaluate(async()=> (await import("/proof-client.js")).verifyPasskey());
  const state=await request("GET","/api/database");
  await request("POST","/api/database/activate",{generation:state.generation,profile:{kind:"sqlite",location:path.join(dir,"Saved grades.db")},create:true});
  await fs.writeFile(path.join(dir,"roster.csv"),"Student ID,First Name,Last Name\n001,Ada,Alpha\n002,Bo,Beta\n003,Cam,Chen\n");
  await request("POST","/api/classes",{name:"Native verification",courseNumber:"QA1",term:"Fall",year:2026,rosterPath:path.join(dir,"roster.csv")});
  const hw="/api/classes/1/homeworks/proof";
  await request("POST","/api/classes/1/homeworks",{homework:{id:"proof",title:"Proof",totalPoints:10,questions:[{title:"Reasoning",totalPoints:10}]}});
  const handins=path.join(dir,"學生 submissions");await fs.mkdir(handins);
  for(const id of ["Ada_001","Bo_002","Cam_003"])await fs.writeFile(path.join(handins,id+".txt"),"🙂\r\nanswer answer");
  await request("POST",hw+"/source",{path:handins});await request("POST",hw+"/score",{studentId:"002",index:0,score:10});
  const closed=once(cli,"exit");cli.kill();await closed;cli=null;
  const args=["--data-dir",support];
  if(!windows){
    const plist=path.join(path.dirname(binary),"../Info.plist");
    const value=k=>execFileSync("plutil",["-extract",k,"raw","-o","-",plist],{encoding:"utf8"}).trim();
    args.push("-AcknowledgedNotes."+value("GraderVersion")+"."+value("CFBundleVersion"),"YES");
  }
  if(windows){
    await fs.writeFile(path.join(dir,"verification-run"),"");
    app=spawn("python",[path.join(__dirname,"../../../scripts/windows_activation.py"),binary,...args],{cwd:dir,stdio:["pipe","pipe","inherit"]});
    appPID=Number((await Promise.race([once(app.stdout,"data"),once(app,"exit").then(()=>{throw Error("Package activation failed");})]))[0].toString().trim());
  } else {app=spawn(binary,args,{cwd:dir,env:{...process.env,GRADER_PROBE_DIR:dir},stdio:["ignore","ignore","inherit"]});appPID=app.pid;}
  app.on("exit",(code,signal)=>console.log("Test desktop exited",code??signal));
  origin=await file("origin");await nativeUnlock();
  await until(()=>ax("homework-proof",true),"native homework");
  if(windows && !ax("student-002"))await control("press","Students");
  await until(()=>ax("student-002"),"Bo in native queue");
  console.log("The native app opened the existing passkey vault, class 1, and student 002 through a system-browser handoff.");
  if(windows)await control("press","Queue filter");
  await control("press","To grade");
  await control("focus","score-001-0");
  await control("set","score-001-0","7");
  await control("key","next");
  await control("focused","score-003-0");
  await until(async()=>(await request("GET",hw)).records.find(r=>r.student.studentId==="001").grades[0]?.score===7,"Ada's saved score");
  await until(()=>!ax("student-001"),"release Ada's row pin");
  console.log("Advancing from Ada's score field saved 7, skipped Bo and focused Cam's matching criterion.");
  if(windows){if(!ax("Queue filter"))await control("press","Students");await control("press","Queue filter");}
  await control("press","All");
  await control("focus","score-003-0");await control("set","score-003-0","5");
  await request("POST",hw+"/score",{studentId:"003",index:0,score:3});
  await sleep(300);assert.equal(accessibility("value","score-003-0"),"5","live update replaced a draft");
  await fs.writeFile(path.join(dir,"delay-score"),"");
  await control("key","previous");await control("focused","score-002-0");
  await until(()=>fs.stat(path.join(dir,"score-in-flight")),"C's pending save");
  await fs.writeFile(path.join(dir,"fail-score"),"");
  await sleep(300);assert.equal(accessibility("value","score-002-0"),"10");
  await control("key","next");await control("focused","score-003-0");await control("exists","Test score rejected");
  assert.equal(accessibility("value","score-003-0"),"5");
  console.log("A live update and a delayed failed save kept Cam's draft and error bound to Cam.");
  for(const stage of ["before","after"]){
    if(!["001","002","003"].some(id=>ax("score-"+id+"-0")))await control("press","homework-proof");
    if(windows){
      if(!ax("Queue filter"))await control("press","Students");
      await control("press","Queue filter");
    }
    await control("press","All");
    if(windows)await control("select","student-002");
    else if(!ax("score-002-0")){
      const from=await until(()=>["001","003"].find(id=>ax("score-"+id+"-0")),"current score field");
      await control("focus","score-"+from+"-0");
      await control("key",from==="003"?"previous":"next");
    }
    await control("focus","score-002-0");await control("set","score-002-0","10");await control("key","return");
    if(!windows)await control("press","mark-selection");
    await control("focus","submission-passage");await control("range","submission-passage","3","6");
    if(windows)await control("press","mark-selection");else await control("key","return");
    await control("focus","annotation-comment");await control("set","annotation-comment",stage);
    await control("focus","annotation-deduction");await control("set","annotation-deduction","2");
    await control("press","adjust-score");
    await fs.writeFile(path.join(dir,"crash-at"),stage);await fs.rm(path.join(dir,"origin"),{force:true});
    await control("press","Save");
    await until(()=>ax("Restart Service",true),"restart after "+stage);
    origin=await file("origin");await nativeUnlock();
    await until(async()=>(await fs.readdir(path.join(support,"Pending Reviews"))).length===0,"native edit replay");
    const saved=(await request("GET",hw)).records.find(r=>r.student.studentId==="002").grades[0];
    assert.equal(saved.score,8);assert.equal(saved.annotations.filter(m=>m.note===stage).length,1);assert.equal(saved.annotations.at(-1).textStart,3);
    const out=path.join(dir,stage+".csv");await request("POST",hw+"/export",{path:out,gradedOnly:true});
    assert.match(await fs.readFile(out,"utf8"),/^002,Bo Beta,8,10,8,10,8$/m);
    const old=saved.annotations.at(-1);
    const {confirmation}=await request("POST","/api/recycle-bin/confirm-delete",{path:hw+"/annotation"});
    await page.evaluate(async({hw,old,confirmation})=>{
      const api=await import("/proof-client.js");const db=await api.localPost("/api/database",{},"GET");
      const res=await fetch(hw+"/annotation",{method:"POST",headers:{"Content-Type":"application/json","X-Grader-Session":await api.localSession(),"X-Grader-Generation":db.generation,"X-Grader-Delete-Token":confirmation},body:JSON.stringify({studentId:"002",index:0,position:0,expected:old,annotation:null})});if(!res.ok)throw Error(await res.text());
    },{hw,old,confirmation});
  }
  console.log("Before-commit and lost-response restarts recovered one two-point mark and 8/10 in the gradebook and CSV.");
}
test().catch(e=>{console.error(e);process.exitCode=1;}).finally(async()=>{if(windows)app?.stdin.end();else app?.kill();cli?.kill();await browser?.close();});

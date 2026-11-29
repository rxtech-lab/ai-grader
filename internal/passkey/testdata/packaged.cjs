// Exercise the packaged SwiftUI controls, a system-browser handoff, and a
// service interruption on either side of the annotation storage transaction.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const {spawn,execFileSync} = require("node:child_process");
const {once} = require("node:events");
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || "playwright");
const [dir,binary,service] = process.argv.slice(2);
const support=path.join(dir,"support");
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
let app,cli,browser,page,origin;
async function until(check,label,ms=20000){
  let last;
  for(let start=Date.now();Date.now()-start<ms;){
    try{const v=await check();if(v)return v;}catch(e){last=e;}
    await sleep(150);
  }
  throw Error("Timed out: "+label+(last?" ("+last.message+")":""));
}
async function file(name){return until(()=>fs.readFile(path.join(dir,name),"utf8"),name);}
function ax(name,press=false){
  const script=`tell application "System Events"
    set target to first application process whose unix id is ${app.pid}
    tell target
      if count of windows is 0 then return false
      repeat with itemRef in entire contents of window 1
        try
          if (value of attribute "AXIdentifier" of itemRef as text) is "${name}" then
            ${press?'perform action "AXPress" of itemRef':''}
            return true
          end if
        end try
        try
          if (name of itemRef as text) is "${name}" or (description of itemRef as text) is "${name}" then
            ${press?'perform action "AXPress" of itemRef':''}
            return true
          end if
        end try
      end repeat
    end tell
    return false
  end tell`;
  return execFileSync("osascript",["-e",script],{encoding:"utf8",timeout:4000}).trim()==="true";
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
  const plist=path.join(path.dirname(binary),"../Info.plist");
  const value=k=>execFileSync("plutil",["-extract",k,"raw","-o","-",plist],{encoding:"utf8"}).trim();
  app=spawn(binary,["--data-dir",support,"-AcknowledgedNotes."+value("GraderVersion")+"."+value("CFBundleVersion"),"YES"],{cwd:dir,env:{...process.env,GRADER_PROBE_DIR:dir},stdio:"ignore"});
  origin=await file("origin");await nativeUnlock();
  await until(()=>ax("homework-proof",true),"native homework");
  await until(()=>ax("student-002"),"Bo in native queue");
  console.log("Native SwiftUI opened the existing passkey vault, class 1, and student 002 through a system-browser handoff.");
  const snap=await request("GET",hw), db=await request("GET","/api/database");
  const row=snap.rows.find(r=>r.id==="002"), f=snap.files.find(f=>f.submission===row.submission);
  // Persist the same wire record as the native editor, then interrupt the request.
  for(const stage of ["before","after"]){
    await request("POST",hw+"/score",{studentId:"002",index:0,score:10});
    const operationId=require("node:crypto").randomUUID();
    const edit={operationId,gradebookId:db.gradebookId,studentId:"002",index:0,position:-1,adjustScore:true,annotation:{file:f.key,page:1,quote:"answer",textStart:3,note:stage,deducted:2}};
    const journal=path.join(support,"Pending Reviews");await fs.mkdir(journal,{recursive:true,mode:0o700});
    await fs.writeFile(path.join(journal,operationId),JSON.stringify({route:hw,edit}),{mode:0o600});
    await fs.writeFile(path.join(dir,"crash-at"),stage);await fs.rm(path.join(dir,"origin"),{force:true});
    await assert.rejects(request("POST",hw+"/annotation",edit));
    await until(()=>ax("Restart Service",true),"restart after "+stage);
    origin=await file("origin");await nativeUnlock();
    await until(async()=>!(await fs.readdir(journal)).includes(operationId),"native edit replay");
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
test().catch(e=>{console.error(e);process.exitCode=1;}).finally(async()=>{app?.kill();cli?.kill();await browser?.close();});

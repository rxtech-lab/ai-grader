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
let app,appPID,cli,browser,page,origin,sparkle,updatedPID,originalResolution;
async function until(check,label,ms=20000){
  let last;
  for(let start=Date.now();Date.now()-start<ms;){
    try{const v=await check();if(v)return v;}catch(e){last=e;}
    await sleep(150);
  }
  if (app && app.exitCode === null) {
    try { console.error(accessibility("dump").slice(0,4800)); } catch { console.error("Could not read the full accessibility tree."); }
  }
  throw Error("Timed out: "+label+(last?" ("+last.message+")":""));
}
async function file(name){return until(()=>fs.readFile(path.join(dir,name),"utf8"),name);}
function accessibility(action, name="", ...values) {
  if(windows) return execFileSync("powershell.exe",["-NoProfile","-NonInteractive","-ExecutionPolicy","Bypass","-File",path.join(__dirname,"accessibility.ps1"),String(appPID),action,name,...values],{encoding:"utf8",timeout:9000}).trim();
  if(action==="activate"){
    execFileSync("open",["-a",path.resolve(path.dirname(binary),"../..")],{timeout:5000});
    return "true";
  }
  if(action==="key"){
    const key = name==="next" ? "125 using {command down, option down}" : name==="previous" ? "126 using {command down, option down}" : name==="quit" ? "12 using {command down}" : "36";
    const script = `tell application "System Events" to tell (first application process whose unix id is ${appPID})
      set frontmost to true
      if frontmost is false then return false
      key code ${key}
      return true
    end tell`;
    return execFileSync("osascript",["-e",script],{encoding:"utf8",timeout:5000}).trim();
  }
  return execFileSync(path.join(dir, "accessibility"), [String(appPID), action, name,...values], {encoding:"utf8", timeout:5000}).trim();
}
function ax(name, press=false) {
  return accessibility(press ? "press" : "exists", name) === "true";
}
async function control(action, name, ...values) {
  return until(() => {
    const result=accessibility(action,name,...values);
    if(result==="true")return true;
    if(result && result!=="false")throw Error(result);
    return false;
  },action+" "+name);
}
async function setQueueFilter(name) {
  if(windows){
    if(!ax("Queue filter"))await control("press","Students");
    await control("press","Queue filter");
    await control("press",name);
    return;
  }
  await until(()=>{
    if(accessibility("value","Queue filter")===name)return true;
    if(accessibility("click-menu-item",name)!=="true")ax("Queue filter",true);
    return false;
  },"queue filter set to "+name);
}
function display(action,value="") {
  return execFileSync("powershell.exe",["-NoProfile","-NonInteractive","-ExecutionPolicy","Bypass","-File",path.join(__dirname,"display.ps1"),action,String(appPID),value],{encoding:"utf8",timeout:25000}).trim();
}
async function windowState(){
  const id=require("node:crypto").randomUUID();
  const request=path.join(dir,"window-state.request");
  await fs.writeFile(request+".tmp",id);
  await fs.rename(request+".tmp",request);
  return until(async()=>{
    const state=JSON.parse(await fs.readFile(path.join(dir,"window-state.json"),"utf8"));
    return state.id===id && state;
  },"WinUI window state");
}
async function assertSelection(field,expected){
  const state=await windowState();
  assert.equal(state.focus,field,"focused native text box");
  assert.equal(state.selected,expected,"selected native text at "+state.start+" for "+state.length+" UTF-16 units");
}
async function windowsAppearanceChecks(hw) {
  const dpi=display("dpi"), contrast=display("getContrast"), theme=display("getTheme");
  const failures=[];
  async function check(label,work){
    try { await work(); } catch (error) {
      failures.push(error);
      console.error(label+":",error.message);
      await readyWindowsEditor();
    }
  }
  try {
    for (const scale of ["125","150","200"]) {
      if(display("scale",scale)!=="true"){
        console.log("The runner display did not expose "+scale+"% scaling. Its measured scale is "+display("dpi")+"%.");
        continue;
      }
      await check(scale+"% scale",async()=>{
        await windowsResizeChecks(hw);
        assert.equal(display("dpi"),scale);
        assert.equal(Math.round((await windowState()).scale*100),Number(scale));
      });
    }
    await readyWindowsEditor();
    for (const mode of ["0","1"]) {
      display("theme",mode);
      await selectWindowsStudent("002");
      await control("focus","score-002-0");
      assert.equal(accessibility("value","score-002-0"),"10");
      assert.equal(display("getTheme"),mode);
      await until(async()=>(await windowState()).theme===(mode==="0"?"Dark":"Light"),"WinUI applied the requested appearance");
    }
    await check("High contrast",async()=>{
      display("contrast","1");
      assert.equal(display("getContrast"),"1");
      await until(async()=>(await windowState()).contrast,"WinUI reported high contrast");
      await control("focus","score-002-0");await control("key","next");await control("focused","score-003-0");
      console.log("Windows light, dark and high-contrast settings retained accessible score fields and keyboard navigation.");
    });
    const reader=display("startReader");
    try {
      await selectWindowsStudent("003");
      await control("focus","score-003-0");await control("focused","score-003-0");
      await control("key","narratorPass");await control("key","previous");
      await sleep(300);
      if(accessibility("focused","score-002-0")!=="true"){
        await selectWindowsStudent("002");await control("focus","score-002-0");
        console.log("Narrator kept its table-navigation shortcut; its accessible student queue selected Bo.");
      }
      await control("focused","score-002-0");
      await control("key","narratorRead");assert.equal(accessibility("value","score-002-0"),"10");
      await control("set","score-002-0","22");await control("key","narratorPass");await control("key","return");
      await control("exists","Enter a score from 0 to 10.");await control("focused","score-002-0");
      await control("key","narratorPass");await control("key","escape");
      assert.equal(accessibility("value","score-002-0"),"10");
      console.log("With Narrator running, Bo’s score field had keyboard focus, retained an invalid edit with an accessible error, and reverted to 10 on Escape.");
    } finally { display("stopReader",reader); }
  } finally {
    display("contrast",contrast);display("theme",theme);display("scale",dpi);
  }
  if(failures.length)throw failures[0];
}
async function readyWindowsEditor(){
  accessibility("resize","1350");
  if(ax("homework-proof"))await control("press","homework-proof");
  if(!ax("score-002-0"))await selectWindowsStudent("002");
  await control("focus","score-002-0");
  await control("set","score-002-0","10");await control("key","return");
}
async function selectWindowsStudent(id){
  if(!ax("student-"+id))await control("key","search");
  await control("select","student-"+id);
  if(!ax("score-"+id+"-0"))await control("key","grades");
}
async function windowsResizeChecks(hw) {
  console.log("Windows wide workspace:",accessibility("resize","1350"));
  if (!ax("student-002")) await control("press","Students");
  await control("select","student-002");
  accessibility("resize","1000");
  await until(()=>!ax("student-002"),"queue moves to the medium-width overlay");
  await control("exists","score-002-0");await control("key","search");await control("focused","Search students");
  await control("exists","student-002");await control("key","back");
  accessibility("resize","1350");
  await control("exists","student-002");
  await control("focus","submission-passage");await control("range","submission-passage","3","6");
  await control("focus","score-002-0");await control("set","score-002-0","09.5");await control("range","score-002-0","1","2");
  await assertSelection("score-002-0","9.");
  const scale=accessibility("resize","780");
  await control("focused","score-002-0");
  assert.equal(accessibility("value","score-002-0"),"09.5");await assertSelection("score-002-0","9.");
  await control("set","score-002-0","22");await control("key","back");await control("focused","score-002-0");await control("exists","Enter a score from 0 to 10.");
  await control("key","escape");assert.equal(accessibility("value","score-002-0"),"10");
  await control("key","escape");await control("focused","submission-passage");
  await assertSelection("submission-passage","answer");
  await control("range","submission-passage","3","6");await control("key","grades");await control("focused","score-002-0");
  for(const key of ["tab","tab","tab","tab","shiftTab","shiftTab"]){
    await control("key",key);
    await until(()=>accessibility("focusedInside","grades-editor")==="true" || accessibility("focused","Grade pane width")==="true","Tab stays in the Grades overlay");
  }
  await control("focus","score-002-0");
  await control("set","score-002-0","9");await control("key","return");await control("focused","score-002-0");
  await until(async()=>(await request("GET",hw)).records.find(r=>r.student.studentId==="002").grades[0]?.score===9,"Enter committed");
  await control("set","score-002-0","10");await control("key","back");await control("focused","submission-passage");
  await assertSelection("submission-passage","answer");
  await control("key","grades");await control("focused","score-002-0");await control("set","score-002-0","8.5");
  await control("mouse","dismiss");await control("focused","submission-passage");
  await until(async()=>(await request("GET",hw)).records.find(r=>r.student.studentId==="002").grades[0]?.score===8.5,"light-dismiss committed");
  await control("key","grades");await control("focused","score-002-0");await control("set","score-002-0","10");
  await control("mouse","back");await control("focused","submission-passage");await assertSelection("submission-passage","answer");
  await control("key","back");await control("exists","homework-proof");
  console.log("Windows narrow editing, selection, Enter, Escape, Back and passage restoration passed at",scale);
  accessibility("resize","1350");await control("press","homework-proof");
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
async function homeworkCommand(name){
  if (windows) await control("press","MoreButton");
  else await control("press","Homework");
  await control("press",name+(windows?"":"…"));
}
async function nativeExport(output){
  if(!["001","002","003"].some(id=>ax("score-"+id+"-0")))await control("press","homework-proof");
  await homeworkCommand("Export Grades");
  await control("press",windows?"Graded only":"Graded students only");
  await control("press",windows?"Choose Destination…":"Export…");
  if(windows)await control("saveFile",output);
  else {
    await control("exists","Save");
    const script=`on run argv
      tell application "System Events" to tell (first application process whose unix id is (item 1 of argv as integer))
        set frontmost to true
        keystroke "g" using {command down, shift down}
        delay 0.5
        keystroke (item 2 of argv)
        key code 36
      end tell
    end run`;
    execFileSync("osascript",["-e",script,String(appPID),path.dirname(output)],{timeout:9000});
    const targetFolder=path.basename(path.dirname(output));
    await until(()=>accessibility("value","where popup")===targetFolder || (!ax("where popup") && ax(targetFolder)),"selected folder in the native Save panel");
    await control("focus","saveAsNameTextField");
    await control("set","saveAsNameTextField",path.basename(output));
    assert.equal(accessibility("value","saveAsNameTextField"),path.basename(output));
    execFileSync("osascript",["-e",`tell application "System Events" to tell (first application process whose unix id is ${appPID}) to key code 48`]);
    await control("press","OKButton");
  }
  const csv=await until(async()=>{
    try {return await fs.readFile(output,"utf8");}
    catch (error){throw Error(error.message+"; CSV files in the selected folder: "+(await fs.readdir(path.dirname(output))).filter(name=>name.endsWith(".csv")).join(", "));}
  },"the native Save dialog exported the gradebook");
  assert.match(csv,/^002,Bo Beta,8,10,8,10,8$/m);
  console.log("The native export dialog wrote Bo’s saved 8/10 and criterion score to the selected CSV.");
}
async function documentChecks(hw,student){
  const {PDFDocument,PDFName,PDFDict,PDFRawStream,degrees}=require("../../input/third_party/pdf-lib/pdf-lib.min.js");
  const fixture=require("../../input/testdata/review-rotations.json");
  const folder=path.join(dir,"Reviewed pages 文檔");
  await fs.mkdir(folder);
  const pdf=await PDFDocument.create();
  for(const {rotation} of fixture.pages){
    const sheet=pdf.addPage([300,400]);
    sheet.setCropBox(...fixture.crop);sheet.setRotation(degrees(rotation));
    sheet.drawText("Reviewed page at "+rotation+" degrees",{x:42,y:110,size:12});
  }
  const person={ "001":"Ada","002":"Bo","003":"Cam" }[student];
  await fs.writeFile(path.join(folder,person+"_"+student+"_a.pdf"),await pdf.save());
  await fs.copyFile(path.join(__dirname,"../../viewer/testdata/illustrated-table.docx"),path.join(folder,person+"_"+student+"_b.docx"));
  if(process.env.GRADER_TEST_NATIVE_FILES){
    await homeworkCommand("Submission Files");
    const field=windows?"Submission path":"Submission folder";
    await control("focus",field);await control("set",field,folder);await control("press","Import");
    await until(async()=>(await request("GET",hw)).files.some(f=>f.name.endsWith("_b.docx")),"native submission import");
  } else await request("POST",hw+"/source",{path:folder});
  const session=await request("GET",hw),db=await request("GET","/api/database");
  const owner=session.rows.find(row=>row.id===student);
  const files=session.files.filter(file=>file.submission===owner.submission);
  const rotated=files.find(file=>file.kind==="pdf"),office=files.find(file=>file.kind==="document");
  assert(rotated && office,"both native review files were imported");
  for(const [index,info] of fixture.pages.entries()){
    await request("POST",hw+"/annotation",{studentId:student,index:0,position:-1,operationId:require("node:crypto").randomUUID(),gradebookId:db.gradebookId,
      annotation:{file:rotated.key,page:index+1,bounds:fixture.bounds,note:"Rotation "+info.rotation}});
  }
  await control("exists","Rotation 270");
  async function download(file,kind){
    const route=hw+"/files/"+file.id+"/"+kind+"?student="+encodeURIComponent(student)+"&homeworkGeneration="+session.generation;
    const bytes=await page.evaluate(async route=>{
      const api=await import("/proof-client.js"),db=await api.localPost("/api/database",{},"GET");
      const response=await fetch(route,{headers:{"X-Grader-Session":await api.localSession(),"X-Grader-Generation":db.generation}});
      if(!response.ok)throw Error(await response.text());
      return Array.from(new Uint8Array(await response.arrayBuffer()));
    },route);
    return PDFDocument.load(new Uint8Array(bytes));
  }
  const output=await download(rotated,"annotated");
  for(const [index,sheet] of output.getPages().entries()){
    const annotations=sheet.node.Annots();
    assert.equal(annotations.size(),1);
    const mark=annotations.lookup(0,PDFDict);
    assert.deepEqual(mark.get(PDFName.of("Rect")).asArray().map(n=>n.asNumber()),fixture.pages[index].rect);
    assert(mark.get(PDFName.of("Contents")).decodeText().includes("Rotation "+fixture.pages[index].rotation));
  }
  const layout=await download(office,"pdf");
  assert(layout.getPageCount()>=1);
  assert(layout.context.enumerateIndirectObjects().some(([,obj])=>obj instanceof PDFRawStream && obj.dict.get(PDFName.of("Subtype"))===PDFName.of("Image")),"Office preview lost the embedded illustration");
  await control("press","Rotation 270");await control("exists","annotation-comment");await control("press",windows?"Cancel":"Close");
  console.log("The installed service converted the illustrated Office fixture and exported all four cropped PDF rotations at their original bounds. The native inspector reopened the saved page mark.");
}
async function test(){
  browser=await chromium.launch({channel:process.env.CHROME_CHANNEL||"chrome"});
  page=await browser.newPage();
  await page.route("**/proof-client.js",r=>r.fulfill({path:path.join(dir,"client.js"),contentType:"text/javascript"}));
  const cdp=await page.context().newCDPSession(page);await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator",{options:{protocol:"ctap2",ctap2Version:"ctap2_1",transport:"internal",hasResidentKey:true,hasUserVerification:true,hasPrf:true,isUserVerified:true,automaticPresenceSimulation:true}});
  if((!windows && process.env.GRADER_PREVIOUS_APP) || (windows && process.env.GRADER_WINDOWS_UPGRADE)){
    const socket=require("node:net").createServer();
    socket.listen(0,"127.0.0.1");await once(socket,"listening");
    const {port}=socket.address();await new Promise(resolve=>socket.close(resolve));
    const launchArgs=["--addr","127.0.0.1:"+port,"--data-dir",support];
    cli=windows ? spawn("python",[path.join(__dirname,"../../../scripts/windows_activation.py"),binary,...launchArgs],{cwd:dir,stdio:["pipe","pipe","inherit"]})
        : spawn(path.join(process.env.GRADER_PREVIOUS_APP,"Contents/MacOS/AI Grader"),launchArgs,{cwd:dir,stdio:"ignore"});
    origin="http://localhost:"+port;
    await until(async()=>{const r=await fetch(origin);return r.ok;},"previous installed app");
  } else {
    cli=spawn(service,["--no-open","--addr","127.0.0.1:0","--data-dir",support],{cwd:dir,stdio:["ignore","pipe","inherit"]});
    const line=(await once(cli.stdout,"data"))[0].toString();origin=line.match(/http:\/\/localhost:\d+/)[0];
  }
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
  const closed=once(cli,"exit");
  if(windows && process.env.GRADER_WINDOWS_UPGRADE)cli.stdin.end();else cli.kill();
  await closed;cli=null;
  if(windows && process.env.GRADER_WINDOWS_UPGRADE){
    execFileSync("pwsh",["-NoProfile","-NonInteractive","-File",path.join(__dirname,"../../../scripts/test-packaged-passkey.ps1"),"-ApplyUpgrade","-Package",process.env.GRADER_WINDOWS_UPGRADE],{stdio:"inherit"});
  }
  const args=["--data-dir",support];
  if(!windows){
    if(process.env.GRADER_TEST_SPARKLE)sparkle=await require("./sparkle.cjs").prepare(dir,binary);
    const plist=path.join(path.dirname(binary),"../Info.plist");
    const value=k=>execFileSync("plutil",["-extract",k,"raw","-o","-",plist],{encoding:"utf8"}).trim();
    args.push("-AcknowledgedNotes."+value("GraderVersion")+"."+value("CFBundleVersion"),"YES");
  }
  if(windows){
    args.push("--startup-log",path.join(dir,"native-errors.log"));
    if(process.env.GRADER_TEST_DISCOVERY)await fs.writeFile(path.join(dir,"check-graphical-tools"),"");
    await fs.writeFile(path.join(dir,"verification-run"),"");
    app=spawn("python",[path.join(__dirname,"../../../scripts/windows_activation.py"),binary,...args],{cwd:dir,stdio:["pipe","pipe","inherit"]});
    appPID=Number((await Promise.race([once(app.stdout,"data"),once(app,"exit").then(()=>{throw Error("Package activation failed");})]))[0].toString().trim());
  } else {
    const environment={...process.env,GRADER_PROBE_DIR:dir};
    if(process.env.GRADER_TEST_DISCOVERY)environment.PATH="/usr/bin:/bin:/usr/sbin:/sbin";
    app=spawn(binary,args,{cwd:dir,env:environment,stdio:["ignore","ignore","inherit"]});appPID=app.pid;
  }
  app.on("exit",(code,signal)=>console.log("Test desktop exited",code??signal));
  origin=await file("origin");
  if(windows && process.env.GRADER_TEST_WINDOWS_DISPLAY){
    originalResolution=display("resolution");
    console.log("Windows test desktop resolution:",originalResolution,"→",display("setResolution","largest"));
  }
  if(process.env.GRADER_TEST_DISCOVERY){
    const tools=JSON.parse(await file("graphical-tools"));
    for(const tool of ["codex","pdftoppm","soffice","codex version"])assert.equal(tools[tool],true,tool);
    console.log("The native launcher found Poppler, LibreOffice and a runnable Codex CLI from the graphical system PATH.");
  }
  if(!windows)await control("activate","");
  await control("press","unlock-gradebook");await file("delivered");
  await control("press",windows?"Cancel":"Cancel Unlock");
  await until(()=>fs.stat(path.join(dir,"canceled-handoff")),"service canceled native handoff");
  await fs.rm(path.join(dir,"delivered"),{force:true});
  await fs.rm(path.join(dir,"handoff"),{force:true});
  await control("press","unlock-gradebook");await file("delivered");
  const unsupportedURL=new URL(await file("handoff"));
  await page.goto(origin+"/passkey?proof=1"+unsupportedURL.hash);
  await page.evaluate(()=>Object.defineProperty(window,"PublicKeyCredential",{value:undefined,configurable:true}));
  await page.getByRole("button",{name:"Use passkey"}).click();
  await page.getByText(/does not support passkeys/i).waitFor();
  if(windows){
    await control("exists","the browser could not finish verification; retry unlock");
    await control("press","Close");
  } else {
    await control("activate","");
    await control("exists","handoff-error");
  }
  console.log("A browser without passkey support abandoned its handoff and the native app offered a fresh unlock.");
  await fs.rm(path.join(dir,"delivered"),{force:true});await fs.rm(path.join(dir,"origin"),{force:true});
  await fs.writeFile(path.join(dir,"stop-during-unlock"),"");
  await control("press","unlock-gradebook");
  await until(()=>fs.stat(path.join(dir,"stopped-during-unlock")),"service termination during native passkey polling");
  if(!windows)await control("activate","");
  await control("press","Restart Service");origin=await file("origin");
  if(process.env.GRADER_TEST_HANDOFF_EXPIRY){
    await fs.rm(path.join(dir,"canceled-handoff"),{force:true});
    await control("press","unlock-gradebook");
    await until(()=>fs.stat(path.join(dir,"canceled-handoff")),"three-minute handoff expiry",210000);
    if(windows)await control("press","Close");
    else {await control("activate","");await control("exists","handoff-error");}
    console.log("The expired browser handoff was canceled and the native window offered a fresh unlock.");
  }
  await nativeUnlock();
  await until(()=>ax("homework-proof",true),"native homework");
  if(windows)accessibility("resize","1350");
  if(windows && !ax("student-002"))await control("press","Students");
  await until(()=>ax("student-002"),"Bo in native queue");
  console.log("The native app opened the existing passkey vault, class 1, and student 002 through a system-browser handoff.");
  await setQueueFilter("To grade");
  if(!ax("score-001-0"))await control("select","student-001");
  await control("focus","score-001-0");
  await control("set","score-001-0","7");
  await control("key","next");
  await control("focused","score-003-0");
  await until(async()=>(await request("GET",hw)).records.find(r=>r.student.studentId==="001").grades[0]?.score===7,"Ada's saved score");
  await until(()=>!ax("student-001"),"release Ada's row pin");
  console.log("Advancing from Ada's score field saved 7, skipped Bo and focused Cam's matching criterion.");
  await setQueueFilter("All");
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
  let layoutFailure;
  if(windows){
    await control("key","previous");
    try { await windowsResizeChecks(hw); }
    catch(error) {
      layoutFailure=error;
      console.error("Windows layout check:",error.message);
      console.error("WinUI state:",await windowState());
      await readyWindowsEditor();
    }
    if(process.env.GRADER_TEST_WINDOWS_DISPLAY)try { await windowsAppearanceChecks(hw); }
    catch(error){layoutFailure??=error;console.error("Windows display check:",error.message);await readyWindowsEditor();}
  }
  for(const stage of ["before","after"]){
    if(!["001","002","003"].some(id=>ax("score-"+id+"-0")))await control("press","homework-proof");
    await setQueueFilter("All");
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
    if(stage==="after" && process.env.GRADER_TEST_NATIVE_FILES)await nativeExport(path.join(dir,"native-recovered.csv"));
    const old=saved.annotations.at(-1);
    const {confirmation}=await request("POST","/api/recycle-bin/confirm-delete",{path:hw+"/annotation"});
    await page.evaluate(async({hw,old,confirmation})=>{
      const api=await import("/proof-client.js");const db=await api.localPost("/api/database",{},"GET");
      const res=await fetch(hw+"/annotation",{method:"POST",headers:{"Content-Type":"application/json","X-Grader-Session":await api.localSession(),"X-Grader-Generation":db.generation,"X-Grader-Delete-Token":confirmation},body:JSON.stringify({studentId:"002",index:0,position:0,expected:old,annotation:null})});if(!res.ok)throw Error(await res.text());
    },{hw,old,confirmation});
  }
  console.log("Before-commit and lost-response restarts recovered one two-point mark and 8/10 in the gradebook and CSV.");
  await request("POST",hw+"/source",{path:handins});
  if(!["001","002","003"].some(id=>ax("score-"+id+"-0")))await control("press","homework-proof");
  const selected=await until(()=>["001","002","003"].find(id=>ax("score-"+id+"-0")),"selected score");
  const snapshot=await request("GET",hw), queue=snapshot.rows.find(r=>r.id===selected).queue, field="score-"+selected+"-0";
  await request("POST",hw+"/grade",{indices:[queue],regradeInstruction:"Prior run"});
  await until(()=>accessibility("value",field)==="4","native live grade");
  if(!windows)await control("exists","Prior run");
  await fs.writeFile(path.join(dir,"events-offline"),"");await until(()=>fs.stat(path.join(dir,"disconnected-stream")),"disconnected homework");
  await request("POST",hw+"/cancel",{indices:[queue]});
  await until(async()=>(await request("GET",hw)).running===0,"prior run stopped");
  const replacement=path.join(dir,"Current submissions");await fs.cp(handins,replacement,{recursive:true});
  await request("POST",hw+"/source",{path:replacement});
  const current=await request("GET",hw);assert.notEqual(current.generation,snapshot.generation);
  await request("POST",hw+"/grade",{indices:[current.rows.find(r=>r.id===selected).queue],regradeInstruction:"Current run"});
  await fs.rm(path.join(dir,"events-offline"));
  await until(()=>accessibility("value",field)==="9" && (windows || ax("Current run")) && !ax("Prior run"),
    "reconnected native grade replaced the prior run");
  async function relaunchGate(){
    await fs.rm(path.join(dir,"relaunch-result"),{force:true});
    await fs.writeFile(path.join(dir,"prepare-relaunch"),"");
    return (await until(async()=>JSON.parse(await fs.readFile(path.join(dir,"relaunch-result"),"utf8")),"relaunch gate")).ready;
  }
  assert.equal(await relaunchGate(),false);
  await control("key","quit");await control("press",windows?"Cancel":"Continue Grading");
  assert.equal((await request("GET",hw)).running,1);
  if(sparkle){
    await control("activate","");
    execFileSync("osascript",["-e",`tell application "System Events" to tell (first application process whose unix id is ${appPID}) to click menu item "Check for Updates…" of menu 1 of menu bar item 2 of menu bar 1`]);
    await control("press","Install Update");
    await until(sparkle.downloaded,"Sparkle downloaded the signed archive");
    await until(()=>["Install and Relaunch","Install and Restart"].some(name=>ax(name,true)),"Sparkle install and relaunch",60000);
    await until(async()=>JSON.parse(await fs.readFile(path.join(dir,"updater-permission"),"utf8")).ready===false,"Sparkle delegate deferred the install");
    assert.equal(sparkle.version(),sparkle.original);assert.equal((await request("GET",hw)).running,1);
    await fs.writeFile(path.join(dir,"finish-grade"),"");
    await until(()=>sparkle.version()===sparkle.next,"Sparkle replaced the disposable app",90000);
    const bundle=path.resolve(path.dirname(binary),"../..");
    updatedPID=await until(()=>{
      const pid=Number(execFileSync(path.join(dir,"accessibility"),["--pid-at",bundle],{encoding:"utf8"}).trim());
      return pid && pid!==appPID ? pid : false;
    },"the updated app relaunched");
    appPID=updatedPID;
    const previous=origin;
    origin=await until(async()=>{const url=await fs.readFile(path.join(dir,"origin"),"utf8");return url!==previous && url;},"the relaunched service opened the original workspace");
    await nativeUnlock();
    assert.equal((await request("GET",hw)).records.find(r=>r.student.studentId===selected).grades[0].score,9);
    console.log("Sparkle downloaded the signed update, waited for the active grading job, installed the new build and reopened the same gradebook with its saved score.");
    return;
  }
  await fs.writeFile(path.join(dir,"finish-grade"),"");
  await until(async()=>(await request("GET",hw)).running===0,"finished grade");
  if(process.env.GRADER_TEST_DISCOVERY)await documentChecks(hw,selected);
  assert.equal(await relaunchGate(),true);
  console.log("Reconnecting during a new homework generation replaced the previous running job and restored its current score.");
  console.log("Closing during grading offered to keep working. The relaunch gate opened only after the active job finished.");
  if(layoutFailure)throw layoutFailure;
}
test().catch(async e=>{
  console.error(e);
  if(windows)try{console.error(await fs.readFile(path.join(dir,"native-errors.log"),"utf8"));}catch{}
  process.exitCode=1;
}).finally(async()=>{
  if(windows && originalResolution)display("setResolution",originalResolution);
  if(windows)app?.stdin.end();else app?.kill();
  if(updatedPID)try{process.kill(updatedPID);}catch{}
  cli?.kill();sparkle?.close();await browser?.close();
});

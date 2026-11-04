import {chromium} from "playwright-core";
import {mkdir,writeFile} from "node:fs/promises";
const out="/home/xue/Cobble-worktrees/frontend-realignment/frontend/artifacts";
await mkdir(out,{recursive:true});
const browser=await chromium.launch({executablePath:"/opt/google/chrome/chrome",headless:true,args:["--no-sandbox"]});
const results=[];
for(const [name,width,height] of [["desktop",1440,1000],["laptop",1024,768],["mobile",390,844]]){
 const page=await browser.newPage({viewport:{width,height}});const errors=[];
 page.on("console",m=>{if(m.type()==="error")errors.push(m.text())});page.on("pageerror",e=>errors.push(e.message));
 await page.goto("http://127.0.0.1:5173/#conversations");await page.getByRole("button",{name:"Send message"}).waitFor();
 await page.screenshot({path:`${out}/${name}-conversations.png`,fullPage:true});
 const conversationOverflow=await page.evaluate(()=>({viewport:innerWidth,document:document.documentElement.scrollWidth,body:document.body.scrollWidth}));
 if(name==="desktop"){
  await page.getByRole("button",{name:"Allow once"}).click();await page.getByText("Request approved").waitFor();
  await page.getByRole("button",{name:"EV-202",exact:true}).click();await page.getByRole("heading",{name:"Decoded candidate token",exact:true}).waitFor();
  await page.screenshot({path:`${out}/desktop-evidence.png`,fullPage:true});
  await page.getByRole("button",{name:"Reports",exact:true}).click();await page.getByRole("heading",{name:"DNS tunnel analysis",exact:true}).waitFor();
  await page.screenshot({path:`${out}/desktop-reports.png`,fullPage:true});
 }
 if(name==="mobile"){
  await page.getByRole("button",{name:"Open navigation"}).click();await page.getByRole("button",{name:"Overview",exact:true}).click();await page.getByText("Good morning, Xue").waitFor();
  await page.screenshot({path:`${out}/mobile-overview.png`,fullPage:true});
 }
 await page.goto("http://127.0.0.1:5173/#overview");await page.getByText("Good morning, Xue").waitFor();await page.screenshot({path:`${out}/${name}-overview.png`,fullPage:true});
 const overviewOverflow=await page.evaluate(()=>({viewport:innerWidth,document:document.documentElement.scrollWidth,body:document.body.scrollWidth}));
 results.push({name,conversationOverflow,overviewOverflow,errors});await page.close();
}
const page=await browser.newPage({viewport:{width:1440,height:1000}});await page.goto("http://127.0.0.1:5173/#conversations");await page.getByRole("textbox",{name:"Message Cobble"}).fill("Refresh recovery verification");await page.getByRole("button",{name:"Send message"}).click();await page.getByText("Refresh recovery verification",{exact:true}).waitFor();await page.reload();await page.getByText("Refresh recovery verification",{exact:true}).waitFor();
await page.goto("http://127.0.0.1:5173/#models");await page.locator("input[value='Primary reasoning']").waitFor();await page.getByRole("button",{name:"Test connection"}).click();await page.getByText("Connection verified. Provider responded successfully.").waitFor();await page.screenshot({path:`${out}/desktop-models.png`,fullPage:true});
await page.goto("http://127.0.0.1:5173/#reports");await page.getByText("Firmware validation notes",{exact:true}).click();await page.getByRole("button",{name:"Retry from checkpoint"}).click();await page.getByText("Generation recovered from the last checkpoint.",{exact:false}).waitFor();
const checks=["tasks","challenges","tools","mcp","agents","settings"];for(const route of checks){await page.goto(`http://127.0.0.1:5173/#${route}`);await page.waitForTimeout(200);if(await page.locator("main").innerText()=== "")throw new Error(`Empty route: ${route}`)}
results.push({refreshRecovery:true,modelTest:true,reportRecovery:true,routes:checks});await writeFile(`${out}/playwright-results.json`,JSON.stringify(results,null,2));console.log(JSON.stringify(results,null,2));await browser.close();

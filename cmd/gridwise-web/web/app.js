"use strict";

const $ = (id) => document.getElementById(id);
const nf = new Intl.NumberFormat("en", {maximumFractionDigits: 1});
const compact = new Intl.NumberFormat("en", {notation: "compact", maximumFractionDigits: 2});
const fmt = (n) => Number.isFinite(n) ? nf.format(n) : "—";
const modelNames = {last_month:"Last month",seasonal_naive:"Seasonal naive",seasonal_ridge_regression:"Seasonal ridge regression",first_fit:"First-fit",greedy_resource_ratio:"Greedy ratio",exact_subset_search:"Exact optimization"};
let historyData = null, defaultScenario = null;

function el(tag, className, txt) {
  const n = document.createElement(tag);
  if (className) n.className = className;
  if (txt !== undefined) n.textContent = txt;
  return n;
}

async function api(path, options) {
  const r = await fetch(path, options);
  let body;
  try { body = await r.json(); } catch { throw new Error("Unexpected server response"); }
  if (!r.ok) throw new Error(body.error || "Request failed");
  return body;
}

function updateForecast(series, prefix) {
  $(prefix+"-forecast").textContent = series.forecast ? fmt(series.forecast.next_prediction) : "—";
  const isWater = prefix==="water";
  $(prefix+"-forecast-label").textContent = series.forecast
    ? (series.forecast.next_period.slice(0,7) + " · " + (isWater ? "unverified source units" : "MWh"))
    : (series.error || series.forecast_error || "Forecast unavailable");
  $(prefix+"-model").textContent = series.forecast
    ? "Selected: " + (modelNames[series.forecast.selected_model] || series.forecast.selected_model)
    : "";
}

function renderMAE(series,target) {
  target.replaceChildren();
  const f=series.forecast;
  if(!f){target.append(el("p","muted",series.error || series.forecast_error || "Forecast unavailable"));return;}
  const entries=[["Last month",f.naive_mae,"last_month"],["Seasonal naive",f.seasonal_naive_mae,"seasonal_naive"],["Regression",f.regression_mae,"seasonal_ridge_regression"]];
  const max=Math.max(...entries.map(x=>x[1]),1);
  for(const [name,value,key] of entries){
    const r=el("div","mae-row"),track=el("div","track");
    // CSS width is applied through a progress element to avoid HTML injection.
    const progress=document.createElement("progress");
    progress.max=max;progress.value=value;progress.className="mae-progress"+(key===f.selected_model?" best":"");
    progress.setAttribute("aria-label",name+" error: "+fmt(value));
    track.append(progress);
    r.append(el("span","",name),track,el("strong","",compact.format(value)));
    target.append(r);
  }
}

function renderChart(canvas,series,color,info){
  const w=canvas.clientWidth,h=canvas.clientHeight;
  if(!w||!h)return;
  const dpr=window.devicePixelRatio||1;
  canvas.width=Math.round(w*dpr);canvas.height=Math.round(h*dpr);
  const ctx=canvas.getContext("2d");ctx.scale(dpr,dpr);
  ctx.clearRect(0,0,w,h);
  let points=series.points||[];
  const windowValue=$("window").value;
  if(windowValue!=="all")points=points.slice(-Number(windowValue));
  if(!points.length){ctx.fillStyle="#61706d";ctx.font="13px sans-serif";ctx.textAlign="center";ctx.fillText(series.error||"No observations",w/2,h/2);info.textContent="";return;}
  const left=57,right=13,top=12,bottom=33;
  const pw=Math.max(w-left-right,1),ph=Math.max(h-top-bottom,1);
  const values=points.map(p=>p.value);
  let lo=Math.min(...values),hi=Math.max(...values);
  const range=hi-lo || Math.max(Math.abs(hi)*.1,1);
  lo=Math.max(0,lo-range*.08);hi+=range*.08;
  if(hi===lo)hi=lo+1;
  const x=(i)=>left+(points.length===1?pw/2:i/(points.length-1)*pw);
  const y=(v)=>top+(hi-v)/(hi-lo)*ph;
  ctx.font="11px sans-serif";ctx.lineWidth=1;ctx.textBaseline="middle";
  for(let i=0;i<=4;i++){
    const value=lo+(hi-lo)*i/4,yy=y(value);
    ctx.strokeStyle="#e2e9e5";ctx.beginPath();ctx.moveTo(left,yy);ctx.lineTo(w-right,yy);ctx.stroke();
    ctx.fillStyle="#63736a";ctx.textAlign="right";ctx.fillText(compact.format(value),left-7,yy);
  }
  const gradient=ctx.createLinearGradient(0,top,0,h-bottom);
  gradient.addColorStop(0,color+"32");gradient.addColorStop(1,color+"03");
  ctx.beginPath();ctx.moveTo(x(0),h-bottom);
  points.forEach((p,i)=>ctx.lineTo(x(i),y(p.value)));
  ctx.lineTo(x(points.length-1),h-bottom);ctx.closePath();ctx.fillStyle=gradient;ctx.fill();
  ctx.beginPath();points.forEach((p,i)=>i===0?ctx.moveTo(x(i),y(p.value)):ctx.lineTo(x(i),y(p.value)));
  ctx.strokeStyle=color;ctx.lineWidth=2.1;ctx.lineJoin="round";ctx.stroke();
  const last=points[points.length-1];ctx.beginPath();ctx.arc(x(points.length-1),y(last.value),3,0,2*Math.PI);ctx.fillStyle=color;ctx.fill();
  ctx.textBaseline="top";ctx.fillStyle="#63736a";ctx.textAlign="center";
  const markCount=w<400?3:5;
  const marks=new Set();
  for(let i=0;i<markCount;i++)marks.add(Math.round(i*(points.length-1)/(markCount-1)));
  for(const i of marks){
    const pos=i===0?left:i===points.length-1?w-right:x(i);
    ctx.textAlign=i===0?"left":i===points.length-1?"right":"center";
    ctx.fillText(points[i].period,pos,h-bottom+8);
  }
  info.textContent=points[0].period+" to "+last.period+" · "+points.length+" monthly observations · Last: "+fmt(last.value)+" "+(series.unit==="MWh"?"MWh":"unverified units");
  canvas.setAttribute("aria-label",series.title+": "+points[0].period+" through "+last.period+", last value "+fmt(last.value));
}

function rerender(){
  if(!historyData)return;
  renderChart($("electricity-chart"),historyData.electricity,"#197459",$("electricity-chart-info"));
  renderChart($("water-chart"),historyData.water,"#397fa1",$("water-chart-info"));
}
async function loadDashboard(){
  $("refresh").disabled=true;
  $("dashboard-status").className="notice";
  $("dashboard-status").textContent="Reading local normalized CSV files…";
  try{
    const d=await api("/api/dashboard");
    historyData=d;
    updateForecast(d.electricity,"elec");updateForecast(d.water,"water");
    $("coverage").textContent=fmt(d.electricity.points.length+d.water.points.length);
    $("coverage-label").textContent=d.electricity.points.length+" electricity months · "+d.water.points.length+" billed-water months";
    renderMAE(d.electricity,$("electricity-mae"));renderMAE(d.water,$("water-mae"));
    rerender();
    const problems=[d.electricity.error,d.water.error,d.electricity.forecast_error,d.water.forecast_error].filter(Boolean);
    $("dashboard-status").className=problems.length?"notice error":"notice";
    $("dashboard-status").textContent=problems.length?problems.join(" · "):"Local CSVs validated. Forecasts use the latest available source period, not necessarily today's date.";
  }catch(e){
    $("dashboard-status").className="notice error";$("dashboard-status").textContent=e.message;
  }finally{$("refresh").disabled=false;}
}

const fields=[
  {key:"peak_it_power_mw",name:"IT peak MW",min:.001,max:1000000},
  {key:"assumed_pue",name:"PUE",min:1,max:10},
  {key:"assumed_daily_it_utilization",name:"Daily utilization",min:.001,max:1},
  {key:"assumed_site_water_l_per_it_kwh",name:"Site water intensity",min:0,max:1000},
  {key:"synthetic_priority_points",name:"Synthetic priority",min:0,max:1000000}
];

function fillScenario(s){
  $("power-budget").value=s.budget.incremental_peak_power_mw;
  $("water-budget").value=s.budget.incremental_water_m3_per_day;
  const body=$("project-rows");body.replaceChildren();
  for(const p of s.projects){
    const row=el("tr");row.dataset.id=p.id;row.append(el("td","",p.id));
    for(const f of fields){
      const td=el("td"),input=el("input");
      input.type="number";input.min=f.min;input.max=f.max;input.step="any";input.required=true;
      input.dataset.key=f.key;input.value=p[f.key];input.setAttribute("aria-label",p.id+" "+f.name);
      td.append(input);row.append(td);
    }
    body.append(row);
  }
}

function currentScenario(){
  return {
    scenario_id:"DASHBOARD_DEMO",
    provenance:"synthetic",
    budget:{incremental_peak_power_mw:$("power-budget").valueAsNumber,incremental_water_m3_per_day:$("water-budget").valueAsNumber},
    projects:[...$("project-rows").querySelectorAll("tr")].map(row=>{
      const p={id:row.dataset.id};
      for(const input of row.querySelectorAll("input"))p[input.dataset.key]=input.valueAsNumber;
      return p;
    })
  };
}

function resource(label,used,max,cls){
  const box=el("div","resource"),top=el("div","resource-label"),track=el("div","track resource-bar "+cls);
  top.append(el("span","",label),el("strong","",fmt(used)+" / "+fmt(max)));
  const progress=el("progress","resource-progress "+cls);progress.max=max;progress.value=used;
  progress.setAttribute("aria-label",label+": "+fmt(used)+" of "+fmt(max));
  track.append(progress);box.append(top,track);return box;
}

function renderResults(report){
  const target=$("scenario-results");target.replaceChildren();
  const best=Math.max(...report.algorithm_comparison.map(r=>r.total_synthetic_priority_points));
  for(const r of report.algorithm_comparison){
    const c=el("article","result-card"+(r.total_synthetic_priority_points===best?" best":""));
    const title=el("div","result-title");title.append(el("h3","",modelNames[r.algorithm]||r.algorithm),el("span","tag "+(r.within_hypothetical_budget?"reported":"uncertain"),r.within_hypothetical_budget?"Within scenario budget":"Over budget"));
    c.append(title,el("div","result-score",fmt(r.total_synthetic_priority_points)),el("div","result-score-label","Synthetic priority points"));
    c.append(resource("Peak power (MW)",r.used_peak_power_mw,report.budget.incremental_peak_power_mw,"power"),resource("Water (m³/day)",r.used_water_m3_per_day,report.budget.incremental_water_m3_per_day,"water"));
    const selected=el("p","selection");selected.append(el("strong","","Selected: "),document.createTextNode(r.selected_project_ids.join(", ")||"None"));
    const rejected=el("p","selection");rejected.append(el("strong","","Not selected: "),document.createTextNode(r.not_selected_project_ids.join(", ")||"None"));
    c.append(selected,rejected);target.append(c);
  }
}

async function runScenario(e){
  if(e)e.preventDefault();
  if(!$("scenario-form").reportValidity())return;
  $("run").disabled=true;
  $("simulation-status").className="muted";$("simulation-status").textContent="Solving hypothetical scenario…";
  try{
    const r=await api("/api/scenario",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(currentScenario())});
    renderResults(r);$("simulation-status").textContent="Scenario completed.";
  }catch(e){$("simulation-status").className="error-text";$("simulation-status").textContent=e.message;$("scenario-results").replaceChildren(el("p","muted","No valid results."));}
  finally{$("run").disabled=false;}
}

async function loadScenario(){
  try{
    defaultScenario=await api("/api/scenario");
    fillScenario(defaultScenario);$("run").disabled=false;$("reset").disabled=false;
    await runScenario();
  }catch(e){$("simulation-status").className="error-text";$("simulation-status").textContent=e.message;}
}
$("window").addEventListener("change",rerender);
$("refresh").addEventListener("click",loadDashboard);
$("scenario-form").addEventListener("submit",runScenario);
$("reset").addEventListener("click",()=>{if(defaultScenario){fillScenario(defaultScenario);runScenario();}});
const resize=new ResizeObserver(rerender);
resize.observe($("electricity-chart"));resize.observe($("water-chart"));
loadDashboard();
loadScenario();

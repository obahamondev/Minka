const $=id=>document.getElementById(id);
const evidence=JSON.parse($("evidence").textContent);
const {ticket,files,logos,digests}=evidence;
const doc=name=>JSON.parse(files[name]);
const manifest=doc("review-manifest.json"), arch=doc("architecture.json"), review=arch.review;
const smoke=JSON.parse(evidence.smoke), run=JSON.parse(evidence.ci);
const ac=doc("acceptance.json"), plan=doc("delivery-plan.json");
const repo="https://github.com/"+run.Repository;
const src=repo+"/tree/"+run.SHA;
const dataFiles={...files,"control-smoke.json":evidence.smoke,"development.json":evidence.ci};
const escapeText=x=>String(x).replace(/[&<>"]/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;"}[c]));
const short=s=>s.replace(/^sha256:/,"").slice(0,10);
const read=(key,def)=>{try{return localStorage.getItem("mk."+key)||def;}catch{return def;}};
const remember=(key,val)=>{try{localStorage.setItem("mk."+key,val);}catch{}};
let lang=read("lang","en")==="es"?"es":"en";
let theme=read("theme","dark")==="light"?"light":"dark";
let selected=0,view="map",zoom=1;
const L=(en,es)=>lang==="es"?es:en;
const glyph={
 overview:"M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z",
 board:"M4 5v14h16V5z M9 5v14 M15 5v14 M6.5 8v5 M12 8v2 M17.5 8v4",
 ticket:"M3 5h18v5a2 2 0 0 0 0 4v5H3v-5a2 2 0 0 0 0-4z M15 5v2 M15 11v2 M15 17v2",
 design:"M3 5c4-1 6-1 9 1 3-2 5-2 9-1v14c-4-1-6-1-9 1-3-2-5-2-9-1z M12 6v14",
 activity:"M2 12h5l3-9 4 18 3-9h5",
 files:"M5 3h9l5 5v13H5z M14 3v6h5 M9 13h6 M9 17h4",
 external:"M8 5H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3 M12 3h9v9 M21 3 10 14",
 right:"M4 12h16 M14 6l6 6-6 6",
 arrow:"M7 17 17 7 M7 7h10v10",
 next:"m9 6 6 6-6 6",
 sun:"M16 12a4 4 0 1 1-8 0 4 4 0 0 1 8 0 M12 2v2 M12 20v2 M2 12h2 M20 12h2 M5 5l1.5 1.5 M17.5 17.5 19 19 M5 19l1.5-1.5 M17.5 6.5 19 5",
 moon:"M20 15A9 9 0 0 1 9 3a9 9 0 1 0 11 12Z",
 layers:"m12 3 10 5-10 5L2 8z M2 12l10 5 10-5 M2 16l10 5 10-5",
 loop:"M12 12C7 4 2 6 2 12s5 8 10 0 10-6 10 0-5 8-10 0Z",
 list:"M8 6h13 M8 12h13 M8 18h13 M3 6h.1 M3 12h.1 M3 18h.1",
 lock:"M5 10h14v11H5z M8 10V7a4 4 0 1 1 8 0v3 M12 14v3",
 shield:"m12 3 8 3v6q-1 6-8 9-7-3-8-9V6z m-3 9 2 2 4-5",
 check:"m5 12 4 4 10-10",
 circle:"M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0 M8 12l3 3 5-6",
 clock:"M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0 M12 7v5l3 2",
 download:"M12 3v12 M6 9l6 6 6-6 M4 16v5h16v-5",
 code:"m7 7-5 5 5 5 M17 7l5 5-5 5 M14 4l-4 16",
 branch:"M6 3v14 M9 18a3 3 0 1 1-6 0 3 3 0 1 1 6 0 M21 6a3 3 0 1 1-6 0 3 3 0 1 1 6 0 M18 9q0 7-9 9",
 cube:"m12 2 9 5v10l-9 5-9-5V7z M3 7l9 5 9-5 M12 12v10 M7 5l9 5",
 db:"M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0 M4 6v12a8 3 0 0 0 16 0V6 M4 12a8 3 0 0 0 16 0",
 browser:"M3 4h18v16H3z M3 9h18 M6 6.5h.1 M9 6.5h.1",
 enlarge:"M4 10V4h6 M14 4h6v6 M4 14v6h6 M14 20h6v-6",
 plus:"M5 12h14 M12 5v14",minus:"M5 12h14",
 close:"M5 5l14 14 M5 19 19 5",
 inbox:"M3 14l3-9h12l3 9v5H3z M3 14h5l2 2h4l2-2h5",
 scan:"M4 9V4h5 M15 4h5v5 M4 15v5h5 M20 15v5h-5 M2 12h20",
 rocket:"M9 14C11 7 16 3 21 3c0 6-3 11-10 13Z M9 14l-5-1 4-5 4 1 M11 16l1 5 5-4-1-4 M3 21l4-4",
 pulse:"M16 12a4 4 0 1 0-8 0 4 4 0 1 0 8 0 M4 7q-3 5 0 10 M20 7q3 5 0 10",
 info:"M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0 M12 11v5 M12 8h.1",
 menu:"M4 6h16 M4 12h16 M4 18h16",
 image:"M3 4h18v16H3z M3 17l5-5 4 4 3-3 6 5 M16 9h.1",
};
const icon=(name,size=18)=>`<svg class="i" aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round"><path d="${glyph[name]}"/></svg>`;
const ext=(url,label,cls="subtle")=>`<a class="${cls}" href="${url}" target="_blank" rel="noopener noreferrer">${label}${icon("external",14)}</a>`;
const link=(page,label,cls="subtle",arrow="right")=>`<a class="${cls}" href="#${page}">${label}${arrow?icon(arrow,16):""}</a>`;
const btn=(a,txt,hint=txt,cls="small")=>`<button type="button" data-act="${a}" class="${cls}" aria-label="${escapeText(hint)}" title="${escapeText(hint)}">${txt}</button>`;
const chip=(label,kind="")=>`<span class="chip ${kind}">${label}</span>`;
const label=(v)=>`<span class="label">${v}</span>`;
const unknown=()=>L("Not measured","No medido");
const rows=items=>`<dl>${items.map(([k,v])=>`<div><dt>${k}</dt><dd>${v}</dd></div>`).join("")}</dl>`;
const phases=()=>[
 ["Intake","Entrada","inbox","Receive and deduplicate the ticket.","Recibir el ticket y evitar duplicados."],
 ["Triage","Triaje","scan","Assess scope, risk and routing.","Evaluar el alcance, el riesgo y la ruta."],
 ["Spec","Especificación","files","Review a versioned design before coding.","Revisar el diseño versionado antes de programar."],
 ["Development","Desarrollo","code","Implement the accepted revision.","Implementar la revisión aprobada."],
 ["QA review","Revisión QA","shield","Check acceptance criteria independently.","Verificar los criterios de forma independiente."],
 ["Build","Compilación","cube","Create a traceable build artifact.","Generar un artefacto trazable."],
 ["Deploy","Despliegue","rocket","Promote only after the required approvals.","Promover tras las aprobaciones requeridas."]
].map(([en,es,g,d,e],i)=>({name:L(en,es),g,detail:L(d,e),color:stops[i],count:i===0?smoke.tickets:0}));
const pages=()=>({overview:L("Overview","Resumen"),board:L("Board","Tablero"),ticket:L("Ticket inspector","Inspector"),design:L("Knowledge","Conocimiento"),activity:L("Activity","Actividad"),files:L("Evidence files","Archivos")});
const titles=()=>({overview:L("Delivery overview","Resumen de entrega"),board:L("Workflow board","Tablero de entrega"),ticket:L("Ticket inspector","Inspector del ticket"),design:L("Design review","Revisión del diseño"),activity:L("Activity & usage","Actividad y consumo"),files:L("Evidence files","Archivos de evidencia")});
function current(){
  const [route,part]=location.hash.slice(1).split("/");
  return [Object.hasOwn(pages(),route)?route:"overview",part];
}
function nav(route){
  const item=([key,name])=>`<a href="#${key}" ${key===route?'aria-current="page"':""}>${icon(key)}${name}</a>`;
  const all=Object.entries(pages());
  return `<nav aria-label="${L("Navigation","Navegación")}">
  ${label(L("Workspace","Espacio de trabajo"))}${all.slice(0,3).map(item).join("")}
  ${label(L("Review","Revisión"))}${all.slice(3).map(item).join("")}</nav>`;
}
const testLabel=()=>L("Local control check","Prueba local de control");
const designLabel=()=>L("Proposed design","Diseño propuesto");
const queued=()=>L("Queued","En cola");
function shell(route,content){
 const mode=L(theme==="dark"?"Light theme":"Dark theme",theme==="dark"?"Tema claro":"Tema oscuro");
 const demo=L("Evidence demo","Demo de evidencia"),offline=L("No live inference","Sin inferencia en vivo");
 return `<a class="skip" href="#content" data-act="skip">${L("Skip to content","Saltar al contenido")}</a>
 <aside id="sidenav">
   <a class="brand" href="#overview"><img width="124" height="32" src="${logos["lockup-"+theme]}" alt="Minka"></a>
   ${nav(route)}
   <div class="side-foot">
    <a href="#activity/ci" class="ci-link">${icon("circle",18)}<span>GitHub Actions<small>${run.VerifiedSteps.length} ${L("checks passed","controles aprobados")}</small></span>${icon("next",15)}</a>
    ${ext(repo+"/commit/"+run.SHA,icon("branch",16)+"<code>"+run.SHA.slice(0,7)+"</code>","source")}
   </div>
 </aside>
 <div class="outer">
  <header>
    <div class="breadcrumb">${btn("menu",icon("menu"),L("Menu","Menú"),"small menu")}<img class="mobile-logo" src="${logos.mark}" alt="Minka" width="30" height="30">
    ${icon("layers",17)}<span>${L("Projects","Proyectos")}</span>${icon("next",14)}<strong>${L("Catalog","Catálogo")}</strong></div>
    <div class="utilities">
      <div class="demo"><b>${demo}</b><span>${offline}</span></div>
      <div class="switch languages" aria-label="${L("Language","Idioma")}">${["en","es"].map(l=>`<button data-act="${l}" aria-label="${l==="es"?"Español":"English"}" aria-pressed="${lang===l}">${l.toUpperCase()}</button>`).join("")}</div>
      ${btn("theme",icon(theme==="dark"?"sun":"moon",18),mode)}
    </div>
  </header>
  <main id="content" tabindex="-1">
   <div class="heading"><h1>${titles()[route]}</h1>${route==="overview"?'<div class="heading-actions">'+btn("capture",icon("image",18),L("Save overview as PNG","Guardar resumen en PNG"))+link("design/overview",L("Explore CAT-17","Explorar CAT-17"),"primary","arrow")+"</div>":route==="design"?link("files",L("View evidence","Ver evidencia"),"outline"):route==="board"?link("ticket",L("Inspect ticket","Ver ticket"),"outline"):route==="activity"?ext(run.URL,L("Open CI run","Ver ejecución CI"),"outline"):""}</div>
   <span id="export-state" role="status"></span>
   ${content}
   <footer>${icon("lock",14)} ${L("Read-only snapshot","Captura de solo lectura")}<span>·</span>${L("Synthetic data","Datos sintéticos")}<span>·</span>${ext(src,L("Source","Código fuente"))}</footer>
  </main>
 </div>
 <dialog id="drawer" aria-label="${L("Navigation","Navegación")}">${btn("close",icon("close"),L("Close","Cerrar"))}${nav(route)}</dialog>
 <dialog id="detail" aria-labelledby="detailtitle"></dialog>`;
}
const section=(name)=>`<div class="section-label">${name}</div>`;
const n2=n=>String(n).padStart(2,"0");
function stageDetail(){
 const p=phases()[selected];
 return `<div class="focus-title"><span class="phase-index" style="--color:${p.color}">${n2(selected+1)}</span><b>${p.name}</b><i></i><span>${p.count} ${p.count?L("ticket queued","ticket en cola"):L("tickets","tickets")}</span></div>
 ${p.count?link("ticket",L("Inspect ticket","Ver ticket")):link("board/"+selected,L("View on board","Ver tablero"))}`;
}
function diagram(){
 return `<div class="diagram"><canvas aria-hidden="true" id="loop"></canvas>
 ${phases().map((p,i)=>{
   const pos=orbit(i),side=["up","left","down","center","up","right","down"][i];
   return `<button data-phase="${i}" aria-pressed="${selected===i}" class="phase ${side}" style="--color:${p.color};left:${pos.x/10}%;top:${pos.y/3.62}%" aria-label="${i+1} · ${p.name} · ${p.count} ${p.count===1?"ticket":"tickets"}">
    <span class="station">${icon(p.g,19)}</span>
    <span class="caption"><small>${n2(i+1)}</small>${p.name}${p.count?`<b>${p.count}</b>`:""}</span>
   </button>`;
 }).join("")}</div>`;
}
function orderedPhases(){
 return `<div class="stage-list">${phases().map((p,i)=>`<button data-phase="${i}" aria-pressed="${i===selected}" style="--color:${p.color}">
 <span class="phase-index">${n2(i+1)}</span>${icon(p.g,17)}<strong>${p.name}</strong><span class="stage-desc">${p.detail}</span><span class="count">${p.count}</span>
 </button>`).join("")}</div>`;
}
function overview(){
 return `<section class="panel map ${view==="list"?"as-list":""}">
  <div class="map-top"><h2>${icon("loop",22)}${L("Delivery cycle","Ciclo de entrega")}</h2>
   <div class="switch map-switch"><button data-act="map" aria-pressed="${view==="map"}">${icon("loop",16)}${L("Map","Mapa")}</button>
   <button data-act="list" aria-pressed="${view==="list"}">${icon("list",15)}${L("List","Lista")}</button></div>
  </div>
  ${diagram()}${orderedPhases()}
  <div class="map-bottom" id="stage-detail" aria-live="polite">${stageDetail()}</div>
 </section>
 <div class="cards">
  <a class="panel peek" href="#ticket">
   <div class="peek-head"><span class="avatar">${icon("inbox",19)}</span>${testLabel()}${icon("arrow")}</div>
   <div class="peek-title"><h2>Catalog lookup</h2>${chip(queued(),"teal")}</div>
   <div class="meta">${smoke.tickets} ticket<i></i>${smoke.ledger_events} ${L("ledger event","evento registrado")}<i></i>${smoke.provider_turns} ${L("model turns","turnos de modelo")}</div>
  </a>
  <a class="panel peek purple" href="#design/overview">
   <div class="peek-head"><span class="avatar">${icon("design",19)}</span>${L("Design package","Paquete de diseño")}${icon("arrow")}</div>
   <div class="peek-title"><h2>CAT-17 <span class="rev">${ticket.revision}</span></h2>${chip(L("Proposed","Propuesta"),"purple")}</div>
   <div class="meta">4 ${L("views","vistas")}<i></i>${Object.keys(manifest.artifacts).length} ${L("verified files","archivos verificados")}<i></i>${L("Manual design","Diseño manual")}</div>
  </a>
 </div>`;
}
const explainSeparate=()=>`<div class="note">${icon("info",17)}<span>${L("The HTTPS check used a local ticket. CAT-17 is a separate design package for the same requirement.","La prueba HTTPS usó un ticket local. CAT-17 es un paquete de diseño independiente para el mismo requisito.")}</span></div>`;
function board(part){
 return `<div class="intro"><strong>${testLabel()}</strong>${chip(smoke.tickets+" ticket","teal")}${chip(smoke.phases+" "+L("stages","etapas"))}</div>
 <div class="board">${phases().map((p,i)=>`<section class="lane ${part===String(i)?"focus-lane":""}" id="lane-${i}" style="--color:${p.color}">
 <div class="lane-title">${icon(p.g,16)}<h2>${p.name}</h2><span class="count">${p.count}</span></div>
 ${p.count?`<a class="card-ticket" href="#ticket"><span class="link-label">${icon("ticket",16)} ${L("Local ticket","Ticket local")}</span>
 <strong>Catalog lookup</strong>${chip(queued(),"teal")}<small>${L("Worker authorization pending","Falta autorizar el worker")}</small></a>`:
 `<div class="empty">${L("No tickets","Sin tickets")}</div>`}
 <p>${p.detail}</p>
 </section>`).join("")}</div>
 ${explainSeparate()}`;
}
function acceptance(){
 return `<section class="panel pad"><div class="inside-head"><h2>${L("Acceptance criteria","Criterios de aceptación")}</h2>${chip(L("Planned","Previstos"),"purple")}</div>
 <p>${L("Expected behavior from the design. Execution results are unavailable.","Comportamiento previsto en el diseño. No hay resultados de ejecución.")}</p>
 <div class="criteria">${ac.map(c=>`<div><code>${c.ID}</code><div><strong>${escapeText(c.Input)}</strong><p>${escapeText(c.Expected)}</p></div><span>${c.Environment}</span></div>`).join("")}</div></section>`;
}
function inspect(){
 return `<article class="panel pad headline">
 <div class="intro">${label(testLabel())}${chip(queued(),"teal")}</div>
 <h2>Catalog lookup</h2><p>${escapeText(arch.Requirement)}</p>
 <div class="meta">${icon("layers",16)} ${L("Local tracker","Tracker local")}<i></i>${phases()[0].name}<i></i>${smoke.attempts} ${L("attempts","intentos")}</div>
 </article>
 <div class="cards detail-cards">
 <section class="panel pad"><h2>${L("Admission","Admisión")}</h2>
 ${rows([[L("Ticket creation","Creación"),L("2 confirmations, 1 ticket","2 confirmaciones, 1 ticket")],[L("Ledger events","Eventos del registro"),smoke.ledger_events],[L("Provider turns","Turnos de modelo"),smoke.provider_turns],[L("Worker","Worker"),L("Not authorized","Sin autorización")],[L("Next step","Siguiente paso"),L("Validate isolation","Validar aislamiento")]])}
 ${link("activity/control",L("Review checks","Revisar pruebas"))}</section>
 <section class="panel pad"><h2>${L("Manual design import","Importación manual")}</h2>
 ${rows([[L("Verified files","Archivos verificados"),smoke.verified_files],["SSE",L("Resumed","Reanudado")],["TLS",L("Verified locally","Verificado en local")],[L("Logged-out export","Exportación sin sesión"),"HTTP "+smoke.logged_out_export],[L("Manifest","Manifiesto"),"<code>"+short(smoke.manifest)+"…</code>"]])}
 ${link("files/control",L("View local receipt","Ver recibo local"))}</section>
 </div>
 ${explainSeparate()}
 <section class="panel pad related"><div><h2>CAT-17 · ${L("Related design","Diseño relacionado")}</h2><p>${L("Inspect the review package and its acceptance criteria.","Consulta el paquete de revisión y sus criterios de aceptación.")}</p></div>${link("design/overview",L("Review CAT-17","Revisar CAT-17"),"outline")}</section>`;
}
function tabs(route,list,chosen){
 return `<nav class="tabs" aria-label="${pages()[route]}">${Object.entries(list).map(([id,name])=>`<a href="#${route}/${id}" ${chosen===id?'aria-current="page"':""}>${name}</a>`).join("")}</nav>`;
}
const download=(name,title=L("Download","Descargar"))=>btn("save:"+name,icon("download",16)+"<span>"+title+"</span>",title+" · "+name,"outline");
const designTabs=()=>({overview:L("Functional overview","Vista funcional"),architecture:L("Architecture","Arquitectura"),data:L("Data model","Modelo de datos"),spec:L("Technical spec","Especificación")});
function design(part){
 const keys=designTabs(),id=Object.hasOwn(keys,part)?part:"overview";
 return `<div class="intro design-info"><code>${ticket.external_key} · ${ticket.revision}</code>${chip(designLabel(),"purple")}${chip(L("Manual","Manual"))}
 ${download(lang==="es"?"review.es.html":"review.html",L("Original review","Revisión original"))}</div>
 ${tabs("design",keys,id)}
 ${id==="overview"?functional():id==="spec"?technical():diagramView(id)}
 <div class="note">${icon("shield",18)}<span>${L("Proposal only. Approval, execution and deployment are unverified.","Solo propuesta. Aprobación, ejecución y despliegue sin verificar.")}</span>${link("files","SHA-256")}</div>`;
}
function functional(){
 const f=review.functional_overview;
 return `<article class="panel pad headline"><div class="inside-head">${label(L("Requirement","Requisito"))}${download("functional.md","Markdown")}</div><h2>${escapeText(ticket.title)}</h2>
 <p>${escapeText(f.summary)}</p></article>
 <div class="cards detail-cards">${f.journeys.map((j,i)=>`<article class="panel pad">
  <div class="peek-head"><span class="avatar">${icon(i?"shield":"browser")}</span>${j.actor}</div>
  <h3>${escapeText(j.capability)}</h3>${rows([[L("Input","Entrada"),escapeText(j.input)],[L("Output","Salida"),escapeText(j.output)]])}
  <div class="intro">${j.requirements.map(k=>chip(k)).join("")}</div>
 </article>`).join("")}</div>${acceptance()}`;
}
function technical(){
 const sections=files["spec.md"].split("\n## ").slice(1);
 return `<article class="panel document">
 <div class="inside-head"><h2>${L("Technical specification","Especificación técnica")}</h2>${download("spec.md","Markdown")}</div>
 <p class="muted">${L("Original text in English","Texto original en inglés")} · ${short(manifest.spec_digest)}…</p>
 <div class="paper">${sections.map((part,i)=>{
  const [head,...lines]=part.trim().split("\n");
  return `<section><h3>${n2(i+1)}<span>${escapeText(head)}</span></h3>
   ${lines.filter(Boolean).map(line=>`<p>${escapeText(line.replace(/^- /,""))}</p>`).join("")}</section>`;
 }).join("")}</div></article>`;
}
const diagrams={architecture:"architecture.svg",data:"data-model.svg"};
function diagramView(id){
 const graph=review.architecture,isArch=id==="architecture",name=diagrams[id];
 const entities=review.data_stores[0].entities;
 const flow=graph.nodes.map((n,i)=>{
   const edge=graph.edges[i];
   return `<div class="node">
    <span class="tech">${icon(["browser","code","db"][i],24)} ${escapeText(n.technology.toUpperCase())}</span>
    <strong>${escapeText(n.label)}</strong><p>${escapeText(n.purpose)}</p>
    <div class="meta">${n.requirements.join(" · ")}</div>
   </div>${edge?`<div class="edge"><code>${edge.protocol}</code>${icon("right",24)}</div>`:""}`;
 }).join("");
 const er=entities.map((e,i)=>`<article class="entity"><h3>${icon("db")} ${escapeText(e.name)}</h3>
  ${e.fields.map(f=>`<div><code>${escapeText(f.id)}</code><span>${f.type}</span>${chip(f.primary?"PK":"FK",f.primary?"teal":"purple")}</div>`).join("")}
 </article>${!i?`<div class="relation"><span>1</span><i></i><span>N</span></div>`:""}`).join("");
 return `<section class="panel pad">
  <div class="inside-head"><h2>${isArch?L("Request path","Ruta de la solicitud"):L("Entity relationship","Relación de entidades")}</h2>
   <div class="intro">${btn("zoom:"+id,icon("enlarge"),L("Inspect original diagram","Ampliar diagrama original"))}${download(name,"SVG")}</div>
  </div>
  <div class="topology ${isArch?"":"er"}">${isArch?flow:er}</div>
  ${isArch?rows(graph.edges.map(e=>[e.protocol+" · "+(e.endpoint||e.kind),escapeText(e.security)])):rows([[L("Foreign key","Clave foránea"),"<code>item.catalog_id → catalog.id</code>"],[L("Cardinality","Cardinalidad"),entities[1].fields[1].cardinality],[L("Storage","Almacenamiento"),arch.Data]])}
  ${btn("zoom:"+id,icon("image",16)+L("See original diagram","Ver diagrama original"),L("See original diagram","Ver diagrama original"),"subtle")}
 </section>`;
}
function activity(part){
 const tabsList={control:L("Local check","Prueba local"),ci:"GitHub Actions",usage:L("Usage","Consumo")};
 const id=Object.hasOwn(tabsList,part)?part:"control";
 let content;
 if(id==="ci"){
   const seconds=run.JobSeconds;
   content=`<div class="inside-head"><h2>${run.VerifiedSteps.length} ${L("verified steps","pasos verificados")}</h2>${chip(L("Passed","Aprobados"),"teal")}</div>
   <div class="meta">${icon("branch",15)} ${run.SHA.slice(0,7)}<i></i>#${run.Run}<i></i>${Math.floor(seconds/60)}m ${seconds%60}s</div>
   <p>${L("GitHub checked the Minka source. This run did not build or deploy CAT-17.","GitHub verificó el código de Minka. Esta ejecución no compiló ni desplegó CAT-17.")}</p>
   <ol class="timeline">${run.VerifiedSteps.map(step=>`<li>${icon("circle")}<span>${escapeText(step)}</span></li>`).join("")}</ol>
   ${rows([[L("Started","Inicio"),run.Started],[L("Completed","Fin"),run.Completed],[L("Attempt","Intento"),run.Attempt]])}${download("development.json","JSON")}`;
 }else if(id==="usage"){
   content=`<h2>${testLabel()}</h2><p>${L("Reported values only. A spending limit is not a charge.","Solo valores registrados. Un límite de gasto no equivale a un cargo.")}</p>
   ${rows([[L("Ledger events","Eventos del registro"),smoke.ledger_events],[L("Execution attempts","Intentos de ejecución"),smoke.attempts],[L("Provider turns","Turnos del proveedor"),smoke.provider_turns],["Tokens",unknown()],[L("Settled cost (USD)","Coste real (USD)"),unknown()],[L("Estimated cost (USD)","Coste estimado (USD)"),unknown()],[L("Queue time","Tiempo en cola"),unknown()],["ETA",unknown()]])}
   <div class="note">${icon("lock",16)}<span>${L("PILOT-42 is separate. No live inference receipt is included in this snapshot.","PILOT-42 es independiente. La captura no incluye un recibo de inferencia real.")}</span></div>`;
 }else{
   const checks=[
    [L("Verified local HTTPS","HTTPS local verificado"),"TLS · "+smoke.tls],
    [L("Confirmed the same request twice","Misma solicitud confirmada dos veces"),L("One local ticket after retry","Un ticket local después del reintento")],
    [L("Inspected the workflow","Flujo inspeccionado"),L("Queued at Intake. One ledger event, zero attempts.","En cola de entrada. Un evento y cero intentos.")],
    [L("Imported the manual design","Diseño manual importado"),smoke.verified_files+L(" file hashes verified"," hashes de archivo verificados")],
    [L("Reconnected the event stream","Reconexión del flujo de eventos"),"SSE · manual_design_imported"],
    [L("Denied export after logout","Exportación denegada tras cerrar sesión"),"HTTP "+smoke.logged_out_export]
   ];
   content=`<div class="inside-head"><h2>${L("What the check verified","Qué verificó la prueba")}</h2>${chip("HTTPS","teal")}</div>
   <p>${L("These are assertions in the local test, in order. The engine recorded a single ledger event.","Estas son las comprobaciones locales en orden. El motor registró un solo evento.")}</p>
   <ol class="timeline">${checks.map(([a,b])=>`<li>${icon("circle")}<div><strong>${a}</strong><p>${b}</p></div></li>`).join("")}</ol>
   <div class="intro">${download("control-smoke.json","JSON")}${ext(repo+"/blob/"+run.SHA+"/ci/check-console.go",L("Check source","Código de la prueba"))}</div>`;
 }
 return tabs("activity",tabsList,id)+`<article class="panel pad activity">${content}</article>`;
}
function digest(name){
 return digests[name]||manifest.artifacts[name].sha256.slice(7);
}
function fileRow(name){
 return `<div class="file"><div>${icon(name.endsWith(".svg")?"image":"files",19)}<div><strong>${name}</strong><code>${digest(name)}</code></div></div>${btn("save:"+name,icon("download",17),L("Download ","Descargar ")+name)}</div>`;
}
function fileView(part){
 const tab=part==="control"?"control":"package";
 const names=tab==="control"?["control-smoke.json","development.json"]:Object.keys(files);
 return tabs("files",{package:"CAT-17 · r1",control:L("Check receipts","Recibos de pruebas")},tab)+`<section class="panel pad">
 <div class="inside-head"><h2>${tab==="control"?L("Control & CI","Control y CI"):L("Review package","Paquete de revisión")}</h2>
 ${btn("verify",icon("shield",16)+L("Verify hashes","Verificar hashes"),L("Check embedded files","Comprobar archivos incluidos"),"outline")}</div>
 <p id="integrity" role="status">${L("Verify the embedded bytes against the pinned SHA-256 values.","Verifica el contenido incluido contra los valores SHA-256 fijados.")}</p>
 ${names.map(fileRow).join("")}
 ${tab==="control"?explainSeparate():ext(src+"/docs/sample/catalog",L("Open source package","Abrir paquete original"))}</section>`;
}
function render(){
 const [page,part]=current();
 document.documentElement.dataset.theme=theme;
 document.documentElement.lang=lang;
 document.title="Minka · "+titles()[page];
 const generate={overview,board,ticket:inspect,design,activity,files:fileView};
 $("app").innerHTML=shell(page,generate[page](part));
 if(page==="overview") renderLoop($("loop"),selected);
 if(page==="board"&&/^[0-6]$/.test(part||"")){
   $("lane-"+part).scrollIntoView({block:"nearest",inline:"center"});
 }
}
function save(name){
 if(!Object.hasOwn(dataFiles,name))return;
 const type=manifest.artifacts[name]?.media_type||"application/json";
 triggerDownload(name,new Blob([dataFiles[name]],{type}));
}
// Render the visible, read-only overview in the browser for a presentation.
// Only an inert copy of this local DOM and the original canvas pixels are
// used. No network request, screen capture permission or clipboard is needed.
async function exportOverview(button){
 const app=$("app"),source=$("loop");
 if(!source||button.disabled)return;
 button.disabled=true;
 const msg=$("export-state");
 try{
  const width=document.documentElement.clientWidth;
  const height=Math.max(document.documentElement.clientHeight,app.offsetHeight);
  const copy=app.cloneNode(true);
  copy.querySelectorAll("dialog,.skip,#export-state").forEach(n=>n.remove());
  copy.querySelectorAll("a").forEach(a=>a.removeAttribute("href"));
  const img=document.createElement("img");img.className="copy-loop";img.src=source.toDataURL("image/png");
  copy.querySelector("#loop").replaceWith(img);
  const div=document.createElement("div");
  div.setAttribute("data-theme",theme);
  div.className="capture";
  const style=document.createElement("style");
  style.textContent=document.querySelector("head style").textContent
   .replaceAll(":root",".capture").replaceAll("canvas",".copy-loop")+
   ".capture{position:relative;overflow:hidden;background:var(--bg);color:var(--text);width:100%;height:100%}#sidenav{position:absolute}a{cursor:default}";
  div.append(style,copy);
  const svg=`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}"><foreignObject width="100%" height="100%">${new XMLSerializer().serializeToString(div)}</foreignObject></svg>`;
  const picture=new Image();picture.src="data:image/svg+xml;charset=utf-8,"+encodeURIComponent(svg);
  await picture.decode();
  const output=document.createElement("canvas");
  const scale=Math.min(2,3200/width,3200/height);
  output.width=width*scale;output.height=height*scale;
  const ctx=output.getContext("2d");
  ctx.drawImage(picture,0,0,output.width,output.height);
  const png=await new Promise(resolve=>output.toBlob(resolve,"image/png"));
  if(!png)throw new Error("image unavailable");
  triggerDownload("Minka-"+lang+"-"+theme+".png",png);
  msg.textContent=L("Overview exported","Resumen exportado");
 }catch{
  msg.textContent=L("Image export unavailable. Use your browser’s screenshot option.","Exportación no disponible. Usa la opción de captura del navegador.");
 }finally{button.disabled=false;}
}
function triggerDownload(name,blob){
 const url=URL.createObjectURL(blob);
 const anchor=document.createElement("a");anchor.download=name;anchor.href=url;
 document.body.append(anchor);anchor.click();anchor.remove();setTimeout(()=>URL.revokeObjectURL(url),15000);
}
async function verify(){
 const el=$("integrity");if(!el)return;
 try{
   const enc=new TextEncoder();
   for(const [name,text] of Object.entries(dataFiles)){
    const output=await crypto.subtle.digest("SHA-256",enc.encode(text));
    const hash=Array.from(new Uint8Array(output),x=>x.toString(16).padStart(2,"0")).join("");
    if(hash!==digest(name)){el.textContent=L("Mismatch in ","No coincide ")+name;return;}
   }
   el.textContent=L("Verified all 13 files. 10 artifacts, 1 manifest and 2 receipts match.","13 archivos verificados. Coinciden 10 artefactos, 1 manifiesto y 2 recibos.");
   el.className="success";
 }catch{el.textContent=L("Browser verification unavailable. Compare the downloaded SHA-256 hashes manually.","Verificación no disponible. Compara los hashes SHA-256 de las descargas.");}
}
function zoomDiagram(id){
 const d=$("detail");zoom=1;
 d.innerHTML=`<div class="inside-head"><h2 id="detailtitle">${designTabs()[id]}</h2><div class="intro">${btn("minus",icon("minus"),L("Zoom out","Alejar"))}${btn("plus",icon("plus"),L("Zoom in","Acercar"))}${btn("close",icon("close"),L("Close","Cerrar"))}</div></div>
 <div class="viewer" tabindex="0"><img id="original" alt="${designTabs()[id]}" src="data:image/svg+xml;charset=utf-8,${encodeURIComponent(files[diagrams[id]])}"></div>`;
 d.showModal();
}
document.addEventListener("click",e=>{
 const phase=e.target.closest("button[data-phase]");
 if(phase){
  selected=Number(phase.dataset.phase);
  document.querySelectorAll("[data-phase]").forEach(x=>x.setAttribute("aria-pressed",Number(x.dataset.phase)===selected));
  $("stage-detail").innerHTML=stageDetail();renderLoop($("loop"),selected);
  return;
 }
 if(e.target.closest("#drawer a"))$("drawer").close();
 const b=e.target.closest("[data-act]");if(!b)return;
 e.preventDefault();
 const [action,value]=b.dataset.act.split(":");
 switch(action){
  case "capture":exportOverview(b);return;
  case "skip":$("content").focus();return;
  case "save":save(value);return;
  case "verify":verify();return;
  case "menu":$("drawer").showModal();return;
  case "close":b.closest("dialog").close();return;
  case "zoom":zoomDiagram(value);return;
  case "plus":case "minus":
    zoom=Math.max(1,Math.min(3,zoom+(action==="plus"?.25:-.25)));$("original").style.width=zoom*100+"%";return;
  case "en":case "es":lang=action;remember("lang",lang);break;
  case "theme":theme=theme==="dark"?"light":"dark";remember("theme",theme);break;
  case "map":case "list":view=action;break;
  default:return;
 }
 render();document.querySelector('[data-act="'+action+'"]')?.focus({preventScroll:true});
});
window.addEventListener("hashchange",()=>{window.scrollTo(0,0);render();$("content").focus({preventScroll:true});$("announce").textContent=document.title;});
render();

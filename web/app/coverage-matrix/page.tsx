"use client";
import React, { useState } from "react";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import { api, errMessage, jsonInit } from "@/lib/api";
import { Button } from "@/components/ui";
import type { Endpoint, EndpointTest, Principal } from "@/lib/types";
import { Card, EmptyState, ErrorBox, Loading, PageHeader, Pill } from "@/components/ui";
const TONE: Record<string, "muted"|"ok"|"bad"|"warn"> = { untested:"muted", tested_clean:"ok", tested_vulnerable:"bad", inconclusive:"warn" };
export default function CoverageMatrixPage(){
 const {selected}=useEngagement();
 const [source,setSource]=useState("httpx"); const [text,setText]=useState(""); const [importMsg,setImportMsg]=useState(""); const [busy,setBusy]=useState(false);
 const doImport=async()=>{if(!selected)return;setBusy(true);setImportMsg("");try{const records=text.split("\n").map(l=>l.trim()).filter(Boolean).map(l=>JSON.parse(l));const r=await api<{accepted:number;failed:string[]}>(`/api/engagements/${selected.id}/endpoints/import`,jsonInit("POST",{source,records}));setImportMsg(`accepted ${r.accepted}, failed ${(r.failed||[]).length}`);d.refresh();}catch(e){setImportMsg(errMessage(e));}finally{setBusy(false);}};
 const d=useApi<{endpoints:Endpoint[];tests:EndpointTest[];principals:Principal[];classes:string[]}>(selected?`/api/engagements/${selected.id}/coverage-matrix`:null);
 if(!selected) return <EmptyState title="Select an engagement" hint="Coverage is engagement-scoped."/>;
 if(d.loading) return <Loading/>; if(d.error) return <ErrorBox message={d.error}/>;
 const classes=d.data?.classes||[]; const eps=d.data?.endpoints||[]; const tests=d.data?.tests||[]; const prs=d.data?.principals||[];
 const total=eps.length*classes.length*Math.max(1,prs.length); const done=new Set(tests.filter(t=>t.result!=="untested").map(t=>`${t.endpoint_id}|${t.vulnerability_class}|${t.principal_id}`)).size;
 return <div className="stack" style={{gap:18}}><PageHeader title="Coverage Matrix" description="Endpoint × vulnerability class × principal. Existing asset/exploration graphs are unchanged."/>
 <div className="grid grid-4"><Card><div className="muted small">endpoints</div><strong>{eps.length}</strong></Card><Card><div className="muted small">principals</div><strong>{prs.length}</strong></Card><Card><div className="muted small">classes</div><strong>{classes.length}</strong></Card><Card><div className="muted small">untested combinations</div><strong>{Math.max(0,total-done)} / {total}</strong></Card></div>
 <Card><div className="row"><select value={source} onChange={e=>setSource(e.target.value)}><option value="httpx">httpx</option><option value="katana">katana</option><option value="nuclei">nuclei</option><option value="openapi">openapi</option><option value="graphql">graphql</option><option value="js">js</option></select><textarea rows={3} value={text} onChange={e=>setText(e.target.value)} placeholder="Paste JSONL records…" style={{flex:1}}/><Button onClick={doImport} disabled={busy||!text.trim()}>{busy?"Importing…":"Import"}</Button></div>{importMsg?<div className="notice">{importMsg}</div>:null}</Card>
 <Card>{eps.length===0?<EmptyState title="No endpoints" hint="Import httpx/katana/nuclei JSON."/>:<div className="table-wrap"><table><thead><tr><th>Endpoint</th>{classes.map(c=><th key={c}>{c}</th>)}</tr></thead><tbody>{eps.map(ep=><tr key={ep.id}><td className="mono small">{ep.method} {ep.host}{ep.path}</td>{classes.map(c=>{const ts=tests.filter(t=>t.endpoint_id===ep.id&&t.vulnerability_class===c);const worst=ts.some(t=>t.result==="tested_vulnerable")?"tested_vulnerable":ts.some(t=>t.result==="inconclusive")?"inconclusive":ts.some(t=>t.result==="tested_clean")?"tested_clean":"untested";return <td key={c}><Pill tone={TONE[worst]}>{worst.replace("tested_","")}</Pill>{ts.length?<span className="muted small"> ×{ts.length}</span>:null}</td>})}</tr>)}</tbody></table></div>}</Card>
 </div>;
}

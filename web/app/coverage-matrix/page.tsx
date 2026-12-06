"use client";
import React from "react";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { Endpoint, EndpointTest, Principal } from "@/lib/types";
import { Card, EmptyState, ErrorBox, Loading, PageHeader, Pill } from "@/components/ui";
const TONE: Record<string, "muted"|"ok"|"bad"|"warn"> = { untested:"muted", tested_clean:"ok", tested_vulnerable:"bad", inconclusive:"warn" };
export default function CoverageMatrixPage(){
 const {selected}=useEngagement();
 const d=useApi<{endpoints:Endpoint[];tests:EndpointTest[];principals:Principal[];classes:string[]}>(selected?`/api/engagements/${selected.id}/coverage-matrix`:null);
 if(!selected) return <EmptyState title="Select an engagement" hint="Coverage is engagement-scoped."/>;
 if(d.loading) return <Loading/>; if(d.error) return <ErrorBox message={d.error}/>;
 const classes=d.data?.classes||[]; const eps=d.data?.endpoints||[]; const tests=d.data?.tests||[]; const prs=d.data?.principals||[];
 const total=eps.length*classes.length*Math.max(1,prs.length); const done=new Set(tests.filter(t=>t.result!=="untested").map(t=>`${t.endpoint_id}|${t.vulnerability_class}|${t.principal_id}`)).size;
 return <div className="stack" style={{gap:18}}><PageHeader title="Coverage Matrix" description="Endpoint × vulnerability class × principal. Existing asset/exploration graphs are unchanged."/>
 <div className="grid grid-4"><Card><div className="muted small">endpoints</div><strong>{eps.length}</strong></Card><Card><div className="muted small">principals</div><strong>{prs.length}</strong></Card><Card><div className="muted small">classes</div><strong>{classes.length}</strong></Card><Card><div className="muted small">untested combinations</div><strong>{Math.max(0,total-done)} / {total}</strong></Card></div>
 <Card>{eps.length===0?<EmptyState title="No endpoints" hint="Import httpx/katana/nuclei JSON."/>:<div className="table-wrap"><table><thead><tr><th>Endpoint</th>{classes.map(c=><th key={c}>{c}</th>)}</tr></thead><tbody>{eps.map(ep=><tr key={ep.id}><td className="mono small">{ep.method} {ep.path}</td>{classes.map(c=>{const ts=tests.filter(t=>t.endpoint_id===ep.id&&t.vulnerability_class===c);const worst=ts.some(t=>t.result==="tested_vulnerable")?"tested_vulnerable":ts.some(t=>t.result==="inconclusive")?"inconclusive":ts.some(t=>t.result==="tested_clean")?"tested_clean":"untested";return <td key={c}><Pill tone={TONE[worst]}>{worst.replace("tested_","")}</Pill>{ts.length?<span className="muted small"> ×{ts.length}</span>:null}</td>})}</tr>)}</tbody></table></div>}</Card>
 </div>;
}

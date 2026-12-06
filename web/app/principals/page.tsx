"use client";
import React, { useEffect, useState } from "react";
import { api, errMessage, jsonInit } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useEngagement } from "@/lib/engagement";
import { useApi } from "@/lib/hooks";
import type { ListResponse, Principal } from "@/lib/types";
import { Button, Card, EmptyState, ErrorBox, Field, Loading, PageHeader, Pill, fmtTime } from "@/components/ui";
const EXAMPLE = JSON.stringify([
  { action: "navigate", url: "http://127.0.0.1:18080/login" },
  { action: "fill", selector: "input[name=username]", value: "alice" },
  { action: "fill", selector: "input[name=password]", value: "secret" },
  { action: "click", selector: "button[type=submit]" },
], null, 2);
export default function PrincipalsPage() {
  const { role } = useAuth(); const { selected } = useEngagement(); const canWrite = role === "admin" || role === "offense";
  const list = useApi<ListResponse<Principal>>(selected ? `/api/engagements/${selected.id}/principals` : null);
  const tasks = useApi<ListResponse<{ id: string }>>(selected ? `/api/tasks?engagement_id=${selected.id}&limit=1` : null);
  const [editing, setEditing] = useState(""); const [name,setName]=useState(""); const [roleLabel,setRoleLabel]=useState(""); const [authMethod,setAuthMethod]=useState("form"); const [macro,setMacro]=useState(EXAMPLE);
  const [busy,setBusy]=useState(false); const [error,setError]=useState(""); const [notice,setNotice]=useState("");
  useEffect(()=>{ if(!selected) return; }, [selected]);
  if (!selected) return <EmptyState title="Select an engagement" hint="Principals are engagement-scoped identities." />;
  const reset=()=>{setEditing("");setName("");setRoleLabel("");setAuthMethod("form");setMacro(EXAMPLE);setError("");};
  const edit=(p:Principal)=>{setEditing(p.id);setName(p.name);setRoleLabel(p.role_label);setAuthMethod(p.auth_method);setMacro(JSON.stringify(p.login_macro||[],null,2));setError("");setNotice("");};
  const save=async()=>{setBusy(true);setError("");setNotice("");try{let steps:unknown;try{steps=JSON.parse(macro)}catch{throw new Error("login macro must be valid JSON array")};const body={name,role_label:roleLabel,auth_method:authMethod,login_macro:steps};if(editing)await api(`/api/principals/${editing}`,jsonInit("PATCH",body));else await api(`/api/engagements/${selected.id}/principals`,jsonInit("POST",body));list.refresh();setNotice(editing?"Principal updated.":"Principal created.");reset();}catch(e){setError(errMessage(e));}finally{setBusy(false);}};
  const testLogin=async()=>{if(!editing){setNotice("Save the principal before testing.");return;}setBusy(true);setError("");setNotice("");try{const taskId=tasks.data?.items?.[0]?.id;const out=await api<{ok:boolean;session?:unknown}>(`/api/principals/${editing}/test-login`,jsonInit("POST",taskId?{task_id:taskId}:{}));setNotice(out.ok?"Login succeeded; encrypted session stored.":"Login failed");list.refresh();}catch(e){setError(errMessage(e));}finally{setBusy(false);}};
  const remove=async(p:Principal)=>{if(!confirm(`Delete principal ${p.name}?`))return;try{await api(`/api/principals/${p.id}`,{method:"DELETE"});list.refresh();}catch(e){setError(errMessage(e));}};
  return <div className="stack" style={{gap:18}}>
    <PageHeader title="Principals" description={<span>Engagement-scoped identities with encrypted cookie/header/storageState sessions. Login macros are step lists: <span className="mono">{`{action, selector, value}`}</span>.</span>} />
    {error?<ErrorBox message={error}/>:null}{notice?<div className="notice">{notice}</div>:null}
    <div className="grid grid-2">
      {canWrite?<Card><h2>{editing?"Edit principal":"New principal"}</h2><div className="stack">
        <Field label="Name"><input value={name} onChange={e=>setName(e.target.value)} placeholder="regular_user"/></Field>
        <Field label="Role label"><input value={roleLabel} onChange={e=>setRoleLabel(e.target.value)} placeholder="user / admin"/></Field>
        <Field label="Auth method"><select value={authMethod} onChange={e=>setAuthMethod(e.target.value)}><option value="form">form</option><option value="basic">basic</option><option value="bearer">bearer</option><option value="cookie">cookie</option></select></Field>
        <Field label="Login macro (JSON steps)"><textarea rows={12} value={macro} onChange={e=>setMacro(e.target.value)} spellCheck={false} /></Field>
        <div className="row"><Button onClick={save} disabled={busy||!name.trim()}>{editing?"Save":"Create"}</Button>{editing?<Button variant="ghost" onClick={testLogin} disabled={busy}>Test login</Button>:null}{editing?<Button variant="ghost" onClick={reset}>Cancel</Button>:null}</div>
        <p className="help">Test login runs the macro once and stores the resulting encrypted session. It does not create finding evidence.</p>
      </div></Card>:<Card><h2>Read-only role</h2><p className="muted">DFIR can inspect principals and sessions; offense/admin can edit.</p></Card>}
      <Card><h2>Principals</h2>{list.loading?<Loading/>:list.error?<ErrorBox message={list.error}/>:null}{!list.loading&&(list.data?.items||[]).length===0?<EmptyState title="No principals" hint="Create two identities for cross-principal testing."/>:null}<div className="stack">{(list.data?.items||[]).map(p=><div key={p.id} className="skill-card"><div className="row"><strong>{p.name}</strong><Pill tone="info">{p.role_label||"no role"}</Pill><Pill tone="muted">{p.auth_method}</Pill><div className="spacer"/>{canWrite?<><Button variant="ghost" className="btn-sm" onClick={()=>edit(p)}>edit</Button><Button variant="ghost" className="btn-sm" onClick={()=>remove(p)}>delete</Button></>:null}</div><div className="muted small">created {fmtTime(p.created_at)} · {Array.isArray(p.login_macro)?p.login_macro.length:0} macro steps</div><pre className="json-block" style={{maxHeight:120}}>{JSON.stringify(p.login_macro,null,2)}</pre></div>)}</div></Card>
    </div>
  </div>;
}

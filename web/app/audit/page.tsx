"use client";

import React from "react";
import { useAuth } from "@/lib/auth";
import { useApi } from "@/lib/hooks";
import type { AuditLog, ListResponse } from "@/lib/types";
import { Card, EmptyState, ErrorBox, Loading, PageHeader, Pill, fmtTime } from "@/components/ui";

export default function AuditPage() {
  const { role } = useAuth();
  const audit = useApi<ListResponse<AuditLog>>(role === "admin" || role === "dfir" ? "/api/audit?limit=500" : null);
  if (role !== "admin" && role !== "dfir") return <EmptyState title="Restricted" hint="Audit log is available to admin and DFIR." />;
  return (
    <div className="stack" style={{ gap: 18 }}>
      <PageHeader title="Audit log" description="Server-recorded writes with actor, role, method/path, resource and timestamp. Request bodies/secrets are never stored." />
      <Card>
        {audit.loading ? <Loading /> : null}
        {audit.error ? <ErrorBox message={audit.error} /> : null}
        {!audit.loading && (audit.data?.items || []).length === 0 ? <EmptyState title="No audit entries" /> : null}
        {(audit.data?.items || []).length ? (
          <div className="table-wrap"><table>
            <thead><tr><th>Time</th><th>Actor</th><th>Role</th><th>Action</th><th>Status</th><th>Resource</th><th>Remote</th></tr></thead>
            <tbody>{(audit.data?.items || []).map(a => (
              <tr key={a.id}>
                <td className="muted small">{fmtTime(a.created_at)}</td>
                <td>{a.actor}</td><td><Pill tone="info">{a.role}</Pill></td>
                <td className="mono small">{a.method} {a.path}</td>
                <td>{a.status}</td>
                <td className="mono small">{a.resource_type}{a.resource_id ? `/${a.resource_id.slice(0, 8)}` : ""}</td>
                <td className="muted small">{a.remote}</td>
              </tr>
            ))}</tbody>
          </table></div>
        ) : null}
      </Card>
    </div>
  );
}

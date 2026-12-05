"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { api, errMessage } from "./api";
import { useAuth } from "./auth";
import type { Engagement, ListResponse } from "./types";

const SELECTED_KEY = "hackbot_engagement";

interface EngagementState {
  engagements: Engagement[];
  selectedId: string;
  selected: Engagement | null;
  loading: boolean;
  error: string;
  select: (id: string) => void;
  refresh: () => void;
}
const Ctx = createContext<EngagementState | null>(null);

export function EngagementProvider({ children }: { children: React.ReactNode }) {
  const { token } = useAuth();
  const [engagements, setEngagements] = useState<Engagement[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [tick, setTick] = useState(0);

  useEffect(() => {
    if (!token) return;
    let alive = true;
    setLoading(true);
    api<ListResponse<Engagement>>("/api/engagements?limit=100")
      .then(out => {
        if (!alive) return;
        setEngagements(out.items || []);
        setError("");
        const stored = localStorage.getItem(SELECTED_KEY) || "";
        const valid = out.items?.some(e => e.id === stored);
        if (valid) setSelectedId(stored);
        else if (out.items?.length) {
          const first = out.items[0].id;
          setSelectedId(first);
          localStorage.setItem(SELECTED_KEY, first);
        } else setSelectedId("");
      })
      .catch(e => { if (alive) setError(errMessage(e)); })
      .finally(() => { if (alive) setLoading(false); });
    return () => { alive = false; };
  }, [token, tick]);

  const select = useCallback((id: string) => {
    setSelectedId(id);
    if (id) localStorage.setItem(SELECTED_KEY, id);
    else localStorage.removeItem(SELECTED_KEY);
  }, []);

  const refresh = useCallback(() => setTick(t => t + 1), []);
  const selected = engagements.find(e => e.id === selectedId) || null;
  const value = useMemo(() => ({
    engagements, selectedId, selected, loading, error, select, refresh,
  }), [engagements, selectedId, selected, loading, error, select, refresh]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useEngagement(): EngagementState {
  const ctx = useContext(Ctx);
  if (!ctx) throw new Error("useEngagement outside EngagementProvider");
  return ctx;
}

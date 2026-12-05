"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { api, setStoredToken, TOKEN_KEY } from "./api";

interface AuthState {
  token: string;
  user: string;
  role: string;
  ready: boolean;
  login: (username: string, password: string) => Promise<void>;
  logout: () => void;
}
const AuthContext = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [token, setToken] = useState("");
  const [user, setUser] = useState("");
  const [role, setRole] = useState("");
  const [ready, setReady] = useState(false);

  const logout = useCallback(() => {
    setStoredToken("");
    sessionStorage.removeItem("hackbot_role");
    sessionStorage.removeItem("hackbot_user");
    setToken("");
    setUser("");
    setRole("");
  }, []);

  useEffect(() => {
    let t = sessionStorage.getItem(TOKEN_KEY) || "";
    if (!t && location.hash.startsWith("#token=")) {
      t = decodeURIComponent(location.hash.slice("#token=".length));
      if (t) {
        setStoredToken(t);
        history.replaceState(null, "", location.pathname + location.search);
      }
    }
    setToken(t);
    const cachedRole = sessionStorage.getItem("hackbot_role") || "";
    const cachedUser = sessionStorage.getItem("hackbot_user") || "";
    if (cachedRole) setRole(cachedRole);
    if (cachedUser) setUser(cachedUser);
    if (t && (!cachedRole || !cachedUser)) {
      api<{ role?: string; user?: string }>("/api/me").then(me => {
        if (me.role) { sessionStorage.setItem("hackbot_role", me.role); setRole(me.role); }
        if (me.user) { sessionStorage.setItem("hackbot_user", me.user); setUser(me.user); }
      }).catch(() => {});
    }
    setReady(true);
    const onUnauthorized = () => logout();
    window.addEventListener("hackbot:unauthorized", onUnauthorized);
    return () => window.removeEventListener("hackbot:unauthorized", onUnauthorized);
  }, [logout]);

  const login = useCallback(async (username: string, password: string) => {
    const out = await api<{ token: string; role?: string; user?: string }>("/api/auth/login", {
      method: "POST",
      body: JSON.stringify({ username, password }),
    });
    setStoredToken(out.token);
    const r = out.role || "admin";
    sessionStorage.setItem("hackbot_role", r);
    if (out.user) sessionStorage.setItem("hackbot_user", out.user);
    setToken(out.token);
    setRole(r);
    setUser(out.user || "");
  }, []);

  const value = useMemo(() => ({ token, user, role, ready, login, logout }), [token, user, role, ready, login, logout]);
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth outside AuthProvider");
  return ctx;
}

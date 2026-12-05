"use client";

import { AuthProvider } from "@/lib/auth";
import { ThemeProvider } from "@/lib/theme";
import { EngagementProvider } from "@/lib/engagement";
import AppShell from "./AppShell";

export default function Providers({ children }: { children: React.ReactNode }) {
  return (
    <ThemeProvider>
    <AuthProvider>
      <EngagementProvider>
        <AppShell>{children}</AppShell>
      </EngagementProvider>
    </AuthProvider>
    </ThemeProvider>
  );
}

import type { Metadata } from "next";
import "./globals.css";
import "@xyflow/react/dist/style.css";
import Providers from "@/components/Providers";

export const metadata: Metadata = {
  title: "Hackbot",
  description: "Authorized multi-agent security orchestration console",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: `try{var t=localStorage.getItem('hackbot_theme');if(t!=='light'&&t!=='dark')t='dark';document.documentElement.dataset.theme=t;document.documentElement.style.colorScheme=t;}catch(e){document.documentElement.dataset.theme='dark';}` }} />
      </head>
      <body>
        <Providers>{children}</Providers>
      </body>
    </html>
  );
}

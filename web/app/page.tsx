"use client";

import { useEffect } from "react";

export default function Home() {
  useEffect(() => { window.location.replace("/engagements"); }, []);
  return (
    <div className="empty">
      <div className="empty-mark">H</div>
      <h3>Hackbot</h3>
      <p className="muted">Opening the console… <a href="/engagements">continue</a></p>
    </div>
  );
}

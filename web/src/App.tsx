import { useEffect, useState } from "react";
import { NavLink, Route, Routes } from "react-router-dom";
import { api } from "./api/client";
import AccountsPage from "./pages/AccountsPage";
import PeoplePage from "./pages/PeoplePage";
import SuggestionsPage from "./pages/SuggestionsPage";
import SearchPage from "./pages/SearchPage";

export default function App() {
  const [demo, setDemo] = useState<{ enabled: boolean; seeded: boolean } | null>(null);
  const [demoMsg, setDemoMsg] = useState("");

  useEffect(() => {
    api.demoStatus().then(setDemo).catch(() => setDemo(null));
  }, []);

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          Arec<span>ibo</span>
        </div>
        {demo?.enabled && (
          <div className="panel" style={{ padding: "0.65rem", fontSize: "0.85rem" }}>
            <div style={{ fontWeight: 700, marginBottom: "0.35rem" }}>Test mode</div>
            <div className="muted" style={{ marginBottom: "0.5rem" }}>
              Simulated Telegram + WhatsApp
            </div>
            <button
              style={{ width: "100%" }}
              disabled={demo.seeded}
              onClick={async () => {
                const res = await api.demoSeed();
                setDemoMsg(res.message);
                setDemo({ enabled: true, seeded: true });
              }}
            >
              {demo.seeded ? "Demo loaded" : "Load demo data"}
            </button>
            {demoMsg && <div className="muted" style={{ marginTop: "0.4rem" }}>{demoMsg}</div>}
          </div>
        )}
        <nav className="nav">
          <NavLink to="/" end>
            People
          </NavLink>
          <NavLink to="/accounts">Accounts</NavLink>
          <NavLink to="/suggestions">Suggestions</NavLink>
          <NavLink to="/search">Search</NavLink>
        </nav>
        <div className="muted" style={{ marginTop: "auto", fontSize: "0.8rem" }}>
          Multi-channel messenger hub
        </div>
      </aside>
      <div className="main">
        <Routes>
          <Route path="/" element={<PeoplePage />} />
          <Route path="/people/:id" element={<PeoplePage />} />
          <Route path="/accounts" element={<AccountsPage />} />
          <Route path="/suggestions" element={<SuggestionsPage />} />
          <Route path="/search" element={<SearchPage />} />
        </Routes>
      </div>
    </div>
  );
}

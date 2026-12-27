import { useEffect, useState } from "react";
import { NavLink, Route, Routes, useLocation } from "react-router-dom";
import { api } from "./api/client";
import { Icon } from "./components/ui";
import AccountsPage from "./pages/AccountsPage";
import GroupsPage from "./pages/GroupsPage";
import PeoplePage from "./pages/PeoplePage";
import SuggestionsPage from "./pages/SuggestionsPage";
import SearchPage from "./pages/SearchPage";

export default function App() {
  const location = useLocation();
  const [demo, setDemo] = useState<{ enabled: boolean; seeded: boolean } | null>(null);
  const [seeding, setSeeding] = useState(false);
  const [online, setOnline] = useState<boolean | null>(null);
  const [suggestionCount, setSuggestionCount] = useState(0);

  useEffect(() => {
    api.demoStatus().then(setDemo).catch(() => setDemo(null));
  }, []);

  useEffect(() => {
    const check = () =>
      api
        .health()
        .then(() => setOnline(true))
        .catch(() => setOnline(false));
    check();
    const t = setInterval(check, 15000);
    return () => clearInterval(t);
  }, []);

  useEffect(() => {
    api
      .suggestions()
      .then((s) => setSuggestionCount(Array.isArray(s) ? s.length : 0))
      .catch(() => setSuggestionCount(0));
  }, [location.pathname]);

  async function seedDemo() {
    setSeeding(true);
    try {
      await api.demoSeed();
      setDemo({ enabled: true, seeded: true });
    } finally {
      setSeeding(false);
    }
  }

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">
            <Icon name="chat" size={14} />
          </div>
          Arecibo
        </div>

        <div>
          <div className="nav-label">Workspace</div>
          <nav className="nav">
            <NavLink to="/" end className={({ isActive }) => (isActive || location.pathname.startsWith("/people") ? "active" : "")}>
              <Icon name="people" />
              People
            </NavLink>
            <NavLink to="/groups" className={({ isActive }) => (isActive || location.pathname.startsWith("/groups") ? "active" : "")}>
              <Icon name="groups" />
              Groups
            </NavLink>
            <NavLink to="/search">
              <Icon name="search" />
              Search
            </NavLink>
            <NavLink to="/suggestions">
              <Icon name="merge" />
              Suggestions
              {suggestionCount > 0 && <span className="nav-count">{suggestionCount}</span>}
            </NavLink>
            <NavLink to="/accounts">
              <Icon name="accounts" />
              Accounts
            </NavLink>
          </nav>
        </div>

        {demo?.enabled && (
          <div className="demo-card">
            <div className="demo-card-title">
              <Icon name="sparkles" size={14} />
              Test mode
            </div>
            <p>Simulated Telegram and WhatsApp accounts with sample conversations.</p>
            <button className={demo.seeded ? "secondary sm" : "sm"} disabled={demo.seeded || seeding} onClick={seedDemo}>
              {demo.seeded ? (
                <>
                  <Icon name="check" size={14} /> Demo data loaded
                </>
              ) : seeding ? (
                "Loading…"
              ) : (
                "Load demo data"
              )}
            </button>
          </div>
        )}

        <div className={`sidebar-footer ${demo?.enabled ? "" : "no-demo"}`}>
          <span className={`status ${online === null ? "" : online ? "ok" : "bad"}`}>
            {online === null ? "Connecting…" : online ? "Hub online" : "Hub offline"}
          </span>
        </div>
      </aside>

      <main className="main">
        <Routes>
          <Route path="/" element={<PeoplePage />} />
          <Route path="/people/:id" element={<PeoplePage />} />
          <Route path="/groups" element={<GroupsPage />} />
          <Route path="/groups/:id" element={<GroupsPage />} />
          <Route path="/accounts" element={<AccountsPage />} />
          <Route path="/suggestions" element={<SuggestionsPage />} />
          <Route path="/search" element={<SearchPage />} />
        </Routes>
      </main>
    </div>
  );
}

import { useEffect, useState } from "react";
import { Suggestion, api } from "../api/client";

export default function SuggestionsPage() {
  const [items, setItems] = useState<Suggestion[]>([]);
  const [error, setError] = useState("");

  const refresh = () =>
    api
      .suggestions()
      .then((s) => setItems(Array.isArray(s) ? s : []))
      .catch((e) => setError(e.message));

  useEffect(() => {
    refresh();
  }, []);

  return (
    <div className="content stack">
      <h1 className="h1">Merge suggestions</h1>
      {error && <div className="error">{error}</div>}
      <div className="panel stack">
        {items.length === 0 && <div className="muted">No pending suggestions.</div>}
        {items.map((s) => (
          <div key={s.ID} className="row" style={{ justifyContent: "space-between" }}>
            <div>
              <div>
                Merge <code>{s.PersonAID.slice(0, 8)}</code> ↔{" "}
                <code>{s.PersonBID.slice(0, 8)}</code>
              </div>
              <div className="muted">
                {s.Reason} · score {s.Score.toFixed(2)}
              </div>
            </div>
            <div className="row">
              <button
                onClick={async () => {
                  await api.acceptSuggestion(s.ID);
                  refresh();
                }}
              >
                Merge
              </button>
              <button
                className="secondary"
                onClick={async () => {
                  await api.dismissSuggestion(s.ID);
                  refresh();
                }}
              >
                Dismiss
              </button>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

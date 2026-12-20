import { FormEvent, useState } from "react";
import { Message, api } from "../api/client";

export default function SearchPage() {
  const [q, setQ] = useState("");
  const [results, setResults] = useState<Message[]>([]);
  const [error, setError] = useState("");

  async function onSearch(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      setResults(await api.search(q));
    } catch (err: any) {
      setError(err.message);
    }
  }

  return (
    <div className="content stack">
      <h1 className="h1">Search</h1>
      <form className="row" onSubmit={onSearch}>
        <input
          placeholder="Search all channels…"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
        <button type="submit">Search</button>
      </form>
      {error && <div className="error">{error}</div>}
      <div className="panel stack">
        {results.map((m) => (
          <div key={m.ID}>
            <div className="row">
              <span className={`badge ${m.Network}`}>{m.Network}</span>
              <span className="muted">{new Date(m.SentAt).toLocaleString()}</span>
            </div>
            <div>{m.Text}</div>
          </div>
        ))}
        {results.length === 0 && <div className="muted">No results.</div>}
      </div>
    </div>
  );
}

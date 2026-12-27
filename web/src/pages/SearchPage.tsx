import { FormEvent, ReactNode, useState } from "react";
import { Message, api, mediaPreview } from "../api/client";
import { EmptyState, ErrorBanner, Icon, NetworkIcon, NetworkBadge, PageHeader } from "../components/ui";

function highlight(text: string, q: string): ReactNode {
  const term = q.trim();
  if (!term) return text;
  const escaped = term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const parts = text.split(new RegExp(`(${escaped})`, "ig"));
  return parts.map((part, i) =>
    part.toLowerCase() === term.toLowerCase() ? <mark key={i}>{part}</mark> : part
  );
}

export default function SearchPage() {
  const [q, setQ] = useState("");
  const [searched, setSearched] = useState("");
  const [results, setResults] = useState<Message[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  async function onSearch(e: FormEvent) {
    e.preventDefault();
    if (!q.trim()) return;
    setError("");
    setLoading(true);
    try {
      setResults(await api.search(q));
      setSearched(q);
    } catch (err: any) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  }

  return (
    <div className="page">
      <div className="page-inner">
        <PageHeader title="Search" subtitle="Find any message across every connected network." />

        <form className="search-bar" onSubmit={onSearch}>
          <div className="input-icon">
            <Icon name="search" />
            <input placeholder="Search messages…" value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
          </div>
          <button type="submit" disabled={!q.trim() || loading}>
            {loading ? "Searching…" : "Search"}
          </button>
        </form>

        <ErrorBanner message={error} onDismiss={() => setError("")} />

        {searched && (
          <section className="card">
            <div className="card-header">
              <div>
                <h2>
                  {results.length} {results.length === 1 ? "result" : "results"}
                </h2>
                <p>for “{searched}”</p>
              </div>
            </div>
            {results.length === 0 ? (
              <EmptyState icon="search" title="No messages found">
                Try a different word or a shorter phrase.
              </EmptyState>
            ) : (
              <div className="list">
                {results.map((m) => (
                  <div key={m.ID} className="list-item result">
                    <NetworkIcon network={m.Network} size={32} />
                    <div className="result-body">
                      <div className="result-meta">
                        <NetworkBadge network={m.Network} />
                        <span>{m.Direction === "outbound" ? "Sent" : "Received"}</span>
                        <span className="sep-dot" />
                        <span>
                          {new Date(m.SentAt).toLocaleString([], {
                            dateStyle: "medium",
                            timeStyle: "short",
                          })}
                        </span>
                      </div>
                      <div className="result-text">{highlight(mediaPreview(m) || m.Text, searched)}</div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
        )}

        {!searched && (
          <section className="card">
            <EmptyState icon="search" title="Search your inbox">
              Results include messages from Telegram, WhatsApp and any other connected account.
            </EmptyState>
          </section>
        )}
      </div>
    </div>
  );
}

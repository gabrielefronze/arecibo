import { useEffect, useMemo, useState } from "react";
import { Person, Suggestion, api } from "../api/client";
import { Avatar, EmptyState, ErrorBanner, Icon, PageHeader } from "../components/ui";

export default function SuggestionsPage() {
  const [items, setItems] = useState<Suggestion[]>([]);
  const [people, setPeople] = useState<Person[]>([]);
  const [error, setError] = useState("");

  const refresh = () =>
    api
      .suggestions()
      .then((s) => setItems(Array.isArray(s) ? s : []))
      .catch((e) => setError(e.message));

  useEffect(() => {
    refresh();
    api
      .persons()
      .then((p) => setPeople(Array.isArray(p) ? p : []))
      .catch(() => setPeople([]));
  }, []);

  const names = useMemo(() => new Map(people.map((p) => [p.ID, p.DisplayName])), [people]);
  const nameOf = (id: string) => names.get(id) || `Person ${id.slice(0, 8)}`;

  async function act(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (err: any) {
      setError(err.message);
    }
    refresh();
  }

  return (
    <div className="page">
      <div className="page-inner">
        <PageHeader
          title="Merge suggestions"
          subtitle="Contacts that look like the same person across networks. Merging combines their timelines."
        />

        <ErrorBanner message={error} onDismiss={() => setError("")} />

        <section className="card">
          {items.length === 0 ? (
            <EmptyState icon="check" title="You're all caught up">
              New suggestions appear when Arecibo finds matching phone numbers, usernames, or names across networks.
            </EmptyState>
          ) : (
            <div className="list">
              {items.map((s) => (
                <div key={s.ID} className="list-item suggestion">
                  <div className="list-item-main">
                    <div className="suggestion-pair">
                      <div className="suggestion-person">
                        <Avatar name={nameOf(s.PersonAID)} seed={s.PersonAID} size={32} />
                        <span>{nameOf(s.PersonAID)}</span>
                      </div>
                      <span className="suggestion-link">
                        <Icon name="merge" size={15} />
                      </span>
                      <div className="suggestion-person">
                        <Avatar name={nameOf(s.PersonBID)} seed={s.PersonBID} size={32} />
                        <span>{nameOf(s.PersonBID)}</span>
                      </div>
                    </div>
                    {s.Reason && <div className="reason">{s.Reason}</div>}
                  </div>
                  <div className="score">
                    <div className="score-label">
                      Confidence <strong>{Math.round(s.Score * 100)}%</strong>
                    </div>
                    <div className="score-bar">
                      <div style={{ width: `${Math.min(100, Math.max(0, s.Score * 100))}%` }} />
                    </div>
                  </div>
                  <div className="row">
                    <button className="ghost sm" onClick={() => act(() => api.dismissSuggestion(s.ID))}>
                      Dismiss
                    </button>
                    <button className="sm" onClick={() => act(() => api.acceptSuggestion(s.ID))}>
                      <Icon name="merge" size={14} />
                      Merge
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}

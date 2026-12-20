import { FormEvent, useEffect, useMemo, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Message, Person, RemoteContact, api, connectWS } from "../api/client";

export default function PeoplePage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const [people, setPeople] = useState<Person[]>([]);
  const [messages, setMessages] = useState<Message[]>([]);
  const [nextCursor, setNextCursor] = useState<string | undefined>();
  const [idents, setIdents] = useState<RemoteContact[]>([]);
  const [text, setText] = useState("");
  const [network, setNetwork] = useState("");
  const [error, setError] = useState("");

  const selected = useMemo(() => people.find((p) => p.ID === id), [people, id]);

  const refreshPeople = () =>
    api
      .persons()
      .then((p) => setPeople(Array.isArray(p) ? p : []))
      .catch((e) => setError(e.message));

  useEffect(() => {
    refreshPeople();
    const ws = connectWS((event) => {
      if (event === "message" || event === "contact" || event === "history") {
        refreshPeople();
        if (id) loadTimeline(id, true);
      }
    });
    return () => ws.close();
  }, [id]);

  useEffect(() => {
    if (!id) {
      setMessages([]);
      setIdents([]);
      return;
    }
    loadTimeline(id, true);
    api.identities(id).then(setIdents).catch(() => setIdents([]));
  }, [id]);

  async function loadTimeline(personId: string, reset: boolean) {
    try {
      const page = await api.timeline(personId, reset ? undefined : nextCursor);
      setNextCursor(page.next);
      setMessages((prev) => (reset ? page.messages : [...prev, ...page.messages]));
      if (reset && page.messages[0]) {
        setNetwork(page.messages[0].Network);
      }
    } catch (e: any) {
      setError(e.message);
    }
  }

  async function onSend(e: FormEvent) {
    e.preventDefault();
    if (!id || !text.trim()) return;
    try {
      await api.send(id, text.trim(), network || undefined);
      setText("");
      await loadTimeline(id, true);
      await refreshPeople();
    } catch (err: any) {
      setError(err.message);
    }
  }

  const networks = Array.from(new Set(idents.map((i) => i.Network)));

  return (
    <div className="content" style={{ paddingTop: "0.75rem" }}>
      {error && <div className="error" style={{ marginBottom: "0.75rem" }}>{error}</div>}
      <div className="timeline-layout">
        <div className="panel" style={{ overflow: "auto" }}>
          <div className="h1">People</div>
          <div className="person-list">
            {people.map((p) => (
              <div
                key={p.ID}
                className={`person-row ${p.ID === id ? "active" : ""}`}
                onClick={() => navigate(`/people/${p.ID}`)}
              >
                <div>
                  <div>{p.DisplayName || "Unnamed"}</div>
                  <div className="person-meta">
                    {(p.Networks || []).map((n) => (
                      <span key={n} className={`badge ${n}`} style={{ marginRight: 4 }}>
                        {n}
                      </span>
                    ))}
                  </div>
                </div>
                {(p.UnreadCount || 0) > 0 && <div className="badge">{p.UnreadCount}</div>}
              </div>
            ))}
            {people.length === 0 && (
              <div className="muted">No contacts yet. Add and login a mock account.</div>
            )}
          </div>
        </div>

        <div className="panel chat">
          {!selected ? (
            <div className="muted">Select a person to see their unified timeline.</div>
          ) : (
            <>
              <div className="row" style={{ justifyContent: "space-between", marginBottom: "0.5rem" }}>
                <div>
                  <div className="h1" style={{ marginBottom: 0 }}>{selected.DisplayName}</div>
                  <div className="badges">
                    {idents.map((i) => (
                      <span key={i.ID} className={`badge ${i.Network}`}>
                        {i.Network}
                        {i.PhoneE164 ? ` ${i.PhoneE164}` : ""}
                      </span>
                    ))}
                  </div>
                </div>
                <div className="row">
                  {idents.map((i) => (
                    <button
                      key={i.ID}
                      className="secondary"
                      title="Split this identity into its own person"
                      onClick={async () => {
                        const res = await api.split(i.ID, i.DisplayName || i.RemoteID);
                        await refreshPeople();
                        navigate(`/people/${res.personId}`);
                      }}
                    >
                      Split {i.Network}
                    </button>
                  ))}
                </div>
              </div>

              <div className="messages">
                {messages.map((m) => (
                  <div key={m.ID} className={`bubble ${m.Direction}`}>
                    <div className="meta">
                      <span className={`badge ${m.Network}`}>{m.Network}</span>
                      <span>{new Date(m.SentAt).toLocaleString()}</span>
                    </div>
                    <div>{m.Text || <em className="muted">(no text)</em>}</div>
                  </div>
                ))}
                {nextCursor && (
                  <button className="secondary" onClick={() => loadTimeline(id!, false)}>
                    Load older
                  </button>
                )}
              </div>

              <form className="composer" onSubmit={onSend}>
                <select value={network} onChange={(e) => setNetwork(e.target.value)}>
                  <option value="">Auto</option>
                  {networks.map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
                <input
                  placeholder="Message…"
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                />
                <button type="submit">Send</button>
              </form>
            </>
          )}
        </div>
      </div>
    </div>
  );
}

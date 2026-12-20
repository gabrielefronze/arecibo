import { FormEvent, Fragment, useEffect, useMemo, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Message, Person, RemoteContact, api, connectWS } from "../api/client";
import {
  Avatar,
  EmptyState,
  ErrorBanner,
  Icon,
  NetworkBadge,
  clockTime,
  dayLabel,
  networkLabel,
  relativeTime,
} from "../components/ui";

export default function PeoplePage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const [people, setPeople] = useState<Person[]>([]);
  const [messages, setMessages] = useState<Message[]>([]);
  const [nextCursor, setNextCursor] = useState<string | undefined>();
  const [idents, setIdents] = useState<RemoteContact[]>([]);
  const [text, setText] = useState("");
  const [network, setNetwork] = useState("");
  const [filter, setFilter] = useState("");
  const [error, setError] = useState("");

  const selected = useMemo(() => people.find((p) => p.ID === id), [people, id]);

  const visiblePeople = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return people;
    return people.filter((p) => (p.DisplayName || "").toLowerCase().includes(q));
  }, [people, filter]);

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

  async function onSplit(i: RemoteContact) {
    try {
      const res = await api.split(i.ID, i.DisplayName);
      await refreshPeople();
      navigate(`/people/${res.personId}`);
    } catch (err: any) {
      setError(err.message);
    }
  }

  const networks = Array.from(new Set(idents.map((i) => i.Network)));

  return (
    <div className={`inbox ${id ? "has-selection" : ""}`}>
      <section className="inbox-list">
        <div className="inbox-list-header">
          <h1>
            People <span className="count">{people.length}</span>
          </h1>
          <div className="input-icon">
            <Icon name="search" size={14} />
            <input placeholder="Filter people…" value={filter} onChange={(e) => setFilter(e.target.value)} />
          </div>
        </div>
        <div className="inbox-scroll">
          {visiblePeople.map((p) => {
            const name = p.DisplayName || "Unnamed";
            const unread = p.UnreadCount || 0;
            const nets = p.Networks || [];
            return (
              <button
                key={p.ID}
                className={`convo ${p.ID === id ? "active" : ""} ${unread > 0 ? "has-unread" : ""}`}
                onClick={() => navigate(`/people/${p.ID}`)}
              >
                <Avatar name={name} seed={p.ID} size={40} />
                <div className="convo-main">
                  <div className="convo-top">
                    <span className="convo-name">{name}</span>
                    <span className="convo-time">{relativeTime(p.LastMessageAt)}</span>
                  </div>
                  <div className="convo-bottom">
                    <span className="convo-preview">
                      {p.LastText ? (
                        p.LastText
                      ) : nets.length > 0 ? (
                        <>
                          <span className="convo-nets">
                            {nets.map((n) => (
                              <span key={n} className={`net-dot ${n}`} />
                            ))}
                          </span>
                          {nets.map(networkLabel).join(" · ")}
                        </>
                      ) : (
                        "No messages yet"
                      )}
                    </span>
                    {unread > 0 && <span className="unread">{unread}</span>}
                  </div>
                </div>
              </button>
            );
          })}
          {people.length === 0 && (
            <EmptyState icon="people" title="No contacts yet">
              Connect an account on the Accounts page and your contacts will show up here.
            </EmptyState>
          )}
          {people.length > 0 && visiblePeople.length === 0 && (
            <EmptyState icon="search" title="No matches">
              Nobody matches “{filter}”.
            </EmptyState>
          )}
        </div>
      </section>

      <section className="chat">
        {!selected ? (
          <div style={{ flex: 1, display: "grid", placeItems: "center" }}>
            {error ? (
              <div style={{ padding: "1.5rem", width: "100%", maxWidth: 480 }}>
                <ErrorBanner message={error} onDismiss={() => setError("")} />
              </div>
            ) : (
              <EmptyState icon="chat" title="Select a conversation">
                Pick someone on the left to see every message you have exchanged with them, across all
                networks, in one timeline.
              </EmptyState>
            )}
          </div>
        ) : (
          <>
            <header className="chat-header">
              <Avatar name={selected.DisplayName || "Unnamed"} seed={selected.ID} size={40} />
              <div className="chat-header-main">
                <h2>{selected.DisplayName || "Unnamed"}</h2>
                <div className="row">
                  {idents.map((i) => (
                    <NetworkBadge key={i.ID} network={i.Network}>
                      {networkLabel(i.Network)}
                      {i.PhoneE164 ? ` · ${i.PhoneE164}` : i.Username ? ` · @${i.Username}` : ""}
                    </NetworkBadge>
                  ))}
                </div>
              </div>
              {idents.length > 1 && (
                <div className="row">
                  {idents.map((i) => (
                    <button
                      key={i.ID}
                      className="ghost sm"
                      title={`Split the ${networkLabel(i.Network)} identity into its own person`}
                      onClick={() => onSplit(i)}
                    >
                      <Icon name="split" size={14} />
                      Split {networkLabel(i.Network)}
                    </button>
                  ))}
                </div>
              )}
            </header>

            {error && (
              <div style={{ padding: "0.75rem 1.25rem 0" }}>
                <ErrorBanner message={error} onDismiss={() => setError("")} />
              </div>
            )}

            <div className="messages">
              {messages.map((m, idx) => {
                const day = new Date(m.SentAt).toDateString();
                const nextDay = messages[idx + 1] && new Date(messages[idx + 1].SentAt).toDateString();
                const newer = messages[idx - 1];
                const showMeta =
                  !newer ||
                  newer.Direction !== m.Direction ||
                  newer.Network !== m.Network ||
                  new Date(newer.SentAt).getTime() - new Date(m.SentAt).getTime() > 5 * 60 * 1000;
                return (
                  <Fragment key={m.ID}>
                    <div className={`bubble-wrap ${m.Direction} ${showMeta ? "group-end" : ""}`}>
                      <div className="bubble">{m.Text || <em style={{ opacity: 0.7 }}>No text content</em>}</div>
                      {showMeta && (
                        <div className={`bubble-meta ${m.Network}`}>
                          <Icon name={m.Network} size={11} />
                          <span>{networkLabel(m.Network)}</span>
                          <span className="sep-dot" />
                          <span>{clockTime(m.SentAt)}</span>
                        </div>
                      )}
                    </div>
                    {day !== nextDay && <div className="day-sep">{dayLabel(m.SentAt)}</div>}
                  </Fragment>
                );
              })}
              {nextCursor && (
                <button className="secondary sm load-older" onClick={() => loadTimeline(id!, false)}>
                  <Icon name="chevronUp" size={14} />
                  Load older messages
                </button>
              )}
              {messages.length === 0 && (
                <EmptyState icon="chat" title="No messages yet">
                  Say hello. Your message will be delivered over the network you pick below.
                </EmptyState>
              )}
            </div>

            <div className="composer-wrap">
              <form className="composer" onSubmit={onSend}>
                <select value={network} onChange={(e) => setNetwork(e.target.value)} title="Send via">
                  <option value="">Auto</option>
                  {networks.map((n) => (
                    <option key={n} value={n}>
                      {networkLabel(n)}
                    </option>
                  ))}
                </select>
                <input
                  placeholder="Write a message…"
                  value={text}
                  onChange={(e) => setText(e.target.value)}
                />
                <button type="submit" disabled={!text.trim()} aria-label="Send">
                  <Icon name="send" size={15} />
                </button>
              </form>
            </div>
          </>
        )}
      </section>
    </div>
  );
}

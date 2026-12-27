import { FormEvent, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Group, Message, api, connectWS } from "../api/client";
import { Avatar, EmptyState, ErrorBanner, Icon, NetworkBadge, networkLabel, relativeTime } from "../components/ui";
import { Composer, MessageList } from "./PeoplePage";

export default function GroupsPage() {
  const { id } = useParams();
  const navigate = useNavigate();
  const [groups, setGroups] = useState<Group[]>([]);
  const [messages, setMessages] = useState<Message[]>([]);
  const [nextCursor, setNextCursor] = useState<string | undefined>();
  const [text, setText] = useState("");
  const [filter, setFilter] = useState("");
  const [error, setError] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [replyTo, setReplyTo] = useState<Message | null>(null);
  const [typing, setTyping] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);
  const messagesRef = useRef<Message[]>([]);
  const nextCursorRef = useRef<string | undefined>(undefined);
  messagesRef.current = messages;
  nextCursorRef.current = nextCursor;

  const selected = useMemo(() => groups.find((g) => g.ID === id), [groups, id]);
  const visible = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return groups;
    return groups.filter((g) => (g.Title || "").toLowerCase().includes(q));
  }, [groups, filter]);

  const refresh = () =>
    api
      .groups()
      .then((g) => setGroups(Array.isArray(g) ? g : []))
      .catch((e) => setError(e.message));

  useEffect(() => {
    refresh();
    const ws = connectWS((event, payload) => {
      if (event === "message" || event === "history" || event === "message_update" || event === "receipt") {
        refresh();
        if (id) loadTimeline(id, true);
      }
      if (event === "typing") {
        const p = payload as { conversationId?: string; typing?: boolean; senderName?: string };
        if (p.conversationId === id) setTyping(p.typing ? `${p.senderName || "Someone"} is typing…` : "");
      }
    });
    return () => ws.close();
  }, [id]);

  useEffect(() => {
    if (!id) {
      setMessages([]);
      setNextCursor(undefined);
      setReplyTo(null);
      setTyping("");
      return;
    }
    setMessages([]);
    setNextCursor(undefined);
    setReplyTo(null);
    loadTimeline(id, true);
    api.markConversationRead(id).then(refresh).catch(() => undefined);
  }, [id]);

  async function loadTimeline(conversationId: string, reset: boolean) {
    try {
      const page = await api.conversationTimeline(conversationId, reset ? undefined : nextCursorRef.current);
      if (reset) {
        const latest = page.messages;
        const latestIds = new Set(latest.map((m) => m.ID));
        const oldestLatest = latest[latest.length - 1];
        const kept = messagesRef.current.filter((m) => {
          if (latestIds.has(m.ID) || !oldestLatest) return false;
          return m.SentAt < oldestLatest.SentAt || (m.SentAt === oldestLatest.SentAt && m.ID < oldestLatest.ID);
        });
        setMessages([...latest, ...kept]);
        setNextCursor(kept.length > 0 ? nextCursorRef.current : page.next);
      } else {
        setNextCursor(page.next);
        setMessages((prev) => [...prev, ...page.messages]);
      }
    } catch (e: any) {
      setError(e.message);
    }
  }

  async function onSend(e: FormEvent) {
    e.preventDefault();
    if (!id || (!text.trim() && !file)) return;
    try {
      await api.sendConversation(id, text.trim(), file || undefined, replyTo?.RemoteMessageID);
      setText("");
      setFile(null);
      setReplyTo(null);
      if (fileRef.current) fileRef.current.value = "";
      await loadTimeline(id, true);
      await refresh();
    } catch (err: any) {
      setError(err.message);
    }
  }

  const byRemote = useMemo(() => {
    const map = new Map<string, Message>();
    for (const m of messages) map.set(m.RemoteMessageID, m);
    return map;
  }, [messages]);

  return (
    <div className={`inbox ${id ? "has-selection" : ""}`}>
      <section className="inbox-list">
        <div className="inbox-list-header">
          <h1>
            Groups <span className="count">{groups.length}</span>
          </h1>
          <div className="input-icon">
            <Icon name="search" size={14} />
            <input placeholder="Filter groups…" value={filter} onChange={(e) => setFilter(e.target.value)} />
          </div>
        </div>
        <div className="inbox-scroll">
          {visible.map((g) => {
            const name = g.Title || "Group";
            const unread = g.UnreadCount || 0;
            return (
              <button
                key={g.ID}
                className={`convo ${g.ID === id ? "active" : ""} ${unread > 0 ? "has-unread" : ""}`}
                onClick={() => navigate(`/groups/${g.ID}`)}
              >
                <Avatar name={name} seed={g.ID} size={40} />
                <div className="convo-main">
                  <div className="convo-top">
                    <span className="convo-name">{name}</span>
                    <span className="convo-time">{relativeTime(g.LastMessageAt)}</span>
                  </div>
                  <div className="convo-bottom">
                    <span className="convo-preview">{g.LastText || networkLabel(g.Network)}</span>
                    {unread > 0 && <span className="unread">{unread}</span>}
                  </div>
                </div>
              </button>
            );
          })}
          {groups.length === 0 && (
            <EmptyState icon="groups" title="No groups yet">
              Group chats from Telegram and WhatsApp will show up here after history sync.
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
              <EmptyState icon="chat" title="Select a group">
                Open a group to see every member message in one timeline.
              </EmptyState>
            )}
          </div>
        ) : (
          <>
            <header className="chat-header">
              <Avatar name={selected.Title || "Group"} seed={selected.ID} size={40} />
              <div className="chat-header-main">
                <h2>{selected.Title || "Group"}</h2>
                <div className="row">
                  {typing ? (
                    <span className="typing-line">{typing}</span>
                  ) : (
                    <NetworkBadge network={selected.Network}>{networkLabel(selected.Network)}</NetworkBadge>
                  )}
                </div>
              </div>
            </header>
            {error && (
              <div style={{ padding: "0.75rem 1.25rem 0" }}>
                <ErrorBanner message={error} onDismiss={() => setError("")} />
              </div>
            )}
            <MessageList
              messages={messages}
              byRemote={byRemote}
              nextCursor={nextCursor}
              onLoadOlder={() => loadTimeline(id!, false)}
              onReply={setReplyTo}
              showSender
            />
            <Composer
              text={text}
              setText={setText}
              file={file}
              setFile={setFile}
              fileRef={fileRef}
              replyTo={replyTo}
              setReplyTo={setReplyTo}
              onSend={onSend}
            />
          </>
        )}
      </section>
    </div>
  );
}

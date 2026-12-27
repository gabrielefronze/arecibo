import { FormEvent, Fragment, RefObject, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import {
  Attachment,
  Message,
  Person,
  RemoteContact,
  api,
  connectWS,
  messageAttachments,
  messageReactions,
} from "../api/client";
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
  const [file, setFile] = useState<File | null>(null);
  const [replyTo, setReplyTo] = useState<Message | null>(null);
  const [typing, setTyping] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);
  const messagesRef = useRef<Message[]>([]);
  const nextCursorRef = useRef<string | undefined>(undefined);
  messagesRef.current = messages;
  nextCursorRef.current = nextCursor;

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
    const ws = connectWS((event, payload) => {
      if (event === "message" || event === "contact" || event === "history" || event === "message_update" || event === "receipt") {
        refreshPeople();
        if (id) loadTimeline(id, true);
      }
      if (event === "typing") {
        const p = payload as { personId?: string; typing?: boolean; senderName?: string };
        if (p.personId === id) setTyping(p.typing ? `${p.senderName || "Someone"} is typing…` : "");
      }
    });
    return () => ws.close();
  }, [id]);

  useEffect(() => {
    if (!id) {
      setMessages([]);
      setNextCursor(undefined);
      setIdents([]);
      setReplyTo(null);
      setTyping("");
      return;
    }
    setMessages([]);
    setNextCursor(undefined);
    setReplyTo(null);
    setTyping("");
    loadTimeline(id, true);
    api.identities(id).then(setIdents).catch(() => setIdents([]));
    api.markPersonRead(id).then(refreshPeople).catch(() => undefined);
  }, [id]);

  async function loadTimeline(personId: string, reset: boolean) {
    try {
      const page = await api.timeline(personId, reset ? undefined : nextCursorRef.current);
      if (reset) {
        const latest = page.messages;
        const latestIds = new Set(latest.map((m) => m.ID));
        const oldestLatest = latest[latest.length - 1];
        const kept = messagesRef.current.filter((m) => {
          if (latestIds.has(m.ID) || !oldestLatest) return false;
          return (
            m.SentAt < oldestLatest.SentAt ||
            (m.SentAt === oldestLatest.SentAt && m.ID < oldestLatest.ID)
          );
        });
        setMessages([...latest, ...kept]);
        setNextCursor(kept.length > 0 ? nextCursorRef.current : page.next);
      } else {
        setNextCursor(page.next);
        setMessages((prev) => [...prev, ...page.messages]);
      }
      if (reset && page.messages[0]) {
        setNetwork(page.messages[0].Network);
      }
    } catch (e: any) {
      setError(e.message);
    }
  }

  async function onSend(e: FormEvent) {
    e.preventDefault();
    if (!id || (!text.trim() && !file)) return;
    try {
      await api.send(id, text.trim(), network || undefined, file || undefined, replyTo?.RemoteMessageID);
      setText("");
      setFile(null);
      setReplyTo(null);
      if (fileRef.current) fileRef.current.value = "";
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
                <Avatar name={name} seed={p.ID} size={40} url={p.AvatarURL} />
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
              <Avatar name={selected.DisplayName || "Unnamed"} seed={selected.ID} size={40} url={selected.AvatarURL} />
              <div className="chat-header-main">
                <h2>{selected.DisplayName || "Unnamed"}</h2>
                <div className="row">
                  {typing ? (
                    <span className="typing-line">{typing}</span>
                  ) : (
                    idents.map((i) => (
                      <NetworkBadge key={i.ID} network={i.Network}>
                        {networkLabel(i.Network)}
                        {i.PhoneE164 ? ` · ${i.PhoneE164}` : i.Username ? ` · @${i.Username}` : ""}
                      </NetworkBadge>
                    ))
                  )}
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

            <MessageList
              messages={messages}
              byRemote={byRemote}
              nextCursor={nextCursor}
              onLoadOlder={() => loadTimeline(id!, false)}
              onReply={setReplyTo}
            />

            <Composer
              text={text}
              setText={setText}
              file={file}
              setFile={setFile}
              fileRef={fileRef}
              replyTo={replyTo}
              setReplyTo={setReplyTo}
              network={network}
              setNetwork={setNetwork}
              networks={networks}
              onSend={onSend}
            />
          </>
        )}
      </section>
    </div>
  );
}

export function albumAttachments(messages: Message[], m: Message): Attachment[] {
  if (!m.AlbumID) return messageAttachments(m);
  return messages.filter((x) => x.AlbumID === m.AlbumID).flatMap(messageAttachments);
}

export function MessageList({
  messages,
  byRemote,
  nextCursor,
  onLoadOlder,
  onReply,
  showSender,
}: {
  messages: Message[];
  byRemote: Map<string, Message>;
  nextCursor?: string;
  onLoadOlder: () => void;
  onReply: (m: Message) => void;
  showSender?: boolean;
}) {
  const seenAlbums = new Set<string>();
  return (
    <div className="messages">
      {messages.map((m, idx) => {
        if (m.AlbumID) {
          if (seenAlbums.has(m.AlbumID)) return null;
          seenAlbums.add(m.AlbumID);
        }
        const day = new Date(m.SentAt).toDateString();
        const nextDay = messages[idx + 1] && new Date(messages[idx + 1].SentAt).toDateString();
        const newer = messages[idx - 1];
        const showMeta =
          !newer ||
          newer.Direction !== m.Direction ||
          newer.Network !== m.Network ||
          new Date(newer.SentAt).getTime() - new Date(m.SentAt).getTime() > 5 * 60 * 1000;
        const quoted = m.ReplyToRemoteID ? byRemote.get(m.ReplyToRemoteID) : undefined;
        const atts = albumAttachments(messages, m);
        const deleted = !!m.DeletedAt;
        return (
          <Fragment key={m.ID}>
            <div className={`bubble-wrap ${m.Direction} ${showMeta ? "group-end" : ""}`}>
              {showSender && m.Direction === "inbound" && m.SenderName && (
                <div className="sender-name">{m.SenderName}</div>
              )}
              <div className={`bubble ${atts.length ? "has-media" : ""} ${deleted ? "deleted" : ""}`}>
                {quoted && (
                  <div className="quote">
                    {quoted.DeletedAt ? "Message deleted" : quoted.Text || "Media"}
                  </div>
                )}
                {!deleted && <MessageMedia attachments={atts} />}
                {deleted ? (
                  <em>Message deleted</em>
                ) : m.Text ? (
                  m.Text
                ) : atts.length === 0 ? (
                  <em style={{ opacity: 0.7 }}>No text content</em>
                ) : null}
                {m.EditedAt && !deleted && <span className="edited-flag">edited</span>}
              </div>
              {messageReactions(m).length > 0 && (
                <div className="reaction-row">
                  {messageReactions(m).map((r) => (
                    <span key={r.emoji} className="reaction-chip">
                      {r.emoji} {r.count > 1 ? r.count : ""}
                    </span>
                  ))}
                </div>
              )}
              <div className="bubble-actions">
                <button type="button" className="ghost sm" onClick={() => onReply(m)}>
                  Reply
                </button>
              </div>
              {showMeta && (
                <div className={`bubble-meta ${m.Network}`}>
                  <Icon name={m.Network} size={11} />
                  <span>{networkLabel(m.Network)}</span>
                  <span className="sep-dot" />
                  <span>{clockTime(m.SentAt)}</span>
                  {m.Direction === "outbound" && m.ReceiptStatus && (
                    <>
                      <span className="sep-dot" />
                      <span className="receipt">{receiptLabel(m.ReceiptStatus)}</span>
                    </>
                  )}
                </div>
              )}
            </div>
            {day !== nextDay && <div className="day-sep">{dayLabel(m.SentAt)}</div>}
          </Fragment>
        );
      })}
      {nextCursor && (
        <button className="secondary sm load-older" onClick={onLoadOlder}>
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
  );
}

function receiptLabel(status: string) {
  if (status === "read") return "Read";
  if (status === "delivered") return "Delivered";
  return "Sent";
}

export function Composer({
  text,
  setText,
  file,
  setFile,
  fileRef,
  replyTo,
  setReplyTo,
  network,
  setNetwork,
  networks,
  onSend,
}: {
  text: string;
  setText: (v: string) => void;
  file: File | null;
  setFile: (v: File | null) => void;
  fileRef: RefObject<HTMLInputElement>;
  replyTo: Message | null;
  setReplyTo: (v: Message | null) => void;
  network?: string;
  setNetwork?: (v: string) => void;
  networks?: string[];
  onSend: (e: FormEvent) => void;
}) {
  return (
    <div className="composer-wrap">
      {replyTo && (
        <div className="composer-file">
          <span>Replying to {replyTo.Text || "media"}</span>
          <button type="button" className="ghost sm icon-btn" aria-label="Cancel reply" onClick={() => setReplyTo(null)}>
            <Icon name="x" size={13} />
          </button>
        </div>
      )}
      {file && (
        <div className="composer-file">
          <Icon name="file" size={14} />
          <span>{file.name}</span>
          <button
            type="button"
            className="ghost sm icon-btn"
            aria-label="Remove attachment"
            onClick={() => {
              setFile(null);
              if (fileRef.current) fileRef.current.value = "";
            }}
          >
            <Icon name="x" size={13} />
          </button>
        </div>
      )}
      <form className="composer" onSubmit={onSend}>
        {networks && setNetwork && (
          <select value={network} onChange={(e) => setNetwork(e.target.value)} title="Send via">
            <option value="">Auto</option>
            {networks.map((n) => (
              <option key={n} value={n}>
                {networkLabel(n)}
              </option>
            ))}
          </select>
        )}
        <input
          ref={fileRef}
          type="file"
          hidden
          onChange={(e) => setFile(e.target.files?.[0] || null)}
        />
        <button
          type="button"
          className="ghost icon-btn"
          title="Attach a file"
          aria-label="Attach a file"
          onClick={() => fileRef.current?.click()}
        >
          <Icon name="paperclip" size={15} />
        </button>
        <input
          placeholder="Write a message…"
          value={text}
          onChange={(e) => setText(e.target.value)}
        />
        <button type="submit" disabled={!text.trim() && !file} aria-label="Send">
          <Icon name="send" size={15} />
        </button>
      </form>
    </div>
  );
}

export function MessageMedia({ attachments }: { attachments: Attachment[] }) {
  if (!attachments.length) return null;
  return (
    <div className={`media-stack ${attachments.length > 1 ? "album" : ""}`}>
      {attachments.map((att, i) => {
        const url = att.url;
        if (att.kind === "image" && url) {
          return <img key={i} className="media-image" src={url} alt={att.filename || "Photo"} />;
        }
        if (att.kind === "video" && url) {
          return <video key={i} className="media-video" src={url} controls />;
        }
        if (att.kind === "audio" && url) {
          return <audio key={i} className="media-audio" src={url} controls />;
        }
        return (
          <a key={i} className="media-file" href={url || undefined} download={att.filename || "file"} target="_blank" rel="noreferrer">
            <Icon name="file" size={16} />
            <span>{att.filename || "File"}</span>
          </a>
        );
      })}
    </div>
  );
}

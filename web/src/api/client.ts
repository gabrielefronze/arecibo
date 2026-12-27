export type Account = {
  id: string;
  network: string;
  displayName: string;
  status: string;
  createdAt: string;
};

export type Person = {
  ID: string;
  DisplayName: string;
  AvatarURL?: string | null;
  Notes: string;
  Networks?: string[];
  LastMessageAt?: string | null;
  LastText?: string;
  UnreadCount?: number;
};

export type Attachment = {
  kind: string;
  mime?: string;
  url?: string;
  filename?: string;
  size?: number;
  thumbUrl?: string;
};

export type Message = {
  ID: string;
  ConversationID: string;
  AccountID: string;
  Network: string;
  RemoteMessageID: string;
  RemoteChatID: string;
  SenderRemoteID: string;
  Direction: string;
  Text: string;
  SentAt: string;
  Attachments?: Attachment[];
  AttachmentsJSON?: string;
};

export function messageAttachments(m: Message): Attachment[] {
  if (Array.isArray(m.Attachments) && m.Attachments.length > 0) return m.Attachments;
  if (m.AttachmentsJSON) {
    try {
      const parsed = JSON.parse(m.AttachmentsJSON);
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }
  return [];
}

export function mediaPreview(m: Message): string {
  if (m.Text?.trim()) return m.Text;
  const att = messageAttachments(m)[0];
  if (!att) return "";
  if (att.kind === "image") return "Photo";
  if (att.kind === "video") return "Video";
  if (att.kind === "audio") return "Audio";
  return att.filename || "File";
}

export type RemoteContact = {
  ID: string;
  AccountID: string;
  Network: string;
  RemoteID: string;
  DisplayName: string;
  PhoneE164?: string | null;
  Username?: string | null;
};

export type Suggestion = {
  ID: string;
  PersonAID: string;
  PersonBID: string;
  Reason: string;
  Score: number;
  Status: string;
};

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(init?.headers || {}) },
    ...init,
  });
  if (!res.ok) {
    let msg = res.statusText;
    try {
      const body = await res.json();
      msg = body.error || msg;
    } catch {
      /* ignore */
    }
    throw new Error(msg);
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json();
  // Go encodes empty slices as null; treat as [].
  return (data === null ? [] : data) as T;
}

export const api = {
  accounts: () => req<Account[]>("/api/accounts"),
  createAccount: (body: {
    network: string;
    displayName?: string;
    config?: Record<string, string>;
  }) =>
    req<{ id: string }>("/api/accounts", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  deleteAccount: (id: string) =>
    req<void>(`/api/accounts/${id}`, { method: "DELETE" }),
  startLogin: (id: string) =>
    req<{ sessionId: string }>(`/api/accounts/${id}/login`, { method: "POST" }),
  respondLogin: (id: string, sessionId: string, value: string) =>
    req(`/api/accounts/${id}/login/${sessionId}/respond`, {
      method: "POST",
      body: JSON.stringify({ value }),
    }),
  startAccount: (id: string) =>
    req(`/api/accounts/${id}/start`, { method: "POST" }),
  stopAccount: (id: string) =>
    req(`/api/accounts/${id}/stop`, { method: "POST" }),

  persons: () => req<Person[]>("/api/persons"),
  person: (id: string) => req<Person>(`/api/persons/${id}`),
  identities: (id: string) => req<RemoteContact[]>(`/api/persons/${id}/identities`),
  timeline: (id: string, before?: string) => {
    const q = before ? `?before=${encodeURIComponent(before)}` : "";
    return req<{ messages: Message[]; next?: string }>(
      `/api/persons/${id}/timeline${q}`
    );
  },
  send: async (id: string, text: string, network?: string, file?: File) => {
    if (file) {
      const body = new FormData();
      body.append("text", text);
      if (network) body.append("network", network);
      body.append("file", file);
      const res = await fetch(`/api/persons/${id}/messages`, { method: "POST", body });
      if (!res.ok) {
        let msg = res.statusText;
        try {
          const data = await res.json();
          msg = data.error || msg;
        } catch {
          /* ignore */
        }
        throw new Error(msg);
      }
      return res.json();
    }
    return req(`/api/persons/${id}/messages`, {
      method: "POST",
      body: JSON.stringify({ text, network }),
    });
  },
  merge: (targetId: string, sourceId: string) =>
    req("/api/persons/merge", {
      method: "POST",
      body: JSON.stringify({ targetId, sourceId }),
    }),
  split: (remoteContactId: string, displayName: string) =>
    req<{ personId: string }>("/api/persons/split", {
      method: "POST",
      body: JSON.stringify({ remoteContactId, displayName }),
    }),
  suggestions: () => req<Suggestion[]>("/api/suggestions"),
  acceptSuggestion: (id: string) =>
    req(`/api/suggestions/${id}/accept`, { method: "POST" }),
  dismissSuggestion: (id: string) =>
    req(`/api/suggestions/${id}/dismiss`, { method: "POST" }),
  search: (q: string) =>
    req<Message[]>(`/api/search?q=${encodeURIComponent(q)}`),

  health: () => req<unknown>("/api/health"),
  demoStatus: () =>
    req<{ enabled: boolean; seeded: boolean }>("/api/demo"),
  demoSeed: () =>
    req<{ created: boolean; message: string }>("/api/demo/seed", {
      method: "POST",
    }),
};

export function connectWS(
  onEvent: (event: string, payload: unknown) => void,
  loginSession?: string
) {
  const proto = location.protocol === "https:" ? "wss" : "ws";
  const q = loginSession ? `?loginSession=${loginSession}` : "";
  const ws = new WebSocket(`${proto}://${location.host}/api/ws${q}`);
  ws.onmessage = (ev) => {
    try {
      const data = JSON.parse(ev.data);
      if (data.event === "login") {
        onEvent("login", data);
      } else {
        onEvent(data.event, data.payload);
      }
    } catch {
      /* ignore */
    }
  };
  return ws;
}

import { FormEvent, useEffect, useState } from "react";
import { Account, api, connectWS } from "../api/client";

type LoginState = {
  accountId: string;
  sessionId: string;
  prompt?: string;
  qr?: string;
  info?: string;
  done?: boolean;
  error?: string;
};

export default function AccountsPage() {
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [network, setNetwork] = useState("mock");
  const [displayName, setDisplayName] = useState("");
  const [loginMethod, setLoginMethod] = useState("qr");
  const [error, setError] = useState("");
  const [login, setLogin] = useState<LoginState | null>(null);
  const [response, setResponse] = useState("");

  const refresh = () =>
    api
      .accounts()
      .then((a) => setAccounts(Array.isArray(a) ? a : []))
      .catch((e) => setError(e.message));

  useEffect(() => {
    refresh();
  }, []);

  async function onCreate(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      const config: Record<string, string> = {};
      if (network === "telegram") {
        config.login_method = loginMethod;
      }
      await api.createAccount({
        network,
        displayName: displayName || network,
        config,
      });
      setDisplayName("");
      await refresh();
    } catch (err: any) {
      setError(err.message);
    }
  }

  async function startLogin(id: string) {
    setError("");
    try {
      const { sessionId } = await api.startLogin(id);
      setLogin({ accountId: id, sessionId });
      const ws = connectWS((event, payload) => {
        if (event !== "login") return;
        const data = payload as any;
        setLogin((prev) => {
          if (!prev || prev.sessionId !== data.sessionId) return prev;
          if (data.type === "qr") {
            return {
              ...prev,
              qr: data.data?.pngBase64,
              prompt: undefined,
              info: "Scan with Telegram → Settings → Devices → Link Desktop Device",
            };
          }
          if (data.type === "ask_phone") {
            return { ...prev, prompt: "Enter phone number (E.164)", qr: undefined };
          }
          if (data.type === "ask_code") {
            return { ...prev, prompt: data.data?.hint || "Enter code", qr: undefined };
          }
          if (data.type === "ask_password") {
            return {
              ...prev,
              prompt: data.data?.hint || "Enter 2FA password",
              qr: undefined,
            };
          }
          if (data.type === "info") {
            return { ...prev, info: data.data?.message };
          }
          if (data.type === "done") {
            refresh();
            return { ...prev, done: true, prompt: undefined };
          }
          if (data.type === "error") {
            return { ...prev, error: data.data?.message };
          }
          return prev;
        });
      }, sessionId);
      // keep socket for login lifetime
      (window as any).__areciboLoginWS = ws;
    } catch (err: any) {
      setError(err.message);
    }
  }

  async function submitLogin(e: FormEvent) {
    e.preventDefault();
    if (!login) return;
    await api.respondLogin(login.accountId, login.sessionId, response);
    setResponse("");
  }

  return (
    <div className="content stack">
      <h1 className="h1">Accounts</h1>
      {error && <div className="error">{error}</div>}

      <form className="panel stack" onSubmit={onCreate}>
        <div className="row">
          <select value={network} onChange={(e) => setNetwork(e.target.value)} style={{ maxWidth: 180 }}>
            <option value="mock">Mock</option>
            <option value="telegram">Telegram</option>
            <option value="whatsapp">WhatsApp</option>
          </select>
          <input
            placeholder="Display name"
            value={displayName}
            onChange={(e) => setDisplayName(e.target.value)}
          />
          <button type="submit">Add account</button>
        </div>
        {network === "telegram" && (
          <div className="row">
            <select
              value={loginMethod}
              onChange={(e) => setLoginMethod(e.target.value)}
              style={{ maxWidth: 220 }}
            >
              <option value="qr">Login with QR code</option>
              <option value="phone">Login with phone + code</option>
            </select>
            <span className="muted">
              Credentials come from TELEGRAM_API_ID / TELEGRAM_API_HASH in .env
            </span>
          </div>
        )}
      </form>

      <div className="panel stack">
        {accounts.length === 0 && <div className="muted">No accounts yet. Add a mock account to try the hub.</div>}
        {accounts.map((a) => (
          <div key={a.id} className="row" style={{ justifyContent: "space-between" }}>
            <div>
              <div>
                <strong>{a.displayName}</strong>{" "}
                <span className={`badge ${a.network}`}>{a.network}</span>
              </div>
              <div className="muted">{a.status} · {a.id.slice(0, 8)}</div>
            </div>
            <div className="row">
              <button className="secondary" onClick={() => startLogin(a.id)}>
                Login
              </button>
              <button className="secondary" onClick={() => api.startAccount(a.id).then(refresh)}>
                Start
              </button>
              <button className="secondary" onClick={() => api.stopAccount(a.id).then(refresh)}>
                Stop
              </button>
              <button className="danger" onClick={() => api.deleteAccount(a.id).then(refresh)}>
                Delete
              </button>
            </div>
          </div>
        ))}
      </div>

      {login && (
        <div className="panel stack">
          <h2 className="h1">Login flow</h2>
          {login.info && <div className="muted">{login.info}</div>}
          {login.error && <div className="error">{login.error}</div>}
          {login.done && <div>Login complete. You can start the account.</div>}
          {login.qr && <img className="qr" src={`data:image/png;base64,${login.qr}`} alt="QR" />}
          {login.prompt && (
            <form className="row" onSubmit={submitLogin}>
              <input
                placeholder={login.prompt}
                value={response}
                onChange={(e) => setResponse(e.target.value)}
                autoFocus
              />
              <button type="submit">Submit</button>
            </form>
          )}
          <button className="secondary" onClick={() => setLogin(null)}>
            Close
          </button>
        </div>
      )}
    </div>
  );
}

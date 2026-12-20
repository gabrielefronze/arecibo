import { FormEvent, useEffect, useState } from "react";
import { Account, api, connectWS } from "../api/client";
import { EmptyState, ErrorBanner, Icon, NetworkIcon, PageHeader, networkLabel, relativeTime } from "../components/ui";

type LoginState = {
  accountId: string;
  sessionId: string;
  prompt?: string;
  qr?: string;
  info?: string;
  done?: boolean;
  error?: string;
};

function statusClass(status: string) {
  const s = status.toLowerCase();
  if (["connected", "logged_in", "running", "online"].includes(s)) return "ok";
  if (s.includes("error") || s.includes("fail") || s === "disconnected") return "bad";
  if (s.includes("login") || s.includes("pending") || s.includes("connecting")) return "warn";
  return "";
}

function statusLabel(status: string) {
  const s = status.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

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

  async function run(action: () => Promise<unknown>) {
    setError("");
    try {
      await action();
    } catch (err: any) {
      setError(err.message);
    }
    await refresh();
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
              info: "Open Telegram → Settings → Devices → Link Desktop Device, then scan this code.",
            };
          }
          if (data.type === "ask_phone") {
            return { ...prev, prompt: "Phone number in international format, e.g. +14155550123", qr: undefined };
          }
          if (data.type === "ask_code") {
            return { ...prev, prompt: data.data?.hint || "Verification code", qr: undefined };
          }
          if (data.type === "ask_password") {
            return {
              ...prev,
              prompt: data.data?.hint || "Two-step verification password",
              qr: undefined,
            };
          }
          if (data.type === "info") {
            return { ...prev, info: data.data?.message };
          }
          if (data.type === "done") {
            refresh();
            return { ...prev, done: true, prompt: undefined, qr: undefined };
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

  const loginAccount = login && accounts.find((a) => a.id === login.accountId);
  const waiting = login && !login.done && !login.error && !login.qr && !login.prompt;

  return (
    <div className="page">
      <div className="page-inner">
        <PageHeader title="Accounts" subtitle="Connect messaging networks so Arecibo can pull in your conversations." />

        <ErrorBanner message={error} onDismiss={() => setError("")} />

        <section className="card">
          <div className="card-header">
            <div>
              <h2>Connect a new account</h2>
              <p>After adding it, sign in to start syncing contacts and messages.</p>
            </div>
          </div>
          <div className="card-body">
            <form className="add-account-form" onSubmit={onCreate}>
              <label className="field narrow">
                <span>Network</span>
                <select value={network} onChange={(e) => setNetwork(e.target.value)}>
                  <option value="mock">Mock</option>
                  <option value="telegram">Telegram</option>
                  <option value="whatsapp">WhatsApp</option>
                </select>
              </label>
              {network === "telegram" && (
                <label className="field narrow">
                  <span>Sign-in method</span>
                  <select value={loginMethod} onChange={(e) => setLoginMethod(e.target.value)}>
                    <option value="qr">QR code</option>
                    <option value="phone">Phone and code</option>
                  </select>
                </label>
              )}
              <label className="field">
                <span>Display name</span>
                <input
                  placeholder={`e.g. Personal ${networkLabel(network)}`}
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                />
              </label>
              <button type="submit">
                <Icon name="plus" size={15} />
                Add account
              </button>
            </form>
            {network === "telegram" && (
              <div className="hint">
                <Icon name="alert" size={14} />
                <span>
                  Requires <code>TELEGRAM_API_ID</code> and <code>TELEGRAM_API_HASH</code> in your <code>.env</code>.
                </span>
              </div>
            )}
          </div>
        </section>

        <section className="card">
          <div className="card-header">
            <div>
              <h2>Connected accounts</h2>
              <p>
                {accounts.length} {accounts.length === 1 ? "account" : "accounts"}
              </p>
            </div>
          </div>
          {accounts.length === 0 ? (
            <EmptyState icon="accounts" title="No accounts yet">
              Add a Mock account above to try the hub without real credentials.
            </EmptyState>
          ) : (
            <div className="list">
              {accounts.map((a) => (
                <div key={a.id} className="list-item">
                  <NetworkIcon network={a.network} size={38} />
                  <div className="list-item-main">
                    <div className="list-item-title">{a.displayName}</div>
                    <div className="list-item-sub">
                      <span>{networkLabel(a.network)}</span>
                      <span className="sep-dot" />
                      <span className={`status ${statusClass(a.status)}`}>{statusLabel(a.status)}</span>
                      <span className="sep-dot" />
                      <span title={a.id}>Added {relativeTime(a.createdAt)}</span>
                    </div>
                  </div>
                  <div className="row">
                    <button className="secondary sm" onClick={() => startLogin(a.id)}>
                      <Icon name="login" size={14} />
                      Sign in
                    </button>
                    <button className="ghost sm icon-btn" title="Start" onClick={() => run(() => api.startAccount(a.id))}>
                      <Icon name="play" size={14} />
                    </button>
                    <button className="ghost sm icon-btn" title="Stop" onClick={() => run(() => api.stopAccount(a.id))}>
                      <Icon name="stop" size={14} />
                    </button>
                    <button
                      className="danger-ghost sm icon-btn"
                      title="Delete account"
                      onClick={() => {
                        if (confirm(`Delete “${a.displayName}”? This cannot be undone.`)) {
                          run(() => api.deleteAccount(a.id));
                        }
                      }}
                    >
                      <Icon name="trash" size={14} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>

      {login && (
        <div className="modal-backdrop" onClick={() => setLogin(null)}>
          <div className="modal" role="dialog" aria-modal="true" onClick={(e) => e.stopPropagation()}>
            <div className="card-header">
              <div className="row" style={{ gap: "0.75rem", flexWrap: "nowrap" }}>
                {loginAccount && <NetworkIcon network={loginAccount.network} size={32} />}
                <div>
                  <h2>Sign in{loginAccount ? ` to ${networkLabel(loginAccount.network)}` : ""}</h2>
                  {loginAccount && <p>{loginAccount.displayName}</p>}
                </div>
              </div>
              <button className="ghost icon-btn sm" onClick={() => setLogin(null)} aria-label="Close">
                <Icon name="x" size={15} />
              </button>
            </div>
            <div className="card-body">
              {login.error && <ErrorBanner message={login.error} />}
              {login.done && (
                <div className="banner success-banner">
                  <Icon name="check" />
                  <span>Signed in. You can now start the account to begin syncing.</span>
                </div>
              )}
              {waiting && (
                <div className="row muted" style={{ justifyContent: "center", padding: "1.5rem 0" }}>
                  <div className="spinner" />
                  Waiting for the network…
                </div>
              )}
              {login.qr && <img className="qr" src={`data:image/png;base64,${login.qr}`} alt="Sign-in QR code" />}
              {login.info && !login.done && <div className="muted" style={{ fontSize: 13, textAlign: "center" }}>{login.info}</div>}
              {login.prompt && (
                <form className="stack" onSubmit={submitLogin}>
                  <label className="field">
                    <span>{login.prompt}</span>
                    <input value={response} onChange={(e) => setResponse(e.target.value)} autoFocus />
                  </label>
                  <button type="submit" disabled={!response}>
                    Continue
                  </button>
                </form>
              )}
            </div>
            <div className="modal-footer">
              <button className={login.done ? "" : "secondary"} onClick={() => setLogin(null)}>
                {login.done ? "Done" : "Cancel"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

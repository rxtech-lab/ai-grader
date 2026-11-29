type Native = {
  session(): Promise<string>;
  handoff(url: string): Promise<void>;
  pickSQLite(create: boolean): Promise<string | null>;
  update(): Promise<void>;
  checkForUpdates(): Promise<void>;
  about(): Promise<{ needsAcknowledgment: boolean; updateAvailable: boolean; checkSupported: boolean; canCheck: boolean }>;
  acknowledge(): Promise<void>;
};
declare global { interface Window { graderDesktop?: Native } }

let session: Promise<string> | undefined;
export function localSession() {
  session ??= (async () => {
    const desktop = await window.graderDesktop?.session();
    const response = await fetch("/api/passkey/session", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ desktop }) });
    if (!response.ok) throw new Error("Open Grader at its local address to start a session.");
    return (await response.json()).session as string;
  })().catch(error => { session = undefined; throw error; });
  return session;
}

export async function localPost<T>(path: string, body: unknown = {}, method = "POST", retry = true): Promise<T> {
  const res = await fetch(path, { method, headers: { "Content-Type": "application/json", "X-Grader-Session": await localSession() },
    ...(method === "GET" ? {} : { body: JSON.stringify(body) }), cache: "no-store" });
  if (res.status === 403 && method === "GET" && retry) { session = undefined; return localPost(path, body, method, false); }
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data as T;
}

interface Ceremony {
  action: "register" | "stage" | "confirm" | "unlock" | "verified";
  options: { publicKey: PublicKeyCredentialCreationOptionsJSON & PublicKeyCredentialRequestOptionsJSON };
}
function encode(data: ArrayBuffer) {
  return btoa(Array.from(new Uint8Array(data), b => String.fromCharCode(b)).join("")).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// Construct only the fields used by the verifier. Credential.toJSON() includes
// PRF output on supporting browsers and must never be sent to the service.
async function answer(c: Ceremony) {
  if (typeof PublicKeyCredential === "undefined") throw new Error("This browser does not support passkeys. Open Grader in a supported browser.");
  if (c.action === "register") {
    const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(c.options.publicKey);
    const key = await navigator.credentials.create({ publicKey }) as PublicKeyCredential | null;
    if (!key) throw new Error("Passkey creation was canceled.");
    const response = key.response as AuthenticatorAttestationResponse;
    return { credential: { id: key.id, rawId: encode(key.rawId), type: key.type, clientExtensionResults: {},
      response: { attestationObject: encode(response.attestationObject), clientDataJSON: encode(response.clientDataJSON) } } };
  }
  const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON(c.options.publicKey);
  const key = await navigator.credentials.get({ publicKey }) as PublicKeyCredential | null;
  if (!key) throw new Error("Passkey unlock was canceled.");
  const extensions = key.getClientExtensionResults() as { prf?: { results?: { first?: ArrayBuffer } } };
  const first = extensions.prf?.results?.first;
  if (!first || first.byteLength !== 32) throw new Error("This passkey did not return a PRF result. Retry with the passkey and browser used for setup.");
  const input = publicKey.extensions as { prf: { eval: { first: ArrayBuffer } } };
  const material = await crypto.subtle.importKey("raw", first, "HKDF", false, ["deriveBits"]);
  new Uint8Array(first).fill(0);
  const derived = await crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt: input.prf.eval.first,
    info: new TextEncoder().encode("ai-grader/connections/wrap/v1") }, material, 256);
  const response = key.response as AuthenticatorAssertionResponse;
  const wrappingKey = encode(derived);
  new Uint8Array(derived).fill(0);
  return { wrappingKey, credential: { id: key.id, rawId: encode(key.rawId), type: key.type, clientExtensionResults: {},
    response: { clientDataJSON: encode(response.clientDataJSON), authenticatorData: encode(response.authenticatorData),
      signature: encode(response.signature), userHandle: response.userHandle && encode(response.userHandle) } } };
}

export async function verifyPasskey(ticket?: string, progress?: (action: string) => void) {
  let c = await localPost<Ceremony>("/api/passkey/" + (ticket ? "claim" : "begin"), { ticket });
  try {
    while (c.action !== "verified") {
      progress?.(c.action);
      c = await localPost<Ceremony>("/api/passkey/next", await answer(c));
    }
    if (!ticket && !await completePasskey()) throw new Error("The passkey completion expired. Try again.");
  } catch (error) {
    await localPost("/api/passkey/abandon").catch(() => {});
    throw error;
  }
}
export async function completePasskey() {
  return (await localPost<{ action: string }>("/api/passkey/complete")).action === "unlocked";
}
export async function browserHandoff(signal: AbortSignal) {
  const bridge = window.graderDesktop;
  if (!bridge) throw new Error("Open Grader in a browser that supports passkeys.");
  const { url } = await localPost<{ url: string }>("/api/passkey/handoff");
  await bridge.handoff(url);
  const deadline = Date.now() + 180000;
  try {
    while (!signal.aborted && Date.now() < deadline) {
      if (await completePasskey()) return;
      await new Promise(resolve => setTimeout(resolve, 400));
    }
    throw new Error(signal.aborted ? "Browser unlock canceled." : "Browser unlock expired. Try again.");
  } finally { await localPost("/api/passkey/cancel"); }
}

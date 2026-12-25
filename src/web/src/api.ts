import { ref } from 'vue';
import { sign } from './device';

type Details = Record<string, string | number | undefined>;

export class ApiError extends Error {
  readonly code: string;

  constructor(
    readonly status: number,
    readonly details: Details = {},
  ) {
    super(`Request failed with status ${status}`);
    // Without a code, the answer comes from a proxy and not from our server.
    const fallback = status === 413 ? 'proxy_limit' : status === 0 || status >= 500 ? 'network' : 'other';
    this.code = String(details.error ?? fallback);
  }

  /** Worth trying again without the user doing anything. */
  get temporary() {
    return [0, 408, 409, 429, 502, 503, 504].includes(this.status) || this.status >= 520;
  }
}

/** The version of the server, if this page is from before an update. */
export const newVersion = ref<string>();

function checkVersion(version: string | null) {
  if (version && version !== document.documentElement.dataset.version) newVersion.value = version;
}

/** Gets the new version of the page, but only once, in case something keeps serving the old one. */
export function update(): boolean {
  if (!newVersion.value || sessionStorage.getItem('updated-to') === newVersion.value) return false;
  sessionStorage.setItem('updated-to', newVersion.value);
  location.reload();
  return true;
}

interface Options {
  json?: unknown;
  body?: Blob;
  onProgress?: (sent: number) => void;
}

export interface Session {
  signedIn?: boolean;
  /** Signed out because of a new password. The name is still known. */
  passwordChanged?: boolean;
  /** The server knows the device, but it could not prove that it is the same one. */
  confirmDevice?: boolean;
  name?: string;
  albumName?: string;
  problem?: string;
  canView?: boolean;
  chunkSize?: number;
  /** Missing if it should not be shown */
  version?: string;
}

/* The server gives out passes for a short time to devices that prove that they have their key. */

let pass: string | undefined;
let renewAt = 0;
let opening: Promise<Session> | undefined;

/** Proves who we are and gets a new pass. Without one, the answer tells why we have to sign in. */
export function openSession(): Promise<Session> {
  opening ??= prove().finally(() => (opening = undefined));
  return opening;
}

async function prove(): Promise<Session> {
  const { challenge, ...known } = await send<Session & { challenge?: string }>('GET', '/api/session');
  if (!challenge) return known;
  // Phones sometimes fail to open the storage right after waking up. That does not mean that the key is gone.
  const signature = await sign(challenge).catch(() => sign(challenge));
  if (!signature) return { ...known, confirmDevice: true };
  try {
    const answer = await send<Session & { pass: string; passSeconds: number }>('POST', '/api/session', {
      json: { challenge, signature },
    });
    pass = answer.pass;
    renewAt = Date.now() + (answer.passSeconds * 1000) / 2;
    return answer;
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return { ...known, confirmDevice: true };
    throw error;
  }
}

async function renew() {
  if (!(await openSession()).signedIn) throw new ApiError(401);
}

// Pictures and videos use a pass as well, so it has to stay valid while someone is looking at them.
function keepValid() {
  if (pass && document.visibilityState === 'visible' && Date.now() > renewAt) renew().catch(() => {});
}
setInterval(keepValid, 30_000);
document.addEventListener('visibilitychange', keepValid);

/** Sends a request as the device that is signed in. */
export async function request<T = unknown>(method: string, url: string, options: Options = {}): Promise<T> {
  if (!pass || Date.now() > renewAt) await renew();
  try {
    return await send<T>(method, url, options);
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) throw error;
    // For example because the server was restarted
    await renew();
    return send<T>(method, url, options);
  }
}

/** XMLHttpRequest instead of fetch, because fetch cannot report upload progress. */
export function send<T = unknown>(method: string, url: string, { json, body, onProgress }: Options = {}) {
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url);
    if (pass) xhr.setRequestHeader('authorization', `Bearer ${pass}`);
    if (json) xhr.setRequestHeader('content-type', 'application/json');
    if (body) xhr.setRequestHeader('content-type', 'application/octet-stream');
    if (onProgress) {
      // Notices connections that silently died, for example after switching from Wi-Fi to mobile data.
      let watchdog: number | undefined;
      const alive = () => {
        clearTimeout(watchdog);
        watchdog = window.setTimeout(() => xhr.abort(), 60_000);
      };
      xhr.upload.onprogress = (event) => {
        alive();
        onProgress(event.loaded);
      };
      xhr.onloadend = () => clearTimeout(watchdog);
      alive();
    }
    xhr.onload = () => {
      if (import.meta.env.PROD) checkVersion(xhr.getResponseHeader('x-app-version'));
      let data;
      try {
        data = JSON.parse(xhr.responseText);
      } catch {
        // Answered by a proxy instead of our server
      }
      if (xhr.status === 200 && data) resolve(data);
      else reject(new ApiError(xhr.status === 200 ? 502 : xhr.status, data));
    };
    xhr.onerror = xhr.onabort = () => reject(new ApiError(0));
    xhr.send(json ? JSON.stringify(json) : body);
  });
}

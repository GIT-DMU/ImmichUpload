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

interface Options {
  json?: unknown;
  body?: Blob;
  onProgress?: (sent: number) => void;
}

/** XMLHttpRequest instead of fetch, because fetch cannot report upload progress. */
export function request<T = unknown>(method: string, url: string, { json, body, onProgress }: Options = {}) {
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open(method, url);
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

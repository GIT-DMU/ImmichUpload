import { computed, reactive } from 'vue';
import { ApiError, request } from './api';
import { session, signedOut } from './session';

const PARALLEL = 3;
const MAX_ATTEMPTS = 8;
const DEFAULT_CHUNK_SIZE = 16 * 1024 * 1024;
const PERMANENT_ERRORS = ['too_large', 'unsupported', 'unreadable'];

export interface Upload {
  key: number;
  file: File;
  state: 'waiting' | 'active' | 'created' | 'duplicate' | 'failed';
  sent: number;
  error?: string;
  uploadId?: string;
  /** Known after the upload */
  photo?: { id: string; video: boolean; uploadedAt: string };
}

interface Result {
  status: 'created' | 'duplicate';
  id: string;
  video: boolean;
}

export const uploads = reactive<Upload[]>([]);
export const uploading = computed(() => uploads.some((item) => item.state === 'waiting' || item.state === 'active'));
export const canRetry = (item: Upload) => item.state === 'failed' && !PERMANENT_ERRORS.includes(item.error ?? '');

let running = 0;
let paused = false;
let lastKey = 0;

export function addFiles(files: Iterable<File>) {
  for (const file of files) uploads.push({ key: ++lastKey, file, state: 'waiting', sent: 0 });
  work();
}

export function retry(items: Upload[]) {
  for (const item of items) Object.assign(item, { state: 'waiting', sent: 0, error: undefined });
  work();
}

/** Goes on after signing in again. */
export function resume() {
  paused = false;
  work();
}

function work() {
  while (!paused && running < PARALLEL) {
    const item = uploads.find((candidate) => candidate.state === 'waiting');
    if (!item) return;
    running++;
    item.state = 'active';
    upload(item).finally(() => {
      running--;
      work();
    });
  }
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const backOnline = () =>
  navigator.onLine
    ? Promise.resolve()
    : new Promise<unknown>((resolve) => addEventListener('online', resolve, { once: true }));

async function upload(item: Upload) {
  for (let attempt = 1; ; attempt++) {
    const before = item.sent;
    try {
      const { status, id, video } = await transfer(item);
      item.photo = { id, video, uploadedAt: new Date().toISOString() };
      item.sent = item.file.size;
      item.state = status;
      return;
    } catch (error) {
      const failure = error instanceof ApiError ? error : new ApiError(400, { error: 'unreadable' });
      if (failure.status === 401) {
        paused = true;
        item.state = 'waiting';
        item.sent = 0;
        signedOut();
        return;
      }
      const restarted = failure.code === 'upload_unknown';
      if (restarted) item.uploadId = undefined;
      if (!(failure.temporary || restarted) || attempt >= MAX_ATTEMPTS) {
        item.error = failure.code;
        item.state = 'failed';
        return;
      }
      // As long as data gets through, a bad connection may interrupt as often as it likes.
      if (item.sent > before && !restarted) attempt = 1;
      await sleep(Math.min(1000 * 2 ** (attempt - 1), 30_000));
      await backOnline();
    }
  }
}

async function transfer(item: Upload): Promise<Result> {
  const { file } = item;
  let offset = 0;
  if (item.uploadId) {
    ({ offset } = await request<{ offset: number }>('GET', `/api/uploads/${item.uploadId}`));
  } else {
    const { name, size, lastModified } = file;
    const created = await request<{ id: string }>('POST', '/api/uploads', { json: { name, size, lastModified } });
    item.uploadId = created.id;
  }
  const chunkSize = session.current.chunkSize ?? DEFAULT_CHUNK_SIZE;
  while (offset < file.size) {
    const start = offset;
    const chunk = file.slice(start, start + chunkSize);
    // Fails right away if the phone no longer grants access, which would otherwise look like a network error.
    await chunk.slice(0, 1).arrayBuffer();
    ({ offset } = await request<{ offset: number }>('PUT', `/api/uploads/${item.uploadId}?offset=${start}`, {
      body: chunk,
      onProgress: (loaded) => (item.sent = start + loaded),
    }));
    item.sent = offset;
  }
  return request<Result>('POST', `/api/uploads/${item.uploadId}/finish`);
}

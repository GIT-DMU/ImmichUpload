import { reactive } from 'vue';
import { request } from './api';

interface Session {
  signedIn?: boolean;
  name?: string;
  albumName?: string;
  problem?: string;
  canView?: boolean;
  chunkSize?: number;
}

export const session = reactive({
  view: 'loading' as 'loading' | 'login' | 'main',
  current: {} as Session,
});

/** Asks the server who we are. Returns false without a connection. */
export async function loadSession(): Promise<boolean> {
  try {
    session.current = await request<Session>('GET', '/api/session');
  } catch {
    session.current = { problem: 'network' };
    session.view = 'main';
    return false;
  }
  session.view = session.current.signedIn ? 'main' : 'login';
  return true;
}

export function signedOut() {
  session.view = 'login';
}

import { reactive } from 'vue';
import { ApiError, request } from './api';

interface Session {
  signedIn?: boolean;
  /** Signed out because of a new password. The name is still known. */
  passwordChanged?: boolean;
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
  } catch (error) {
    session.current = { problem: error instanceof ApiError ? error.code : 'other' };
    session.view = 'main';
    return false;
  }
  session.view = session.current.signedIn ? 'main' : 'login';
  return true;
}

export async function signedOut() {
  session.view = 'login';
  // The sign-in page tells why.
  session.current = await request<Session>('GET', '/api/session').catch(() => ({}));
}

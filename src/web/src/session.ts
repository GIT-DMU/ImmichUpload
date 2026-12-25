import { reactive } from 'vue';
import { ApiError, openSession, type Session } from './api';

export const session = reactive({
  view: 'loading' as 'loading' | 'login' | 'main',
  current: {} as Session,
});

/** Asks the server who we are. Returns false without a connection. */
export async function loadSession(): Promise<boolean> {
  try {
    session.current = await openSession();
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
  session.current = await openSession().catch(() => ({}));
}

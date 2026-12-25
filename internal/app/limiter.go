package app

import (
	"net/netip"
	"sync"
	"time"
)

const (
	limiterWindow     = 15 * time.Minute
	attemptsPerClient = 10
	// Caps guessing from many addresses at once. Signed-in devices are not affected.
	attemptsTotal = 200
)

type attempts struct {
	count   int
	resetAt time.Time
}

// loginLimiter counts failed sign-ins per client and overall.
type loginLimiter struct {
	mutex   sync.Mutex
	clients map[string]*attempts
	total   attempts
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{clients: map[string]*attempts{}}
}

// attempt counts one sign-in. The result is how long to wait, or 0 if it may go ahead.
func (l *loginLimiter) attempt(ip string, now time.Time) time.Duration {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if !now.Before(l.total.resetAt) {
		l.total = attempts{resetAt: now.Add(limiterWindow)}
		for key, client := range l.clients {
			if !now.Before(client.resetAt) {
				delete(l.clients, key)
			}
		}
	}
	key := clientKey(ip)
	client := l.clients[key]
	if client != nil && !now.Before(client.resetAt) {
		client = nil
	}
	if client != nil && client.count >= attemptsPerClient {
		return client.resetAt.Sub(now)
	}
	if l.total.count >= attemptsTotal {
		return l.total.resetAt.Sub(now)
	}
	if client == nil {
		client = &attempts{resetAt: now.Add(limiterWindow)}
		l.clients[key] = client
	}
	client.count++
	l.total.count++
	return 0
}

// succeeded takes back the last attempt: a correct password is not a failed one.
func (l *loginLimiter) succeeded(ip string) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	delete(l.clients, clientKey(ip))
	l.total.count = max(0, l.total.count-1)
}

// clientKey treats an IPv6 /64 as one client, because one connection usually owns all of it.
func clientKey(ip string) string {
	address, err := netip.ParseAddr(ip)
	if err != nil {
		// Some proxies add the port, which is different for every connection.
		withPort, err := netip.ParseAddrPort(ip)
		if err != nil {
			return ip
		}
		address = withPort.Addr()
	}
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address.String()
	}
	prefix, _ := address.Prefix(64)
	return prefix.String()
}

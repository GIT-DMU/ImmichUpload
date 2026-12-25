package app

import (
	"log/slog"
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
	// Only the first refusal is logged, or an attacker could fill the disk.
	logged bool
}

func (a *attempts) refuse(now time.Time, message, client string) time.Duration {
	if !a.logged {
		a.logged = true
		slog.Warn(message, "client", client, "until", a.resetAt)
	}
	return a.resetAt.Sub(now)
}

// LoginLimiter counts failed sign-ins per client and overall.
type LoginLimiter struct {
	mutex   sync.Mutex
	clients map[string]*attempts
	total   attempts
}

func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{clients: map[string]*attempts{}}
}

// Attempt counts one sign-in. The result is how long to wait, or 0 if it may go ahead. Devices the
// server knows only have a limit of their own, so that an attack on the page does not lock them out.
func (l *LoginLimiter) Attempt(client string, known bool, now time.Time) time.Duration {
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
	key := clientKey(client)
	mine := l.clients[key]
	if mine != nil && !now.Before(mine.resetAt) {
		mine = nil
	}
	if mine != nil && mine.count >= attemptsPerClient {
		return mine.refuse(now, "Too many wrong passwords, sign-in is blocked for this client", key)
	}
	if !known && l.total.count >= attemptsTotal {
		return l.total.refuse(now, "Too many wrong passwords, sign-in is blocked for all new devices", key)
	}
	if mine == nil {
		mine = &attempts{resetAt: now.Add(limiterWindow)}
		l.clients[key] = mine
	}
	mine.count++
	if !known {
		l.total.count++
	}
	return 0
}

// Len returns how many clients are being watched.
func (l *LoginLimiter) Len() int {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return len(l.clients)
}

// succeeded takes back the last attempt: a correct password is not a failed one.
func (l *LoginLimiter) succeeded(client string, known bool) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	delete(l.clients, clientKey(client))
	if !known {
		l.total.count = max(0, l.total.count-1)
	}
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

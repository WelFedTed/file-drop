package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// Checking that the internet link answers before handing it out.
//
// cloudflared prints the address it has been given as soon as Cloudflare hands
// one over, and that is not the same as the address working: the name can take
// a while to exist, and on a bad day Cloudflare never publishes it at all. A QR
// code for a name that does not exist fails on the phone with a bare "server
// not found", which looks exactly like File Drop being broken. So the code only
// goes up once a request sent to that address has come back from this program.

// publicResolvers answer the check's name lookups. Asking the machine's own
// resolver too early is worse than useless: the router, and Windows, remember
// a "no such name" for several minutes, and the phone - using the same router -
// would then be told the link does not exist for minutes after it did.
var publicResolvers = []string{"1.1.1.1:53", "8.8.8.8:53", "9.9.9.9:53"}

// lookupTurn moves the first resolver asked along by one on every lookup. A
// resolver remembers a "no such name" for a minute, and the check asks within
// seconds of the address being handed out - often before it exists - so always
// starting at the same one would hold the code back for that minute after the
// address began to work.
var lookupTurn uint32

// tunnelCheckClient is the HTTP client for the check. Names are looked up by
// lookupForCheck, and the addresses found are tried IPv4 first, a few seconds
// each: a machine with an IPv6 address but no working IPv6 route would
// otherwise spend every check waiting on an address that can never answer,
// and the code would never go up - while the phones, which fall back to IPv4
// by themselves, could have used it all along.
func tunnelCheckClient() *http.Client {
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := lookupForCheck(ctx, host)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(ips, func(i, j int) bool { return ips[i].IP.To4() != nil && ips[j].IP.To4() == nil })
		d := net.Dialer{Timeout: 4 * time.Second}
		last := errors.New("no addresses for " + host)
		for _, ip := range ips {
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
	return &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       dial,
			DisableKeepAlives: true,
		},
		// The gate answers the code with a redirect; the check asks for a page
		// that has none, and a redirect from anywhere else is not this program.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// lookupForCheck asks each public resolver in turn, and the system's own only
// when none of them could be asked at all - a network that blocks outside DNS
// still gets its link, just without the protection. A "no such name" from a
// public resolver is the answer, and is not asked again of the router.
func lookupForCheck(ctx context.Context, host string) ([]net.IPAddr, error) {
	turn := int(atomic.AddUint32(&lookupTurn, 1))
	for i := range publicResolvers {
		server := publicResolvers[(turn+i)%len(publicResolvers)]
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, network, server)
			},
		}
		// Short, so the next resolver and the fallback still have time inside
		// the request's own limit.
		lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, err := r.LookupIPAddr(lookup, host)
		cancel()
		var dnsErr *net.DNSError
		switch {
		case err == nil:
			return ips, nil
		case errors.As(err, &dnsErr) && dnsErr.IsNotFound:
			// Said plainly, because Go's own message names the resolver the
			// system would have asked rather than the one that was.
			return nil, errors.New("Cloudflare has not published " + host + " yet - no such name")
		}
		tracef("could not ask %s for %s: %v", server, host, err)
	}
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// tunnelAnswers reports whether base reaches this program's internet listener.
// It fetches the tab icon, which the gate lets through to a holder of the code
// and which no Cloudflare error page could reproduce, so a page from Cloudflare
// saying the tunnel is not connected is not mistaken for the link working.
func tunnelAnswers(client *http.Client, base, token string) error {
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(base, "/")+"/favicon.png", nil)
	if err != nil {
		return err
	}
	req.AddCookie(&http.Cookie{Name: "filedrop", Value: token})
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(faviconPNG))+1))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK || !bytes.Equal(body, faviconPNG) {
		return errors.New("Cloudflare answered, but not with this program (" + resp.Status + ")")
	}
	return nil
}

// tunnelWait is how long the internet link may take to start answering before
// the operator is told that it has not - it is still waited for after that.
const tunnelWait = 45 * time.Second

// awaitTunnel checks base until it answers, or until stop says the server is on
// its way down. slow is called, once, if it has not answered within tunnelWait.
// It returns how long the wait was, and false if it was given up.
func awaitTunnel(client *http.Client, base, token string, stop func() bool, slow func(error)) (time.Duration, bool) {
	start := time.Now()
	warned := false
	for {
		if stop() {
			return time.Since(start), false
		}
		err := tunnelAnswers(client, base, token)
		if err == nil {
			return time.Since(start), true
		}
		tracef("internet link %s not answering yet: %v", base, err)
		waited := time.Since(start)
		if !warned && waited >= tunnelWait {
			warned = true
			slow(err)
		}
		pause := 3 * time.Second
		if waited >= tunnelWait {
			pause = 15 * time.Second
		}
		time.Sleep(pause)
	}
}

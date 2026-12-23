package fence

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"time"
)

// proxy is the only way out for a command: it has a network of its own with
// nothing in it. It lets through what goes to the internet, and nothing that
// goes to this computer, the local network or a private network.
type proxy struct {
	path string
	srv  *http.Server
	out  *http.Transport
}

// closed are addresses that Go does not call private, but that are not the
// internet either.
var closed = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"), // carry an address of the old kind inside
}

// internet6 is the only part of the new addresses that the internet uses.
var internet6 = netip.MustParsePrefix("2000::/3")

var errPrivate = errors.New("this address is on a private network, which the sandbox does not reach")

func public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.Is6() && !internet6.Contains(a) {
		return false
	}
	for _, p := range closed {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// near says whether an address belongs to this computer or to its network. With the
// new addresses, every computer at home has one that looks like the internet.
func near(a netip.Addr) (bool, error) {
	own, err := net.InterfaceAddrs() // each time: a computer can change its network
	if err != nil {
		return false, err
	}
	a = a.Unmap()
	for _, n := range own {
		p, err := netip.ParsePrefix(n.String())
		if err != nil {
			continue
		}
		if p.Addr().Is6() && p.Bits() > 64 {
			p = netip.PrefixFrom(p.Addr(), 64)
		}
		if p.Masked().Contains(a) {
			return true, nil
		}
	}
	return false, nil
}

// dialer checks the address that a name turned out to have, right before it
// connects, so a name cannot lead somewhere else a moment later.
var dialer = net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	if !public(a.Addr()) {
		return errPrivate
	}
	if here, err := near(a.Addr()); err != nil {
		return err
	} else if here {
		return errPrivate
	}
	return nil
}}

func newProxy(path string) (*proxy, error) {
	os.Remove(path) // left over from a crash
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("prepare the sandbox: %w", err)
	}
	p := &proxy{path: path, out: &http.Transport{DialContext: dialer.DialContext, IdleConnTimeout: time.Minute, DisableCompression: true}}
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 20 * time.Second, ErrorLog: log.New(io.Discard, "", 0)}
	go p.srv.Serve(ln)
	return p, nil
}

func (p *proxy) close() { p.srv.Close(); p.out.CloseIdleConnections() }

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodConnect {
		p.tunnel(w, r)
		return
	}
	if r.URL.Host == "" {
		http.Error(w, "this is a proxy", http.StatusBadRequest)
		return
	}
	r.RequestURI = ""
	for _, h := range []string{"Proxy-Connection", "Proxy-Authorization", "Connection", "Te", "Upgrade"} {
		r.Header.Del(h)
	}
	res, err := p.out.RoundTrip(r)
	if err != nil {
		refuse(w, err)
		return
	}
	defer res.Body.Close()
	for k, v := range res.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

func refuse(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	if errors.Is(err, errPrivate) {
		code, err = http.StatusForbidden, errPrivate
	}
	http.Error(w, "Swarm: "+err.Error(), code)
}

func (p *proxy) tunnel(w http.ResponseWriter, r *http.Request) {
	there, err := dialer.DialContext(r.Context(), "tcp", r.Host)
	if err != nil {
		refuse(w, err)
		return
	}
	defer there.Close()
	here, buf, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer here.Close()
	here.SetDeadline(time.Time{})
	if _, err := here.Write([]byte("HTTP/1.1 200 OK\r\n\r\n")); err != nil {
		return
	}
	pipe(here, buf.Reader, there)
}

// pipe carries bytes both ways until both sides are done.
func pipe(a net.Conn, fromA *bufio.Reader, b net.Conn) {
	var wg sync.WaitGroup
	carry := func(to net.Conn, from io.Reader) {
		_, err := io.Copy(to, from)
		if c, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
			c.CloseWrite()
			return
		}
		a.Close()
		b.Close()
	}
	wg.Go(func() { carry(b, fromA) })
	wg.Go(func() { carry(a, b) })
	wg.Wait()
}

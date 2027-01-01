// Package socks5 implements the loopback-only SOCKS5 front-end (RFC 1928)
// shared by the in-process tunnel engines (AmneziaWG, SSH): no-auth CONNECT
// and UDP ASSOCIATE. Every dial is delegated to a Dialer, so the tunnel
// decides how the traffic leaves the machine (a netstack TUN, an SSH
// channel, ...). Only loopback clients can reach the listener.
package socks5

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"time"
)

const (
	// DialTimeout is the dial timeout of a single outbound connection.
	DialTimeout = 15 * time.Second
	// udpIdleTimeout closes a UDP association whose client went silent.
	udpIdleTimeout = 2 * time.Minute
	udpBufSize     = 65535
)

// Dialer opens the outbound connections of the proxy. network is "tcp" or
// "udp"; target is "host:port" (a domain name is resolved by the dialer's
// side, as with `ssh -D`).
type Dialer interface {
	DialContext(ctx context.Context, network, target string) (net.Conn, error)
}

// Server is a SOCKS5 listener bound to 127.0.0.1.
type Server struct {
	dial Dialer
	ln   net.Listener
	port int
	logf func(string, ...any)
}

// Listen binds 127.0.0.1:port, starts accepting clients and returns the
// running server. logf receives the connection diagnostics (may be nil).
func Listen(port int, d Dialer, logf func(string, ...any)) (*Server, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	s := &Server{dial: d, ln: ln, logf: logf}
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.port = addr.Port
	} else {
		s.port = port
	}
	go s.serve()
	return s, nil
}

// Port returns the local TCP port the server listens on.
func (s *Server) Port() int { return s.port }

// Stop closes the listener; the accepted client connections finish on their
// own (their outbound side is closed by the tunnel engine).
func (s *Server) Stop() {
	if s.ln != nil {
		_ = s.ln.Close()
	}
}

func (s *Server) logfPrint(format string, args ...any) {
	if s.logf != nil {
		s.logf(format, args...)
	}
}

// serve accepts SOCKS5 clients until the listener is closed.
func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(c)
	}
}

// handleConn serves one SOCKS5 client connection.
func (s *Server) handleConn(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	// Greeting: VER NMETHODS METHODS...
	head := make([]byte, 2)
	if _, err := io.ReadFull(c, head); err != nil || head[0] != 5 {
		return
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}
	// No authentication (the listener is loopback-only).
	if _, err := c.Write([]byte{5, 0}); err != nil {
		return
	}
	// Request: VER CMD RSV ATYP DST.ADDR DST.PORT
	req := make([]byte, 4)
	if _, err := io.ReadFull(c, req); err != nil || req[0] != 5 {
		return
	}
	host, err := readSocksAddr(c, req[3])
	if err != nil {
		return
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(c, portBuf); err != nil {
		return
	}
	port := int(binary.BigEndian.Uint16(portBuf))
	target := net.JoinHostPort(host, strconv.Itoa(port))
	_ = c.SetDeadline(time.Time{})
	switch req[1] {
	case 1: // CONNECT
		s.socksConnect(c, target)
	case 3: // UDP ASSOCIATE
		s.socksUDP(c)
	default:
		_, _ = c.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0}) // command not supported
	}
}

// readSocksAddr reads the address part of a SOCKS5 request/reply.
func readSocksAddr(r io.Reader, atyp byte) (string, error) {
	switch atyp {
	case 1: // IPv4
		buf := make([]byte, 4)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return net.IP(buf).String(), nil
	case 3: // domain
		l := make([]byte, 1)
		if _, err := io.ReadFull(r, l); err != nil {
			return "", err
		}
		buf := make([]byte, int(l[0]))
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return string(buf), nil
	case 4: // IPv6
		buf := make([]byte, 16)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return net.IP(buf).String(), nil
	}
	return "", fmt.Errorf("неизвестный тип адреса SOCKS5: %d", atyp)
}

// socksReply writes a SOCKS5 reply with the given code and a zero address
// (the clients of this proxy — Xray — do not use the bound address except
// for UDP ASSOCIATE, which sends the real one).
func socksReply(c net.Conn, rep byte) error {
	_, err := c.Write([]byte{5, rep, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}

// socksConnect dials the target through the tunnel and pipes the bytes.
func (s *Server) socksConnect(c net.Conn, target string) {
	ctx, cancel := context.WithTimeout(context.Background(), DialTimeout)
	defer cancel()
	remote, err := s.dial.DialContext(ctx, "tcp", target)
	if err != nil {
		s.logfPrint("socks5: %s: %v", target, err)
		_ = socksReply(c, 5) // connection refused / unreachable
		return
	}
	defer remote.Close()
	if err := socksReply(c, 0); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(remote, c); closeWrite(remote) }()
	go func() { defer wg.Done(); _, _ = io.Copy(c, remote); closeWrite(c) }()
	wg.Wait()
}

// closeWrite half-closes a TCP connection so the peer sees EOF while the
// other direction keeps flowing.
func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// socksUDP serves a UDP ASSOCIATE: the client sends SOCKS5-wrapped UDP
// datagrams over a local UDP socket; each is unwrapped, sent through the
// tunnel and the answer is wrapped back. The association lives as long as
// the TCP control connection stays open.
func (s *Server) socksUDP(c net.Conn) {
	clientIP := c.RemoteAddr().(*net.TCPAddr).IP
	uc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		_ = socksReply(c, 1)
		return
	}
	defer uc.Close()
	bound := uc.LocalAddr().(*net.UDPAddr)
	reply := []byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}
	binary.BigEndian.PutUint16(reply[8:], uint16(bound.Port))
	if _, err := c.Write(reply); err != nil {
		return
	}
	// The control connection closing terminates the association.
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1)
		for {
			if _, err := c.Read(buf); err != nil {
				return
			}
		}
	}()
	go func() {
		<-done
		_ = uc.Close()
	}()
	// One tunnel UDP socket per destination, shared by the association.
	remotes := map[string]net.Conn{}
	var mu sync.Mutex
	defer func() {
		mu.Lock()
		for _, r := range remotes {
			_ = r.Close()
		}
		mu.Unlock()
	}()
	// clientAddr is learned from the first datagram (the client's UDP port
	// is not known before that); guarded by addrMu.
	var addrMu sync.Mutex
	var clientAddr *net.UDPAddr
	getRemote := func(target string) (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if r, ok := remotes[target]; ok {
			return r, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), DialTimeout)
		defer cancel()
		r, err := s.dial.DialContext(ctx, "udp", target)
		if err != nil {
			s.logfPrint("socks5: udp %s: %v", target, err)
			return nil, err
		}
		remotes[target] = r
		// Pump the answers back to the client, wrapped with the source addr.
		go func(target string, r net.Conn) {
			defer func() {
				mu.Lock()
				delete(remotes, target)
				mu.Unlock()
				_ = r.Close()
			}()
			host, portStr, _ := net.SplitHostPort(target)
			port, _ := strconv.Atoi(portStr)
			header := socksUDPHeader(host, port)
			buf := make([]byte, udpBufSize)
			for {
				_ = r.SetReadDeadline(time.Now().Add(udpIdleTimeout))
				n, err := r.Read(buf)
				if err != nil {
					return
				}
				addrMu.Lock()
				dst := clientAddr
				addrMu.Unlock()
				if dst == nil {
					continue
				}
				packet := append(append([]byte{}, header...), buf[:n]...)
				if _, err := uc.WriteToUDP(packet, dst); err != nil {
					return
				}
			}
		}(target, r)
		return r, nil
	}
	buf := make([]byte, udpBufSize)
	for {
		_ = uc.SetReadDeadline(time.Now().Add(udpIdleTimeout))
		n, from, err := uc.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if !from.IP.Equal(clientIP) {
			continue // only the control-connection client may use the relay
		}
		addrMu.Lock()
		clientAddr = from
		addrMu.Unlock()
		// Datagram: RSV(2) FRAG(1) ATYP(1) DST.ADDR DST.PORT DATA...
		if n < 4 || buf[2] != 0 {
			continue // fragmentation is not supported
		}
		host, off, err := parseSocksUDPAddr(buf[3:n])
		if err != nil || off+2 > n {
			continue
		}
		port := int(binary.BigEndian.Uint16(buf[3+off : 3+off+2]))
		data := buf[3+off+2 : n]
		target := net.JoinHostPort(host, strconv.Itoa(port))
		r, err := getRemote(target)
		if err != nil {
			continue
		}
		_ = r.SetWriteDeadline(time.Now().Add(DialTimeout))
		_, _ = r.Write(data)
	}
}

// parseSocksUDPAddr parses the ATYP+address part of a SOCKS5 UDP header and
// returns the host and the number of bytes consumed (including the ATYP).
func parseSocksUDPAddr(b []byte) (string, int, error) {
	if len(b) < 1 {
		return "", 0, fmt.Errorf("пустой адрес")
	}
	switch b[0] {
	case 1:
		if len(b) < 5 {
			return "", 0, fmt.Errorf("короткий IPv4-адрес")
		}
		return net.IP(b[1:5]).String(), 5, nil
	case 3:
		if len(b) < 2 || len(b) < 2+int(b[1]) {
			return "", 0, fmt.Errorf("короткое доменное имя")
		}
		return string(b[2 : 2+int(b[1])]), 2 + int(b[1]), nil
	case 4:
		if len(b) < 17 {
			return "", 0, fmt.Errorf("короткий IPv6-адрес")
		}
		return net.IP(b[1:17]).String(), 17, nil
	}
	return "", 0, fmt.Errorf("неизвестный тип адреса: %d", b[0])
}

// socksUDPHeader renders the RSV/FRAG/ATYP/addr/port prefix of a SOCKS5 UDP
// datagram for the given source host/port.
func socksUDPHeader(host string, port int) []byte {
	header := []byte{0, 0, 0}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			header = append(header, 1)
			header = append(header, v4...)
		} else {
			header = append(header, 4)
			header = append(header, ip.To16()...)
		}
	} else {
		header = append(header, 3, byte(len(host)))
		header = append(header, host...)
	}
	portBuf := make([]byte, 2)
	binary.BigEndian.PutUint16(portBuf, uint16(port))
	return append(header, portBuf...)
}

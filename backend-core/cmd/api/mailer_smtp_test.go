package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSMTPHost is the name the tests give the mailer. It is not loopback,
// so PlainAuth demands TLS; the mailer dials the fake server through
// dialAddr while TLS verification and PlainAuth still see this name.
const fakeSMTPHost = "mail.remedylog.test"

const (
	fakeSMTPUser = "relay-user"
	fakeSMTPPass = "s3cret-relay-pass"
)

// testCert is a self-signed certificate for fakeSMTPHost and 127.0.0.1.
type testCert struct {
	tls  tls.Certificate
	pool *x509.CertPool
}

func newTestCert(t *testing.T) testCert {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: fakeSMTPHost},
		DNSNames:              []string{fakeSMTPHost, "localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return testCert{tls: tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool: pool}
}

// fakeSMTPOptions selects what the fake server offers.
type fakeSMTPOptions struct {
	cert        *testCert
	implicitTLS bool // TLS from the first byte
	startTLS    bool // advertise STARTTLS (needs cert)
	auth        bool // advertise AUTH PLAIN
	// authEcho, when set, is the reply code to AUTH; the reply text echoes
	// the AUTH PLAIN argument and the decoded password.
	authEcho string
	silent   bool // accept and never write anything (after the TLS handshake with implicitTLS)
}

// fakeSMTPSession is what the server saw on one connection.
type fakeSMTPSession struct {
	commands  []string // verbs in order, e.g. EHLO, STARTTLS, AUTH
	authUser  string
	authPass  string
	authOnTLS bool
	mailOnTLS bool
	mailFrom  string
	rcptTo    []string
	data      string
	delivered bool
	// bytesAfterHandshake is what a silent implicit-TLS session read from
	// the TCP connection after the handshake until the client closed it,
	// for example a TLS close_notify alert.
	bytesAfterHandshake int
}

type fakeSMTPServer struct {
	addr     string
	opts     fakeSMTPOptions
	ln       net.Listener
	mu       sync.Mutex
	sessions []*fakeSMTPSession
	closed   chan struct{} // closed when the client closes a connection
	once     sync.Once
	ready    chan struct{} // closed when a silent session starts waiting
	readyOne sync.Once
	wg       sync.WaitGroup
}

func startFakeSMTP(t *testing.T, opts fakeSMTPOptions) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTPServer{addr: ln.Addr().String(), opts: opts, ln: ln, closed: make(chan struct{}), ready: make(chan struct{})}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				s.serve(conn)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		s.wg.Wait()
	})
	return s
}

func (s *fakeSMTPServer) serverTLS() *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{s.opts.cert.tls}, MinVersion: tls.VersionTLS12}
}

// last returns a copy of the latest session, or an empty one when the
// client never connected.
func (s *fakeSMTPServer) last() fakeSMTPSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) == 0 {
		return fakeSMTPSession{}
	}
	sess := *s.sessions[len(s.sessions)-1]
	sess.commands = append([]string(nil), sess.commands...)
	sess.rcptTo = append([]string(nil), sess.rcptTo...)
	return sess
}

func (s *fakeSMTPServer) serve(conn net.Conn) {
	sess := &fakeSMTPSession{}
	s.mu.Lock()
	s.sessions = append(s.sessions, sess)
	s.mu.Unlock()
	defer func() {
		_ = conn.Close()
		s.once.Do(func() { close(s.closed) })
	}()
	// Unblock a silent session when the test ends.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-stop:
		case <-time.After(10 * time.Second):
			_ = conn.Close()
		}
	}()

	if s.opts.silent {
		if s.opts.implicitTLS {
			if err := tls.Server(conn, s.serverTLS()).Handshake(); err != nil {
				return
			}
		}
		s.readyOne.Do(func() { close(s.ready) })
		// Wait until the client closes; a read returns EOF then. Bytes
		// read before that are counted (raw TCP, below TLS).
		n, _ := io.Copy(io.Discard, conn)
		s.mu.Lock()
		sess.bytesAfterHandshake = int(n)
		s.mu.Unlock()
		return
	}
	isTLS := false
	if s.opts.implicitTLS {
		conn = tls.Server(conn, s.serverTLS())
		isTLS = true
	}
	r := bufio.NewReader(conn)
	write := func(line string) bool {
		_, err := conn.Write([]byte(line + "\r\n"))
		return err == nil
	}
	if !write("220 " + fakeSMTPHost + " ESMTP fake") {
		return
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		s.mu.Lock()
		sess.commands = append(sess.commands, verb)
		s.mu.Unlock()
		switch verb {
		case "EHLO", "HELO":
			ext := []string{fakeSMTPHost}
			if s.opts.startTLS && !isTLS {
				ext = append(ext, "STARTTLS")
			}
			if s.opts.auth {
				ext = append(ext, "AUTH PLAIN")
			}
			for i, e := range ext {
				sep := "-"
				if i == len(ext)-1 {
					sep = " "
				}
				write("250" + sep + e)
			}
		case "STARTTLS":
			if !s.opts.startTLS || isTLS {
				write("502 not supported")
				continue
			}
			write("220 go ahead")
			tlsConn := tls.Server(conn, s.serverTLS())
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			r = bufio.NewReader(conn)
			isTLS = true
		case "AUTH":
			parts := strings.Fields(line)
			if !s.opts.auth || len(parts) < 3 || strings.ToUpper(parts[1]) != "PLAIN" {
				write("504 unsupported")
				continue
			}
			if s.opts.authEcho != "" {
				raw, _ := base64.StdEncoding.DecodeString(parts[2])
				write(s.opts.authEcho + " rejected " + parts[2] + " " + strings.ReplaceAll(string(raw), "\x00", " "))
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(parts[2])
			if err != nil {
				write("501 bad base64")
				continue
			}
			fields := strings.Split(string(raw), "\x00")
			if len(fields) != 3 {
				write("501 bad plain")
				continue
			}
			s.mu.Lock()
			sess.authUser, sess.authPass, sess.authOnTLS = fields[1], fields[2], isTLS
			s.mu.Unlock()
			if fields[1] != fakeSMTPUser || fields[2] != fakeSMTPPass {
				write("535 authentication failed")
				continue
			}
			write("235 ok")
		case "MAIL":
			s.mu.Lock()
			sess.mailFrom, sess.mailOnTLS = line, isTLS
			s.mu.Unlock()
			write("250 ok")
		case "RCPT":
			s.mu.Lock()
			sess.rcptTo = append(sess.rcptTo, line)
			s.mu.Unlock()
			write("250 ok")
		case "DATA":
			write("354 end with .")
			var b strings.Builder
			for {
				dl, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dl == ".\r\n" {
					break
				}
				b.WriteString(dl)
			}
			s.mu.Lock()
			sess.data, sess.delivered = b.String(), true
			s.mu.Unlock()
			write("250 queued")
		case "QUIT":
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

func fakeMailer(t *testing.T, srv *fakeSMTPServer, env map[string]string) *smtpMailer {
	t.Helper()
	full := map[string]string{"SMTP_HOST": fakeSMTPHost, "SMTP_PORT": "2525", "SMTP_FROM": "noreply@remedylog.local"}
	for k, v := range env {
		full[k] = v
	}
	cfg, enabled, err := smtpConfigFromEnv(func(k string) string { return full[k] })
	if err != nil || !enabled {
		t.Fatalf("smtpConfigFromEnv: enabled=%v err=%v", enabled, err)
	}
	m := newSMTPMailerFromConfig(cfg)
	m.dialAddr = srv.addr
	if srv.opts.cert != nil {
		m.rootCAs = srv.opts.cert.pool
	}
	return m
}

func sendTestNotice(m *smtpMailer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.SendTicketNotice(ctx, "tech@example.com", "Ticket assigned to you", "body")
}

func hasCommand(sess fakeSMTPSession, verb string) bool {
	for _, c := range sess.commands {
		if c == verb {
			return true
		}
	}
	return false
}

var withCreds = map[string]string{"SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass}

func TestSMTPStartTLSRequiredAuthenticatesOverTLS(t *testing.T) {
	cert := newTestCert(t)
	srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true, auth: true})
	m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "starttls", "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass})

	if err := sendTestNotice(m); err != nil {
		t.Fatalf("send: %v", err)
	}
	sess := srv.last()
	if !sess.delivered || !sess.mailOnTLS {
		t.Fatalf("delivered=%v mailOnTLS=%v commands=%v", sess.delivered, sess.mailOnTLS, sess.commands)
	}
	if sess.authUser != fakeSMTPUser || sess.authPass != fakeSMTPPass || !sess.authOnTLS {
		t.Fatalf("auth user=%q onTLS=%v", sess.authUser, sess.authOnTLS)
	}
	if len(sess.rcptTo) != 1 || !strings.Contains(sess.rcptTo[0], "tech@example.com") {
		t.Fatalf("rcpt = %v", sess.rcptTo)
	}
}

func TestSMTPStartTLSRequiredFailsWhenNotOffered(t *testing.T) {
	srv := startFakeSMTP(t, fakeSMTPOptions{auth: true})
	m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "starttls"})

	err := sendTestNotice(m)
	if err == nil {
		t.Fatal("send succeeded without STARTTLS")
	}
	if sess := srv.last(); hasCommand(sess, "MAIL") || sess.delivered {
		t.Fatalf("mail went out in plain text: %v", sess.commands)
	}
}

func TestSMTPImplicitTLS(t *testing.T) {
	cert := newTestCert(t)
	srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, implicitTLS: true, auth: true})
	m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "tls", "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass})

	if err := sendTestNotice(m); err != nil {
		t.Fatalf("send: %v", err)
	}
	sess := srv.last()
	if !sess.delivered || !sess.mailOnTLS || !sess.authOnTLS || hasCommand(sess, "STARTTLS") {
		t.Fatalf("delivered=%v mailOnTLS=%v authOnTLS=%v commands=%v", sess.delivered, sess.mailOnTLS, sess.authOnTLS, sess.commands)
	}
}

func TestSMTPNoneSkipsOfferedStartTLS(t *testing.T) {
	cert := newTestCert(t)
	srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true})
	m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "none"})

	if err := sendTestNotice(m); err != nil {
		t.Fatalf("send: %v", err)
	}
	sess := srv.last()
	if !sess.delivered || sess.mailOnTLS || hasCommand(sess, "STARTTLS") {
		t.Fatalf("delivered=%v mailOnTLS=%v commands=%v", sess.delivered, sess.mailOnTLS, sess.commands)
	}
}

func TestSMTPUnsetTLSKeepsOpportunisticBehaviour(t *testing.T) {
	t.Run("upgrades when offered", func(t *testing.T) {
		cert := newTestCert(t)
		srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true})
		m := fakeMailer(t, srv, nil)
		if err := sendTestNotice(m); err != nil {
			t.Fatalf("send: %v", err)
		}
		if sess := srv.last(); !sess.delivered || !sess.mailOnTLS {
			t.Fatalf("delivered=%v mailOnTLS=%v", sess.delivered, sess.mailOnTLS)
		}
	})
	t.Run("plain when not offered (Mailpit)", func(t *testing.T) {
		srv := startFakeSMTP(t, fakeSMTPOptions{})
		m := fakeMailer(t, srv, nil)
		if err := sendTestNotice(m); err != nil {
			t.Fatalf("send: %v", err)
		}
		if sess := srv.last(); !sess.delivered || sess.mailOnTLS {
			t.Fatalf("delivered=%v mailOnTLS=%v", sess.delivered, sess.mailOnTLS)
		}
	})
	t.Run("credentials are not sent in plain text to a remote host", func(t *testing.T) {
		srv := startFakeSMTP(t, fakeSMTPOptions{auth: true})
		m := fakeMailer(t, srv, withCreds)
		err := sendTestNotice(m)
		if err == nil {
			t.Fatal("send succeeded with credentials over plain text")
		}
		if strings.Contains(err.Error(), fakeSMTPPass) {
			t.Fatalf("error leaks the password: %v", err)
		}
		if sess := srv.last(); hasCommand(sess, "AUTH") || sess.authPass != "" || sess.delivered {
			t.Fatalf("credentials or mail sent: %v", sess.commands)
		}
	})
}

func TestSMTPVerifiesServerCertificate(t *testing.T) {
	cert := newTestCert(t)
	other := newTestCert(t)
	for _, mode := range []string{"starttls", "tls", ""} {
		t.Run("mode="+mode, func(t *testing.T) {
			srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true, implicitTLS: mode == "tls", auth: true})
			m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": mode, "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass})
			m.rootCAs = other.pool // the server's cert is not trusted

			err := sendTestNotice(m)
			var unknownAuthority x509.UnknownAuthorityError
			if !errors.As(err, &unknownAuthority) {
				t.Fatalf("err = %v, want x509.UnknownAuthorityError", err)
			}
			if sess := srv.last(); sess.authPass != "" || sess.delivered {
				t.Fatalf("credentials or mail sent to an untrusted server: %v", sess.commands)
			}
		})
	}
}

func TestSMTPAuthFailureDoesNotLeakPassword(t *testing.T) {
	cert := newTestCert(t)
	srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true, auth: true})
	m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "starttls", "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": "wrong-" + fakeSMTPPass})

	err := sendTestNotice(m)
	if err == nil {
		t.Fatal("send succeeded with a wrong password")
	}
	if strings.Contains(err.Error(), fakeSMTPPass) {
		t.Fatalf("error leaks the password: %v", err)
	}
	if srv.last().delivered {
		t.Fatal("mail delivered after failed AUTH")
	}
}

// TestSMTPAuthErrorDropsServerText: a server that echoes the credentials in
// its AUTH reply does not get them into the error; only the reply code is
// kept.
func TestSMTPAuthErrorDropsServerText(t *testing.T) {
	plain := base64.StdEncoding.EncodeToString([]byte("\x00" + fakeSMTPUser + "\x00" + fakeSMTPPass))
	for _, code := range []string{"535", "501"} {
		t.Run(code, func(t *testing.T) {
			cert := newTestCert(t)
			srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true, auth: true, authEcho: code})
			m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "starttls", "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass})

			err := sendTestNotice(m)
			if err == nil {
				t.Fatal("send succeeded after a failed AUTH")
			}
			if msg := err.Error(); strings.Contains(msg, fakeSMTPPass) || strings.Contains(msg, plain) {
				t.Fatalf("error leaks the credentials: %v", msg)
			}
			if want := "smtp auth: " + code; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
		})
	}

	// A broken relay answering AUTH with a line that has no 3-digit code
	// makes net/textproto return a ProtocolError carrying the whole line.
	t.Run("malformed reply", func(t *testing.T) {
		cert := newTestCert(t)
		srv := startFakeSMTP(t, fakeSMTPOptions{cert: &cert, startTLS: true, auth: true, authEcho: "ERR"})
		m := fakeMailer(t, srv, map[string]string{"SMTP_TLS": "starttls", "SMTP_USERNAME": fakeSMTPUser, "SMTP_PASSWORD": fakeSMTPPass})

		err := sendTestNotice(m)
		if err == nil {
			t.Fatal("send succeeded after a malformed AUTH reply")
		}
		msg := err.Error()
		for _, secret := range []string{fakeSMTPPass, plain, fakeSMTPUser} {
			if strings.Contains(msg, secret) {
				t.Fatalf("error leaks %q: %v", secret, msg)
			}
		}
		if want := "smtp auth: protocol error"; msg != want {
			t.Errorf("err = %q, want %q", msg, want)
		}
	})
}

// waitClosed reports whether the server saw the client close the
// connection within d.
func waitClosed(srv *fakeSMTPServer, d time.Duration) bool {
	select {
	case <-srv.closed:
		return true
	case <-time.After(d):
		return false
	}
}

func TestSMTPSendHonoursContextDeadline(t *testing.T) {
	srv := startFakeSMTP(t, fakeSMTPOptions{silent: true})
	m := newSMTPMailerFromConfig(smtpConfig{host: "127.0.0.1", port: "0", from: "noreply@remedylog.local"})
	m.dialAddr = srv.addr

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := m.SendTicketNotice(ctx, "tech@example.com", "s", "b")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("send returned after %v", elapsed)
	}
	if !waitClosed(srv, 2*time.Second) {
		t.Fatal("connection still open after send returned")
	}
}

// TestSMTPSendHonoursContextCancel: cancelling the caller's context (no
// deadline, so the connection deadline cannot end the session) closes the
// connection at once, send returns context.Canceled, and the cancel
// callback has finished by the time send returns.
//
// The fake server reports ready once it has accepted (plain) or finished
// the handshake (implicit TLS), which can be before DialContext returns on
// the client. A cancel in that window ends the dial itself: session returns
// before it registers the callback, so there is nothing to wait for. Such
// an attempt is retried; one where the callback ran is checked.
func TestSMTPSendHonoursContextCancel(t *testing.T) {
	for _, mode := range []string{"plain", "implicit tls"} {
		t.Run(mode, func(t *testing.T) {
			const attempts = 20
			for i := range attempts {
				if smtpCancelAttempt(t, mode) {
					return
				}
				if i == attempts-1 {
					t.Fatalf("the cancel callback never ran in %d attempts; every cancel ended the dial", attempts)
				}
			}
		})
	}
}

// smtpCancelAttempt runs one cancelled send and reports whether the cancel
// callback ran. It fails the test when send returned before a started
// callback finished.
func smtpCancelAttempt(t *testing.T, mode string) bool {
	t.Helper()
	opts := fakeSMTPOptions{silent: true}
	cfg := smtpConfig{host: "127.0.0.1", port: "0", from: "noreply@remedylog.local"}
	var cert testCert
	if mode == "implicit tls" {
		cert = newTestCert(t)
		opts.cert, opts.implicitTLS = &cert, true
		cfg.host, cfg.tlsMode = fakeSMTPHost, smtpTLSImplicit
	}
	srv := startFakeSMTP(t, opts)
	m := newSMTPMailerFromConfig(cfg)
	m.dialAddr = srv.addr
	if opts.cert != nil {
		m.rootCAs = cert.pool
	}
	// Without the cancel callback the session would end only at
	// this timeout.
	m.timeout = 5 * time.Second
	var callbackStarted, callbackDone atomic.Bool
	m.afterCancelClose = func() {
		callbackStarted.Store(true)
		time.Sleep(200 * time.Millisecond)
		callbackDone.Store(true)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-srv.ready:
			cancel()
		case <-time.After(5 * time.Second):
		}
	}()
	start := time.Now()
	err := m.SendTicketNotice(ctx, "tech@example.com", "s", "b")
	elapsed := time.Since(start)
	doneAtReturn := callbackDone.Load()
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("send returned after %v", elapsed)
	}
	// A callback registered before the cancel starts right after it; a
	// send that did not wait for it returns before it has started.
	time.Sleep(50 * time.Millisecond)
	if !callbackStarted.Load() {
		return false
	}
	if !doneAtReturn {
		t.Fatal("send returned while the cancel callback was still running")
	}
	if !waitClosed(srv, 2*time.Second) {
		t.Fatal("connection still open after send returned")
	}
	if n := srv.last().bytesAfterHandshake; n != 0 {
		t.Errorf("client wrote %d bytes after the handshake (TLS close_notify); cancel must close the TCP connection directly", n)
	}
	return true
}

func TestSMTPSendHasDefaultTimeout(t *testing.T) {
	srv := startFakeSMTP(t, fakeSMTPOptions{silent: true})
	m := newSMTPMailerFromConfig(smtpConfig{host: "127.0.0.1", port: "0", from: "noreply@remedylog.local"})
	m.dialAddr = srv.addr
	m.timeout = 200 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- m.SendTicketNotice(context.Background(), "tech@example.com", "s", "b") }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want context.DeadlineExceeded", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("send without a ctx deadline did not time out")
	}
	if !waitClosed(srv, 2*time.Second) {
		t.Fatal("connection still open after send returned")
	}
}

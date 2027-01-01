package email

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
)

func TestVerifiedSMTP(t *testing.T) {
	certServer := httptest.NewTLSServer(nil)
	certServer.Close()
	pool := x509.NewCertPool()
	pool.AddCert(certServer.Certificate())
	for _, tc := range []struct {
		name, ack, class, stage string
		code                    int
	}{
		{"slow", "250 accepted", "", "", 0},
		{"temporary", "451 secret@example.invalid", "temporary", "确认接收", 451},
		{"permanent", "550 secret@example.invalid", "permanent", "确认接收", 550},
		{"lost", "", "unknown", "确认接收", 0},
		{"timeout", "", "temporary", "服务器问候", 0},
		{"total", "", "temporary", "服务器问候", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			defer ln.Close()
			seen := make(chan string, 1)
			go func() {
				c, e := ln.Accept()
				if e != nil {
					return
				}
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				conn := tls.Server(c, &tls.Config{Certificates: certServer.TLS.Certificates, MinVersion: tls.VersionTLS12})
				if conn.Handshake() != nil {
					return
				}
				if tc.name == "timeout" || tc.name == "total" {
					_, _ = conn.Read(make([]byte, 1))
					return
				}
				reader := textproto.NewReader(bufio.NewReader(conn))
				fmt.Fprint(conn, "220 hello\r\n")
				for {
					line, e := reader.ReadLine()
					if e != nil {
						return
					}
					if tc.name == "slow" {
						time.Sleep(100 * time.Millisecond)
					}
					switch strings.Fields(line)[0] {
					case "EHLO":
						fmt.Fprint(conn, "250-hello\r\n250 AUTH PLAIN\r\n")
					case "AUTH":
						fmt.Fprint(conn, "235 ok\r\n")
					case "DATA":
						fmt.Fprint(conn, "354 go\r\n")
						b, err := reader.ReadDotBytes()
						if err != nil {
							return
						}
						seen <- string(b)
						if tc.ack != "" {
							fmt.Fprint(conn, tc.ack+"\r\n")
						}
						return // QUIT failure after 250 is still success
					default:
						fmt.Fprint(conn, "250 ok\r\n")
					}
				}
			}()
			cfg := config.EmailSMTPConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Username: "user", Password: "password", UseTLS: true, Timeout: 350 * time.Millisecond}
			p, e := NewVerifiedSMTPProvider(config.EmailConfig{SMTP: cfg}, "127.0.0.1")
			if e != nil {
				t.Fatal(e)
			}
			p.roots = pool
			ctx := t.Context()
			if tc.name == "total" {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, 150*time.Millisecond)
				defer stop()
			}
			id := strings.Repeat("a", 32)
			e = p.Send(ctx, Message{ID: id, From: "from@example.invalid", To: "to@example.invalid", Subject: "test", Text: "ok"})
			var f *SMTPFailure
			if tc.class == "" {
				if e != nil {
					t.Fatal(e)
				}
			} else if !errors.As(e, &f) || f.Class != tc.class || f.Code != tc.code || f.Stage != tc.stage || strings.Contains(e.Error(), "secret") {
				t.Fatal(e)
			}
			if tc.stage != "服务器问候" {
				select {
				case msg := <-seen:
					if !strings.Contains(msg, "Message-ID: <"+id+"@seven.local>") {
						t.Fatal("missing message id")
					}
				default:
					t.Fatal("missing body")
				}
			}
		})
	}
}

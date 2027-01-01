package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"time"
)

// Never propagate untrusted server replies (they can echo addresses or AUTH data).
type SMTPFailure struct {
	Slowest              string
	SlowMS               int64
	Stage, Reason, Class string
	Code                 int
}

func (f *SMTPFailure) Error() string { return f.Stage + " · " + f.Reason }
func smtpFailure(stage string, err error) *SMTPFailure {
	f := &SMTPFailure{Stage: stage, Class: "temporary", Reason: "连接中断"}
	var reply *textproto.Error
	var cert *tls.CertificateVerificationError
	var network net.Error
	switch {
	case errors.As(err, &reply):
		f.Code = reply.Code
		if f.Code >= 400 && f.Code < 500 {
			f.Reason = "服务器暂时拒收"
		} else {
			f.Class = "permanent"
			f.Reason = "服务器拒绝请求"
			if f.Code == 535 {
				f.Reason = "身份认证失败"
			}
		}
	case stage == "确认接收":
		f.Class = "unknown"
		f.Reason = "正文已提交，未收到最终回执"
	case errors.As(err, &cert):
		f.Class = "permanent"
		f.Reason = "TLS 证书校验失败"
	case errors.As(err, &network) && network.Timeout():
		f.Reason = "等待超时"
	case errors.Is(err, context.Canceled):
		f.Reason = "请求取消"
	}
	return f
}

func (p *SMTPProvider) sendVerified(ctx context.Context, m Message) (err error) {
	cfg := p.cfg.SMTP
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	stage := "连接"
	since := time.Now()
	slowest := ""
	var longest time.Duration
	record := func() {
		if elapsed := time.Since(since); elapsed > longest {
			longest = elapsed
			slowest = stage
		}
		since = time.Now()
	}
	defer func() {
		if err != nil {
			var f *SMTPFailure
			if !errors.As(err, &f) {
				f = smtpFailure(stage, err)
				err = f
			}
			record()
			f.Slowest = slowest
			f.SlowMS = longest.Milliseconds()
		}
	}()
	dialer := net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port)))
	if err != nil {
		return err
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	// Renew the I/O budget per exchange, never beyond the overall request deadline.
	step := func(name string) error {
		record()
		stage = name
		if e := ctx.Err(); e != nil {
			return e
		}
		until := time.Now().Add(timeout)
		if limit, ok := ctx.Deadline(); ok && limit.Before(until) {
			until = limit
		}
		return raw.SetDeadline(until)
	}
	secure := &tls.Config{ServerName: p.serverName, MinVersion: tls.VersionTLS12, RootCAs: p.roots}
	conn := raw
	if cfg.UseTLS {
		if err = step("TLS 握手"); err != nil {
			return err
		}
		c := tls.Client(raw, secure)
		if err = c.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = c
	}
	if err = step("服务器问候"); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, p.serverName)
	if err != nil {
		return err
	}
	if err = step("协商扩展"); err != nil {
		return err
	}
	if err = c.Hello("localhost"); err != nil {
		return err
	}
	if cfg.StartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &SMTPFailure{Stage: stage, Class: "permanent", Reason: "服务器未提供 STARTTLS"}
		}
		if err = step("STARTTLS 握手"); err != nil {
			return err
		}
		if err = c.StartTLS(secure); err != nil {
			return err
		}
	}
	if cfg.Username != "" {
		if err = step("身份认证"); err != nil {
			return err
		}
		if err = c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, p.serverName)); err != nil {
			return err
		}
	}
	if err = step("发件人"); err != nil {
		return err
	}
	if err = c.Mail(extractAddress(choose(m.From, p.cfg.DefaultFrom))); err != nil {
		return err
	}
	if err = step("收件人"); err != nil {
		return err
	}
	if err = c.Rcpt(m.To); err != nil {
		return err
	}
	if err = step("请求发送正文"); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if err = step("发送正文"); err != nil {
		return err
	}
	if _, err = w.Write([]byte(verifiedMIME(m))); err != nil {
		return err
	}
	// Close emits the terminating dot. From here, only an explicit negative
	// reply proves non-acceptance. A failed QUIT cannot undo a successful DATA.
	if err = step("确认接收"); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	_ = raw.SetDeadline(time.Now().Add(time.Second))
	_ = c.Quit()
	return nil
}

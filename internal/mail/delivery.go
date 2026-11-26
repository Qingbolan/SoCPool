package mail

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/Qingbolan/SoCPool/internal/config"
	"net"
	"net/smtp"
	"os"
	"strings"
	"time"
)

type Delivery struct{ cfg *config.Config }

func New(c *config.Config) *Delivery { return &Delivery{c} }

// Send returns uncertain only once DATA may have reached the relay. Such deliveries are never automatically retried.
func (d *Delivery) Send(ctx context.Context, to, subject, id, body string) (uncertain bool, err error) {
	for _, v := range []string{to, subject, id, d.cfg.SMTP.From} {
		if strings.ContainsAny(v, "\r\n") {
			return false, fmt.Errorf("invalid mail header")
		}
	}
	host, _, e := net.SplitHostPort(d.cfg.SMTP.Addr)
	if e != nil {
		return false, e
	}
	conn, e := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", d.cfg.SMTP.Addr)
	if e != nil {
		return false, e
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return false, e
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if e = c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); e != nil {
			return false, e
		}
	} else if d.cfg.Profile != "mock" {
		return false, fmt.Errorf("SMTP TLS required")
	}
	if d.cfg.SMTP.Username != "" {
		if e = c.Auth(smtp.PlainAuth("", d.cfg.SMTP.Username, os.Getenv(d.cfg.SMTP.PasswordEnv), host)); e != nil {
			return false, e
		}
	}
	if e = c.Mail(d.cfg.SMTP.From); e != nil {
		return false, e
	}
	if e = c.Rcpt(to); e != nil {
		return false, e
	}
	w, e := c.Data()
	if e != nil {
		return false, e
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMessage-ID: <%s>\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", d.cfg.SMTP.From, to, subject, id, time.Now().Format(time.RFC1123Z), body)
	if _, e = w.Write([]byte(msg)); e != nil {
		return true, e
	}
	if e = w.Close(); e != nil {
		return true, e
	}
	_ = c.Quit()
	return false, nil
}

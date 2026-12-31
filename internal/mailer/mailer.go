package mailer

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"time"

	"bsip-backend/internal/config"
)

// Mailer sends transactional emails (2FA OTP, password reset, BSU activation).
type Mailer interface {
	SendHTML(to, subject, htmlBody string) error
}

// NewFromConfig returns an SMTP mailer when SMTP_HOST is configured,
// otherwise a LogMailer so local dev/tests work without SMTP credentials.
func NewFromConfig(cfg *config.Config) Mailer {
	if strings.TrimSpace(cfg.SMTPHost) == "" {
		slog.Warn("SMTP_HOST is empty: using dev LogMailer (emails will NOT be delivered)")
		return &LogMailer{}
	}
	return &SMTPMailer{cfg: cfg}
}

type SMTPMailer struct {
	cfg *config.Config
}

// loginAuth implements SMTP AUTH LOGIN for servers that do not advertise PLAIN.
type loginAuth struct{ username, password string }

func (a *loginAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "LOGIN", []byte{}, nil
}
func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	prompt := strings.ToLower(strings.TrimSpace(string(fromServer)))
	if strings.Contains(prompt, "username") {
		return []byte(a.username), nil
	}
	if strings.Contains(prompt, "password") {
		return []byte(a.password), nil
	}
	return nil, nil
}

func (s *SMTPMailer) SendHTML(to, subject, htmlBody string) error {
	host := strings.TrimSpace(s.cfg.SMTPHost)
	port := strings.TrimSpace(s.cfg.SMTPPort)
	if port == "" {
		port = "587"
	}
	fromAddr := strings.TrimSpace(s.cfg.EmailFrom)
	if fromAddr == "" {
		if strings.Contains(s.cfg.SMTPUser, "@") {
			fromAddr = s.cfg.SMTPUser
		} else {
			fromAddr = "noreply@bsi-patriot.id"
		}
	}
	fromName := strings.TrimSpace(s.cfg.EmailFromName)
	if fromName == "" {
		fromName = "BSIP ETOS"
	}

	addr := net.JoinHostPort(host, port)
	msg := fmt.Sprintf(
		"From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=\"UTF-8\"\r\n\r\n%s",
		fromName, fromAddr, to, subject, htmlBody,
	)

	if err := s.send(addr, host, port, fromAddr, to, []byte(msg)); err != nil {
		slog.Error("smtp send failed", "host", host, "port", port, "from", fromAddr, "to", to, "subject", subject, "error", err)
		return err
	}
	slog.Info("smtp email sent", "host", host, "port", port, "to", to, "subject", subject)
	return nil
}

func (s *SMTPMailer) send(addr, host, port, from, to string, msg []byte) error {
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	useImplicitSSL := strings.EqualFold(s.cfg.SMTPCrypto, "ssl") || port == "465"

	var client *smtp.Client
	if useImplicitSSL {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
		if err != nil {
			return fmt.Errorf("tls dial %s: %w", addr, err)
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("smtp client: %w", err)
		}
	} else {
		conn, err := net.DialTimeout("tcp", addr, 10*time.Second)
		if err != nil {
			return fmt.Errorf("tcp dial %s: %w", addr, err)
		}
		client, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("smtp client: %w", err)
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				_ = client.Close()
				return fmt.Errorf("starttls: %w", err)
			}
		}
	}
	defer client.Close()

	if s.cfg.SMTPUser != "" {
		if ok, mech := client.Extension("AUTH"); ok {
			var auth smtp.Auth
			if strings.Contains(strings.ToUpper(mech), "PLAIN") {
				auth = smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, host)
			} else {
				auth = &loginAuth{username: s.cfg.SMTPUser, password: s.cfg.SMTPPass}
			}
			if err := client.Auth(auth); err != nil {
				return fmt.Errorf("smtp auth: %w", err)
			}
		}
	}

	if err := client.Mail(from); err != nil {
		return fmt.Errorf("mail from: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("rcpt to: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("data: %w", err)
	}
	if _, err := w.Write(msg); err != nil {
		return fmt.Errorf("write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("close data: %w", err)
	}
	return client.Quit()
}

type LogMailer struct{}

func (l *LogMailer) SendHTML(to, subject, htmlBody string) error {
	slog.Info("dev mailer dispatch (SMTP_HOST empty)", "to", to, "subject", subject, "body_len", len(htmlBody))
	return nil
}

// SentMessage records messages for deterministic automated testing.
type SentMessage struct {
	To      string
	Subject string
	Body    string
}

type MemoryMailer struct {
	mu       sync.Mutex
	Messages []SentMessage
}

func NewMemoryMailer() *MemoryMailer {
	return &MemoryMailer{}
}

func (m *MemoryMailer) SendHTML(to, subject, htmlBody string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Messages = append(m.Messages, SentMessage{To: to, Subject: subject, Body: htmlBody})
	return nil
}

func (m *MemoryMailer) Last() (SentMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.Messages) == 0 {
		return SentMessage{}, false
	}
	return m.Messages[len(m.Messages)-1], true
}

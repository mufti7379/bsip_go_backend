package mailer

import (
	"fmt"
	"log/slog"
	"net/smtp"
	"sync"

	"bsip-backend/internal/config"
)

// Mailer sends transactional emails (2FA OTP, password reset, BSU activation).
type Mailer interface {
	SendHTML(to, subject, htmlBody string) error
}

// NewFromConfig returns an SMTP mailer when SMTP_HOST is configured,
// otherwise a LogMailer so local dev/tests work without SMTP credentials.
func NewFromConfig(cfg *config.Config) Mailer {
	if cfg.SMTPHost == "" {
		return &LogMailer{}
	}
	return &SMTPMailer{cfg: cfg}
}

type SMTPMailer struct {
	cfg *config.Config
}

func (s *SMTPMailer) SendHTML(to, subject, htmlBody string) error {
	addr := fmt.Sprintf("%s:%s", s.cfg.SMTPHost, s.cfg.SMTPPort)
	var auth smtp.Auth
	if s.cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.SMTPHost)
	}

	msg := fmt.Sprintf(
		"From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=\"UTF-8\"\r\n\r\n%s",
		s.cfg.EmailFromName, s.cfg.EmailFrom, to, subject, htmlBody,
	)

	if err := smtp.SendMail(addr, auth, s.cfg.EmailFrom, []string{to}, []byte(msg)); err != nil {
		slog.Error("smtp send failed", "to", to, "subject", subject, "error", err)
		return err
	}
	return nil
}

type LogMailer struct{}

func (l *LogMailer) SendHTML(to, subject, htmlBody string) error {
	slog.Info("dev mailer dispatch", "to", to, "subject", subject, "body_len", len(htmlBody))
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

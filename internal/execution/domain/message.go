package domain

// Message is an email to send. The sender belongs to the mailer.
type Message struct {
	ID      string // the Message-ID, with its angle brackets
	To      []string
	Subject string
	Text    string
	HTML    string // optional
}

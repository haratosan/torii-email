package main

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
)

const (
	processedKeyword = "$ToriiProcessed"
	maxBodySize      = 4000
	maxResults       = 20
)

type EmailSummary struct {
	UID     uint32
	From    string
	Subject string
	Date    time.Time
}

type EmailFull struct {
	UID     uint32
	From    string
	To      string
	Subject string
	Date    time.Time
	Body    string
}

func connectIMAP() (*imapclient.Client, error) {
	host := os.Getenv("TORII_EMAIL_IMAP_HOST")
	port := os.Getenv("TORII_EMAIL_IMAP_PORT")
	user := os.Getenv("TORII_EMAIL_USERNAME")
	pass := os.Getenv("TORII_EMAIL_PASSWORD")

	if host == "" {
		return nil, fmt.Errorf("TORII_EMAIL_IMAP_HOST not set")
	}
	if user == "" {
		return nil, fmt.Errorf("TORII_EMAIL_USERNAME not set")
	}
	if pass == "" {
		return nil, fmt.Errorf("TORII_EMAIL_PASSWORD not set")
	}
	if port == "" {
		port = "993"
	}

	opts := &imapclient.Options{
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
	}

	addr := host + ":" + port
	client, err := imapclient.DialTLS(addr, opts)
	if err != nil {
		return nil, fmt.Errorf("IMAP connection failed (%s): %v", addr, err)
	}

	if err := client.Login(user, pass).Wait(); err != nil {
		client.Close()
		return nil, fmt.Errorf("IMAP login failed: %v", err)
	}

	return client, nil
}

func fetchUnread(client *imapclient.Client, mailbox string, count int) ([]EmailSummary, error) {
	if _, err := client.Select(mailbox, nil).Wait(); err != nil {
		return nil, fmt.Errorf("select %s: %v", mailbox, err)
	}

	criteria := &imap.SearchCriteria{
		NotFlag: []imap.Flag{
			imap.FlagSeen,
			imap.Flag(processedKeyword),
		},
	}

	searchData, err := client.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %v", err)
	}

	uids := searchData.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}

	// Take only the last N (most recent)
	if len(uids) > count {
		uids = uids[len(uids)-count:]
	}

	return fetchEnvelopes(client, uids)
}

func readEmail(client *imapclient.Client, mailbox string, uid uint32) (*EmailFull, error) {
	if _, err := client.Select(mailbox, nil).Wait(); err != nil {
		return nil, fmt.Errorf("select %s: %v", mailbox, err)
	}

	bodySection := &imap.FetchItemBodySection{Peek: true}
	fetchOpts := &imap.FetchOptions{
		UID:         true,
		Envelope:    true,
		BodySection: []*imap.FetchItemBodySection{bodySection},
	}

	msgs, err := client.Fetch(imap.UIDSetNum(imap.UID(uid)), fetchOpts).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch: %v", err)
	}
	if len(msgs) == 0 {
		return nil, fmt.Errorf("message #%d not found", uid)
	}

	msg := msgs[0]
	email := &EmailFull{
		UID:     uint32(msg.UID),
		Subject: msg.Envelope.Subject,
		Date:    msg.Envelope.Date,
	}

	if len(msg.Envelope.From) > 0 {
		email.From = formatAddress(msg.Envelope.From[0])
	}
	if len(msg.Envelope.To) > 0 {
		email.To = formatAddress(msg.Envelope.To[0])
	}

	// Parse MIME body
	rawBody := msg.FindBodySection(bodySection)
	if rawBody != nil {
		body, err := extractTextBody(rawBody)
		if err == nil {
			email.Body = body
		}
	}

	return email, nil
}

func searchEmails(client *imapclient.Client, mailbox string, query string, count int) ([]EmailSummary, error) {
	if _, err := client.Select(mailbox, nil).Wait(); err != nil {
		return nil, fmt.Errorf("select %s: %v", mailbox, err)
	}

	criteria, err := parseSearchQuery(query)
	if err != nil {
		return nil, err
	}

	searchData, err := client.UIDSearch(criteria, nil).Wait()
	if err != nil {
		return nil, fmt.Errorf("search: %v", err)
	}

	uids := searchData.AllUIDs()
	if len(uids) == 0 {
		return nil, nil
	}

	if len(uids) > count {
		uids = uids[len(uids)-count:]
	}

	return fetchEnvelopes(client, uids)
}

func tagProcessed(client *imapclient.Client, mailbox string, uid uint32) error {
	if _, err := client.Select(mailbox, nil).Wait(); err != nil {
		return fmt.Errorf("select %s: %v", mailbox, err)
	}

	storeFlags := &imap.StoreFlags{
		Op:     imap.StoreFlagsAdd,
		Silent: true,
		Flags:  []imap.Flag{imap.Flag(processedKeyword)},
	}

	if err := client.Store(imap.UIDSetNum(imap.UID(uid)), storeFlags, nil).Close(); err != nil {
		return fmt.Errorf("store flag: %v", err)
	}

	return nil
}

func createDraft(client *imapclient.Client, to, subject, body string) error {
	username := os.Getenv("TORII_EMAIL_USERNAME")

	var msgBuf bytes.Buffer
	var h mail.Header
	h.SetDate(time.Now())
	h.SetSubject(subject)
	h.SetAddressList("From", []*mail.Address{{Address: username}})
	h.SetAddressList("To", []*mail.Address{{Address: to}})

	mw, err := mail.CreateWriter(&msgBuf, h)
	if err != nil {
		return fmt.Errorf("create message: %v", err)
	}

	var ih mail.InlineHeader
	ih.Set("Content-Type", "text/plain; charset=utf-8")
	pw, err := mw.CreateSingleInline(ih)
	if err != nil {
		return fmt.Errorf("create body: %v", err)
	}
	if _, err := pw.Write([]byte(body)); err != nil {
		return fmt.Errorf("write body: %v", err)
	}
	if err := pw.Close(); err != nil {
		return fmt.Errorf("close body: %v", err)
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf("close message: %v", err)
	}

	msgBytes := msgBuf.Bytes()
	size := int64(len(msgBytes))

	appendOpts := &imap.AppendOptions{
		Flags: []imap.Flag{imap.FlagDraft},
		Time:  time.Now(),
	}

	draftsFolder, err := findDraftsFolder(client)
	if err != nil {
		return fmt.Errorf("find drafts folder: %v", err)
	}

	appendCmd := client.Append(draftsFolder, size, appendOpts)
	if _, err := appendCmd.Write(msgBytes); err != nil {
		appendCmd.Close()
		return fmt.Errorf("append draft: %v", err)
	}
	if err := appendCmd.Close(); err != nil {
		return fmt.Errorf("append draft: %v", err)
	}
	if _, err := appendCmd.Wait(); err != nil {
		return fmt.Errorf("append draft: %v", err)
	}

	return nil
}

// findDraftsFolder lists all mailboxes and finds the one with the \Drafts attribute.
func findDraftsFolder(client *imapclient.Client) (string, error) {
	mailboxes, err := client.List("", "*", nil).Collect()
	if err != nil {
		return "", fmt.Errorf("list mailboxes: %v", err)
	}

	for _, mbox := range mailboxes {
		for _, attr := range mbox.Attrs {
			if strings.EqualFold(string(attr), "\\Drafts") {
				return mbox.Mailbox, nil
			}
		}
	}

	// Fallback: try common names
	for _, name := range []string{"Drafts", "[Gmail]/Drafts", "INBOX.Drafts"} {
		for _, mbox := range mailboxes {
			if strings.EqualFold(mbox.Mailbox, name) {
				return mbox.Mailbox, nil
			}
		}
	}

	return "", fmt.Errorf("no drafts folder found")
}

// fetchEnvelopes fetches envelope data for a list of UIDs.
func fetchEnvelopes(client *imapclient.Client, uids []imap.UID) ([]EmailSummary, error) {
	fetchOpts := &imap.FetchOptions{
		Envelope: true,
		UID:      true,
	}

	uidSet := imap.UIDSetNum(uids...)
	msgs, err := client.Fetch(uidSet, fetchOpts).Collect()
	if err != nil {
		return nil, fmt.Errorf("fetch: %v", err)
	}

	var emails []EmailSummary
	for _, msg := range msgs {
		e := EmailSummary{
			UID:     uint32(msg.UID),
			Subject: msg.Envelope.Subject,
			Date:    msg.Envelope.Date,
		}
		if len(msg.Envelope.From) > 0 {
			e.From = formatAddress(msg.Envelope.From[0])
		}
		emails = append(emails, e)
	}

	return emails, nil
}

// extractTextBody parses a raw email and returns the text/plain body.
// Falls back to stripping HTML tags from text/html if no plain part exists.
func extractTextBody(raw []byte) (string, error) {
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}

	var plainBody, htmlBody string

	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}

		switch p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := p.Header.(*mail.InlineHeader).ContentType()
			data, err := io.ReadAll(p.Body)
			if err != nil {
				continue
			}
			text := string(data)
			if ct == "text/plain" && plainBody == "" {
				plainBody = text
			} else if ct == "text/html" && htmlBody == "" {
				htmlBody = text
			}
		}
	}

	body := plainBody
	if body == "" && htmlBody != "" {
		body = stripHTML(htmlBody)
	}

	if len(body) > maxBodySize {
		body = body[:maxBodySize] + "\n... (truncated)"
	}

	return body, nil
}

// stripHTML removes HTML tags and decodes common entities.
func stripHTML(s string) string {
	// Remove style and script blocks
	s = regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`).ReplaceAllString(s, "")
	s = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`).ReplaceAllString(s, "")

	// Replace <br> and <p> with newlines
	s = regexp.MustCompile(`(?i)<br\s*/?>|</p>`).ReplaceAllString(s, "\n")

	// Remove all remaining tags
	reTag := regexp.MustCompile(`<[^>]+>`)
	s = reTag.ReplaceAllString(s, "")

	// Decode common HTML entities
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&quot;", "\"")
	s = strings.ReplaceAll(s, "&#39;", "'")
	s = strings.ReplaceAll(s, "&nbsp;", " ")

	// Collapse multiple newlines
	reLines := regexp.MustCompile(`\n{3,}`)
	s = reLines.ReplaceAllString(s, "\n\n")

	return strings.TrimSpace(s)
}

// parseSearchQuery converts a simple query format into IMAP search criteria.
// Format: space-separated key:value pairs.
// Keys: from, subject, since, before, unseen, body
func parseSearchQuery(query string) (*imap.SearchCriteria, error) {
	criteria := &imap.SearchCriteria{}

	// Match key:value pairs and standalone words
	re := regexp.MustCompile(`(\w+):(\S+)|(\S+)`)
	matches := re.FindAllStringSubmatch(query, -1)

	for _, m := range matches {
		if m[1] != "" {
			key := strings.ToLower(m[1])
			value := m[2]

			switch key {
			case "from":
				criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{
					Key: "From", Value: value,
				})
			case "subject":
				criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{
					Key: "Subject", Value: value,
				})
			case "to":
				criteria.Header = append(criteria.Header, imap.SearchCriteriaHeaderField{
					Key: "To", Value: value,
				})
			case "since":
				t, err := time.Parse("2006-01-02", value)
				if err != nil {
					return nil, fmt.Errorf("invalid since date %q (expected YYYY-MM-DD)", value)
				}
				criteria.Since = t
			case "before":
				t, err := time.Parse("2006-01-02", value)
				if err != nil {
					return nil, fmt.Errorf("invalid before date %q (expected YYYY-MM-DD)", value)
				}
				criteria.Before = t
			case "unseen":
				criteria.NotFlag = append(criteria.NotFlag, imap.FlagSeen)
			case "body":
				criteria.Body = append(criteria.Body, value)
			default:
				return nil, fmt.Errorf("unknown search key: %s", key)
			}
		} else if m[3] != "" {
			// Standalone word — treat as body search
			word := m[3]
			if strings.ToLower(word) == "unseen" {
				criteria.NotFlag = append(criteria.NotFlag, imap.FlagSeen)
			} else {
				criteria.Text = append(criteria.Text, word)
			}
		}
	}

	return criteria, nil
}

func formatAddress(addr imap.Address) string {
	email := addr.Addr()
	if addr.Name != "" {
		return fmt.Sprintf("%s <%s>", addr.Name, email)
	}
	return email
}

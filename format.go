package main

import (
	"fmt"
	"strings"
)

func formatEmailList(emails []EmailSummary, mailbox string) string {
	if len(emails) == 0 {
		return fmt.Sprintf("No new unprocessed emails in %s.", mailbox)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%d unread email(s) in %s:\n\n", len(emails), mailbox))

	for i, e := range emails {
		sb.WriteString(fmt.Sprintf("%d. [#%d] From: %s | Subject: %s | %s\n",
			i+1,
			e.UID,
			e.From,
			e.Subject,
			e.Date.Format("2006-01-02 15:04"),
		))
	}

	return sb.String()
}

func formatFullEmail(email *EmailFull) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("UID: %d\n", email.UID))
	sb.WriteString(fmt.Sprintf("From: %s\n", email.From))
	sb.WriteString(fmt.Sprintf("To: %s\n", email.To))
	sb.WriteString(fmt.Sprintf("Subject: %s\n", email.Subject))
	sb.WriteString(fmt.Sprintf("Date: %s\n", email.Date.Format("2006-01-02 15:04")))
	sb.WriteString("\n")

	if email.Body != "" {
		sb.WriteString(email.Body)
	} else {
		sb.WriteString("(no text body)")
	}

	return sb.String()
}

func formatSearchResults(emails []EmailSummary, query string) string {
	if len(emails) == 0 {
		return fmt.Sprintf("No emails found for query: %s", query)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%d email(s) matching '%s':\n\n", len(emails), query))

	for i, e := range emails {
		sb.WriteString(fmt.Sprintf("%d. [#%d] From: %s | Subject: %s | %s\n",
			i+1,
			e.UID,
			e.From,
			e.Subject,
			e.Date.Format("2006-01-02 15:04"),
		))
	}

	return sb.String()
}

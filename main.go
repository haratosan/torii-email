package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
)

type Request struct {
	Action string `json:"action"`
	Input  string `json:"input"`
	ChatID string `json:"chat_id"`
	UserID string `json:"user_id"`
}

type Response struct {
	Output string         `json:"output"`
	Error  string         `json:"error"`
	Data   map[string]any `json:"data"`
}

type InputParams struct {
	Action    string `json:"action"`
	Count     int    `json:"count"`
	MessageID string `json:"message_id"`
	Query     string `json:"query"`
	To        string `json:"to"`
	Subject   string `json:"subject"`
	Body      string `json:"body"`
	Mailbox   string `json:"mailbox"`
}

func main() {
	var req Request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		fmt.Fprintf(os.Stderr, "decode error: %v\n", err)
		os.Exit(1)
	}

	var params InputParams
	if err := json.Unmarshal([]byte(req.Input), &params); err != nil {
		writeError("invalid input: " + err.Error())
		return
	}

	if params.Mailbox == "" {
		params.Mailbox = "INBOX"
	}
	if params.Count <= 0 {
		params.Count = 10
	}

	switch params.Action {
	case "check_inbox":
		handleCheckInbox(params)
	case "read_email":
		handleReadEmail(params)
	case "search":
		handleSearch(params)
	case "tag_processed":
		handleTagProcessed(params)
	case "create_draft":
		handleCreateDraft(params)
	default:
		writeError("unknown action: " + params.Action)
	}
}

func handleCheckInbox(params InputParams) {
	client, err := connectIMAP()
	if err != nil {
		writeError(err.Error())
		return
	}
	defer client.Close()

	emails, err := fetchUnread(client, params.Mailbox, params.Count)
	if err != nil {
		writeError(err.Error())
		return
	}

	writeOutput(formatEmailList(emails, params.Mailbox))
}

func handleReadEmail(params InputParams) {
	if params.MessageID == "" {
		writeError("message_id is required for read_email")
		return
	}

	uid, err := strconv.ParseUint(params.MessageID, 10, 32)
	if err != nil {
		writeError("invalid message_id: " + params.MessageID)
		return
	}

	client, err := connectIMAP()
	if err != nil {
		writeError(err.Error())
		return
	}
	defer client.Close()

	email, err := readEmail(client, params.Mailbox, uint32(uid))
	if err != nil {
		writeError(err.Error())
		return
	}

	writeOutput(formatFullEmail(email))
}

func handleSearch(params InputParams) {
	if params.Query == "" {
		writeError("query is required for search")
		return
	}

	client, err := connectIMAP()
	if err != nil {
		writeError(err.Error())
		return
	}
	defer client.Close()

	emails, err := searchEmails(client, params.Mailbox, params.Query, params.Count)
	if err != nil {
		writeError(err.Error())
		return
	}

	writeOutput(formatSearchResults(emails, params.Query))
}

func handleTagProcessed(params InputParams) {
	if params.MessageID == "" {
		writeError("message_id is required for tag_processed")
		return
	}

	uid, err := strconv.ParseUint(params.MessageID, 10, 32)
	if err != nil {
		writeError("invalid message_id: " + params.MessageID)
		return
	}

	client, err := connectIMAP()
	if err != nil {
		writeError(err.Error())
		return
	}
	defer client.Close()

	if err := tagProcessed(client, params.Mailbox, uint32(uid)); err != nil {
		writeError(err.Error())
		return
	}

	writeOutput(fmt.Sprintf("Email #%d tagged as processed.", uid))
}

func handleCreateDraft(params InputParams) {
	if params.To == "" {
		writeError("to is required for create_draft")
		return
	}
	if params.Subject == "" {
		writeError("subject is required for create_draft")
		return
	}
	if params.Body == "" {
		writeError("body is required for create_draft")
		return
	}

	client, err := connectIMAP()
	if err != nil {
		writeError(err.Error())
		return
	}
	defer client.Close()

	if err := createDraft(client, params.To, params.Subject, params.Body); err != nil {
		writeError(err.Error())
		return
	}

	writeOutput(fmt.Sprintf("Draft created: To=%s, Subject=%s", params.To, params.Subject))
}

func writeOutput(output string) {
	json.NewEncoder(os.Stdout).Encode(Response{Output: output})
}

func writeError(errMsg string) {
	json.NewEncoder(os.Stdout).Encode(Response{Error: errMsg})
}
